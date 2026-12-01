// Package alerts provides price alerts: their validation, the engine that checks them against
// live prices in the backend (also while no browser is open), and the delivery of fired alerts
// to the user's open app.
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
	"backend/internal/security"
	"backend/internal/store"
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
)

var (
	conditions  = map[string]bool{ConditionCrossing: true, ConditionCrossingUp: true, ConditionCrossingDown: true, ConditionAbove: true, ConditionBelow: true}
	frequencies = map[string]bool{FrequencyOnce: true, FrequencyEveryTime: true}
)

// Alert is the JSON shape of an alert, shared with the frontend.
type Alert struct {
	ID              string     `json:"id"`
	Symbol          string     `json:"symbol"`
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
		ID: row.ID, Symbol: row.Symbol, Condition: row.Condition, Price: row.Price, Frequency: row.Frequency,
		Message: row.Message, Status: row.Status, TriggerCount: row.TriggerCount, LastTriggeredAt: row.LastTriggeredAt,
		CreatedAt: row.CreatedAt,
	}
}

// EventFromRow converts a stored log entry to its JSON shape.
func EventFromRow(row store.AlertEventRow) Event {
	return Event{
		ID: row.ID, AlertID: row.AlertID, Symbol: row.Symbol, Condition: row.Condition, Level: row.Level,
		Price: row.Price, Message: row.Message, Seen: row.Seen, TriggeredAt: row.TriggeredAt,
	}
}

// CreateInput is the request body for a new alert.
type CreateInput struct {
	Symbol    string  `json:"symbol"`
	Condition string  `json:"condition"`
	Price     float64 `json:"price"`
	Frequency string  `json:"frequency"`
	Message   string  `json:"message"`
}

// Normalize trims the note and upper-cases the symbol.
func (in *CreateInput) Normalize() {
	in.Symbol = strings.ToUpper(strings.TrimSpace(in.Symbol))
	in.Message = strings.TrimSpace(in.Message)
}

// Validate returns every problem of the input; the symbol's existence is checked by the caller.
func (in CreateInput) Validate() []apierror.FieldIssue {
	var issues []apierror.FieldIssue
	if !conditions[in.Condition] {
		issues = append(issues, apierror.FieldIssue{Field: "condition", Code: security.IssueInvalidValue})
	}
	if !validPrice(in.Price) {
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

// UpdateInput is the request body for changing an alert; absent fields stay unchanged.
type UpdateInput struct {
	Condition *string  `json:"condition"`
	Price     *float64 `json:"price"`
	Frequency *string  `json:"frequency"`
	Message   *string  `json:"message"`
	Active    *bool    `json:"active"`
}

// Validate returns every problem of the input.
func (in *UpdateInput) Validate() []apierror.FieldIssue {
	var issues []apierror.FieldIssue
	if in.Condition != nil && !conditions[*in.Condition] {
		issues = append(issues, apierror.FieldIssue{Field: "condition", Code: security.IssueInvalidValue})
	}
	if in.Price != nil && !validPrice(*in.Price) {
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

func validPrice(price float64) bool {
	return !math.IsNaN(price) && !math.IsInf(price, 0) && price > 0 && price < maxPrice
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
