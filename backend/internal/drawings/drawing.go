// Package drawings defines chart drawings and validates them before they are stored.
//
// Data classification: Internal. A drawing belongs to exactly one user; ownership is enforced by
// the store, which filters every query by the authenticated user's id.
package drawings

import (
	"math"
	"regexp"
	"time"
	"unicode/utf8"

	"backend/internal/apierror"
	"backend/internal/security"
)

// Limits that keep a single drawing and a user's collection bounded.
const (
	MaxTextLength        = 200
	MaxDrawingsPerSymbol = 1000
	MaxDrawingsPerUser   = 10000
	maxAbsolutePrice     = 1e12
	minWidth             = 1
	maxWidth             = 4
	// MaxLevels bounds the levels of one Fibonacci tool; a level value lies within maxLevelValue.
	MaxLevels     = 24
	maxLevelValue = 1000
	// Drawings may reach into the future (projections), but not absurdly far.
	futureAllowance = 10 * 365 * 24 * time.Hour
)

// earliestTime is the start of the oldest market data the charts can show (2009-01-01 UTC).
var earliestTime = time.Date(2009, 1, 1, 0, 0, 0, 0, time.UTC).Unix()

var colorPattern = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// pointLimits gives the allowed number of anchor points per drawing kind.
var pointLimits = map[string]struct{ min, max int }{
	"trendLine":         {2, 2},
	"ray":               {2, 2},
	"extendedLine":      {2, 2},
	"infoLine":          {2, 2},
	"trendAngle":        {2, 2},
	"arrow":             {2, 2},
	"horizontalLine":    {1, 1},
	"horizontalRay":     {1, 1},
	"verticalLine":      {1, 1},
	"crossLine":         {1, 1},
	"parallelChannel":   {3, 3},
	"regressionChannel": {2, 2},
	"pitchfork":         {3, 3},
	"fibRetracement":    {2, 2},
	"fibExtension":      {3, 3},
	"fibTimeZone":       {2, 2},
	"fibFan":            {2, 2},
	"gannFan":           {2, 2},
	"gannBox":           {2, 2},
	"xabcd":             {5, 5},
	"abcd":              {4, 4},
	"headShoulders":     {7, 7},
	"elliottImpulse":    {6, 6},
	"elliottCorrection": {4, 4},
	"rectangle":         {2, 2},
	"ellipse":           {2, 2},
	"circle":            {2, 2},
	"triangle":          {3, 3},
	"brush":             {2, 500},
	"highlighter":       {2, 500},
	"text":              {1, 1},
	"callout":           {2, 2},
	"priceLabel":        {1, 1},
	"measure":           {2, 2},
	"priceRange":        {2, 2},
	"dateRange":         {2, 2},
	"longPosition":      {3, 3},
	"shortPosition":     {3, 3},
	"anchoredVwap":      {1, 1},
	"volumeProfile":     {2, 2},
}

var lineStyles = map[string]bool{"solid": true, "dashed": true, "dotted": true}

// levelKinds are the tools whose levels the user can change.
var levelKinds = map[string]bool{"fibRetracement": true, "fibExtension": true, "fibFan": true, "fibTimeZone": true}

// Point is one anchor: a bar time in Unix seconds (fractional between bars) and a price.
type Point struct {
	Time  float64 `json:"time"`
	Price float64 `json:"price"`
}

// Style is the appearance of a drawing.
type Style struct {
	Color     string `json:"color"`
	Width     int    `json:"width"`
	LineStyle string `json:"lineStyle"`
}

// Level is one level of a Fibonacci tool: a ratio (a zone number for time zones), shown or hidden,
// with an optional colour of its own (empty: the drawing's colour).
type Level struct {
	Value   float64 `json:"value"`
	Visible bool    `json:"visible"`
	Color   string  `json:"color,omitempty"`
}

// Drawing is one chart object. The JSON shape is shared with the frontend. Levels is empty for a
// Fibonacci tool that shows its default levels and for every other tool.
type Drawing struct {
	ID      string  `json:"id"`
	Symbol  string  `json:"symbol"`
	Kind    string  `json:"kind"`
	Points  []Point `json:"points"`
	Style   Style   `json:"style"`
	Text    string  `json:"text"`
	Locked  bool    `json:"locked"`
	Visible bool    `json:"visible"`
	Levels  []Level `json:"levels,omitempty"`
}

// Validate returns every problem of the drawing; an empty result means it may be stored.
// `now` bounds how far into the future anchor points may lie.
func (d Drawing) Validate(now time.Time) []apierror.FieldIssue {
	var issues []apierror.FieldIssue
	add := func(field, code string) { issues = append(issues, apierror.FieldIssue{Field: field, Code: code}) }

	limits, knownKind := pointLimits[d.Kind]
	if !knownKind {
		add("kind", security.IssueInvalidValue)
	}
	if knownKind && (len(d.Points) < limits.min || len(d.Points) > limits.max) {
		add("points", security.IssueInvalidValue)
	}
	latest := float64(now.Add(futureAllowance).Unix())
	for _, point := range d.Points {
		if !validNumber(point.Time) || point.Time < float64(earliestTime) || point.Time > latest ||
			!validNumber(point.Price) || math.Abs(point.Price) > maxAbsolutePrice {
			add("points", security.IssueInvalidValue)
			break
		}
	}
	if !colorPattern.MatchString(d.Style.Color) {
		add("style.color", security.IssueInvalidValue)
	}
	if d.Style.Width < minWidth || d.Style.Width > maxWidth {
		add("style.width", security.IssueInvalidValue)
	}
	if !lineStyles[d.Style.LineStyle] {
		add("style.lineStyle", security.IssueInvalidValue)
	}
	if !utf8.ValidString(d.Text) || utf8.RuneCountInString(d.Text) > MaxTextLength {
		add("text", security.IssueTooLong)
	}
	if len(d.Levels) > 0 && (!levelKinds[d.Kind] || len(d.Levels) > MaxLevels || !validLevels(d.Levels)) {
		add("levels", security.IssueInvalidValue)
	}
	return issues
}

func validLevels(levels []Level) bool {
	for _, level := range levels {
		if !validNumber(level.Value) || math.Abs(level.Value) > maxLevelValue || (level.Color != "" && !colorPattern.MatchString(level.Color)) {
			return false
		}
	}
	return true
}

func validNumber(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}
