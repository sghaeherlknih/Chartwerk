// Package alerts provides alerts on prices and on the derivatives of a crypto pair's base asset:
// their validation, the engine that checks them in the backend (also while no browser is open),
// and the delivery of fired alerts to the user's open app.
//
// Data classification: Internal. An alert belongs to exactly one user; ownership is enforced by
// the store, which filters every query by the authenticated user's id.
package alerts

import (
	"math"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"backend/internal/apierror"
	"backend/internal/market"
	"backend/internal/security"
	"backend/internal/store"
)

// Metrics an alert can watch: the price, or a figure of the perpetuals of the pair's base asset
// on all recorded venues, in percent: the funding per eight hours weighted by open interest, or how
// much the open interest changed in the last hour, four hours or day.
const (
	MetricPrice                 = "price"
	MetricFunding               = "funding"
	MetricOpenInterestChange1h  = "openInterestChange1h"
	MetricOpenInterestChange4h  = "openInterestChange4h"
	MetricOpenInterestChange24h = "openInterestChange24h"
)

// Conditions an alert can watch for.
const (
	ConditionCrossing     = "crossing"
	ConditionCrossingUp   = "crossingUp"
	ConditionCrossingDown = "crossingDown"
	ConditionAbove        = "above"
	ConditionBelow        = "below"
)

// Frequencies: fire once and stop, or every time (at most once per RetriggerCooldown).
const (
	FrequencyOnce      = "once"
	FrequencyEveryTime = "everyTime"
)

// Statuses of an alert.
const (
	StatusActive    = "active"
	StatusPaused    = "paused"
	StatusTriggered = "triggered"
)

// Limits.
const (
	MaxAlertsPerUser  = 100
	MaxMessageLength  = 200
	MaxEventsPerUser  = 200
	RetriggerCooldown = time.Minute
	maxPrice          = 1e12
	// Levels of derivatives figures lie strictly between -maxFigure and maxFigure percent.
	maxFigure = 1000
)

var (
	conditions  = map[string]bool{ConditionCrossing: true, ConditionCrossingUp: true, ConditionCrossingDown: true, ConditionAbove: true, ConditionBelow: true}
	frequencies = map[string]bool{FrequencyOnce: true, FrequencyEveryTime: true}
	// openInterestWindows maps the open interest metrics to their window.
	openInterestWindows = map[string]time.Duration{
		MetricOpenInterestChange1h:  time.Hour,
		MetricOpenInterestChange4h:  4 * time.Hour,
		MetricOpenInterestChange24h: 24 * time.Hour,
	}
)

// ValidMetric reports whether metric is one an alert can watch.
func ValidMetric(metric string) bool {
	_, openInterest := openInterestWindows[metric]
	return metric == MetricPrice || metric == MetricFunding || openInterest
}

// WatchesDerivatives reports whether an alert on metric watches a derivatives figure.
func WatchesDerivatives(metric string) bool {
	return metric != MetricPrice && ValidMetric(metric)
}

// FigureOf returns the value of a derivatives metric in figures; false when figures lack it.
func FigureOf(figures market.DerivativesFigures, metric string) (float64, bool) {
	if metric == MetricFunding {
		if figures.Funding == nil {
			return 0, false
		}
		return *figures.Funding, true
	}
	window, ok := openInterestWindows[metric]
	if !ok {
		return 0, false
	}
	change, ok := figures.OpenInterestChange[window]
	return change, ok
}

// Alert is the JSON shape of an alert, shared with the frontend.
type Alert struct {
	ID     string `json:"id"`
	Symbol string `json:"symbol"`
	// Metric is what the alert watches; Price is the level in its unit.
	Metric          string     `json:"metric"`
	Condition       string     `json:"condition"`
	Price           float64    `json:"price"`
	Frequency       string     `json:"frequency"`
	Message         string     `json:"message"`
	Status          string     `json:"status"`
	TriggerCount    int        `json:"triggerCount"`
	LastTriggeredAt *time.Time `json:"lastTriggeredAt"`
	CreatedAt       time.Time  `json:"createdAt"`
}

// Event is the JSON shape of a log entry of a fired alert.
type Event struct {
	ID          string    `json:"id"`
	AlertID     *string   `json:"alertId"`
	Symbol      string    `json:"symbol"`
	Metric      string    `json:"metric"`
	Condition   string    `json:"condition"`
	Level       float64   `json:"level"`
	Price       float64   `json:"price"`
	Message     string    `json:"message"`
	Seen        bool      `json:"seen"`
	TriggeredAt time.Time `json:"triggeredAt"`
}

// FromRow converts a stored alert to its JSON shape.
func FromRow(row store.AlertRow) Alert {
	return Alert{
		ID: row.ID, Symbol: row.Symbol, Metric: row.Metric, Condition: row.Condition, Price: row.Price, Frequency: row.Frequency,
		Message: row.Message, Status: row.Status, TriggerCount: row.TriggerCount, LastTriggeredAt: row.LastTriggeredAt,
		CreatedAt: row.CreatedAt,
	}
}

// EventFromRow converts a stored log entry to its JSON shape.
func EventFromRow(row store.AlertEventRow) Event {
	return Event{
		ID: row.ID, AlertID: row.AlertID, Symbol: row.Symbol, Metric: row.Metric, Condition: row.Condition, Level: row.Level,
		Price: row.Price, Message: row.Message, Seen: row.Seen, TriggeredAt: row.TriggeredAt,
	}
}

// CreateInput is the request body for a new alert.
type CreateInput struct {
	Symbol string `json:"symbol"`
	// Metric is optional; absent means the price.
	Metric    string  `json:"metric"`
	Condition string  `json:"condition"`
	Price     float64 `json:"price"`
	Frequency string  `json:"frequency"`
	Message   string  `json:"message"`
}

// Normalize trims the note, upper-cases the symbol and makes the price the metric when none is given.
func (in *CreateInput) Normalize() {
	in.Symbol = strings.ToUpper(strings.TrimSpace(in.Symbol))
	in.Message = strings.TrimSpace(in.Message)
	if in.Metric == "" {
		in.Metric = MetricPrice
	}
}

// Validate returns every problem of the input; the symbol's existence, and for a derivatives metric
// whether its base asset is recorded, are checked by the caller.
func (in CreateInput) Validate() []apierror.FieldIssue {
	var issues []apierror.FieldIssue
	if in.Metric != "" && !ValidMetric(in.Metric) {
		issues = append(issues, apierror.FieldIssue{Field: "metric", Code: security.IssueInvalidValue})
	}
	if !conditions[in.Condition] {
		issues = append(issues, apierror.FieldIssue{Field: "condition", Code: security.IssueInvalidValue})
	}
	if !validLevel(in.Metric, in.Price) {
		issues = append(issues, apierror.FieldIssue{Field: "price", Code: security.IssueInvalidValue})
	}
	if !frequencies[in.Frequency] {
		issues = append(issues, apierror.FieldIssue{Field: "frequency", Code: security.IssueInvalidValue})
	}
	if code := messageIssue(in.Message); code != "" {
		issues = append(issues, apierror.FieldIssue{Field: "message", Code: code})
	}
	return issues
}

// UpdateInput is the request body for changing an alert; absent fields stay unchanged. What an
// alert watches cannot change.
type UpdateInput struct {
	Condition *string  `json:"condition"`
	Price     *float64 `json:"price"`
	Frequency *string  `json:"frequency"`
	Message   *string  `json:"message"`
	Active    *bool    `json:"active"`
}

// Validate returns every problem of the input for an alert that watches metric.
func (in *UpdateInput) Validate(metric string) []apierror.FieldIssue {
	var issues []apierror.FieldIssue
	if in.Condition != nil && !conditions[*in.Condition] {
		issues = append(issues, apierror.FieldIssue{Field: "condition", Code: security.IssueInvalidValue})
	}
	if in.Price != nil && !validLevel(metric, *in.Price) {
		issues = append(issues, apierror.FieldIssue{Field: "price", Code: security.IssueInvalidValue})
	}
	if in.Frequency != nil && !frequencies[*in.Frequency] {
		issues = append(issues, apierror.FieldIssue{Field: "frequency", Code: security.IssueInvalidValue})
	}
	if in.Message != nil {
		trimmed := strings.TrimSpace(*in.Message)
		in.Message = &trimmed
		if code := messageIssue(trimmed); code != "" {
			issues = append(issues, apierror.FieldIssue{Field: "message", Code: code})
		}
	}
	return issues
}

// Changes turns the input into store changes. Pausing and resuming follow `active`; changing
// what the alert watches re-arms it, like editing an alert restarts it.
func (in UpdateInput) Changes() store.AlertChanges {
	changes := store.AlertChanges{Condition: in.Condition, Price: in.Price, Frequency: in.Frequency, Message: in.Message}
	status := ""
	switch {
	case in.Active != nil && *in.Active:
		status = StatusActive
	case in.Active != nil:
		status = StatusPaused
	case in.Condition != nil || in.Price != nil || in.Frequency != nil:
		status = StatusActive
	}
	if status != "" {
		changes.Status = &status
	}
	return changes
}

// validLevel checks a level: a price above zero, or a figure in percent that may be zero or negative.
func validLevel(metric string, level float64) bool {
	if math.IsNaN(level) || math.IsInf(level, 0) {
		return false
	}
	if WatchesDerivatives(metric) {
		return level > -maxFigure && level < maxFigure
	}
	return level > 0 && level < maxPrice
}

func messageIssue(message string) string {
	if !utf8.ValidString(message) || strings.ContainsFunc(message, unicode.IsControl) {
		return security.IssueInvalidValue
	}
	if utf8.RuneCountInString(message) > MaxMessageLength {
		return security.IssueTooLong
	}
	return ""
}
