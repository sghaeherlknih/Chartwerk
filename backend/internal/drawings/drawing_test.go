package drawings_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"backend/internal/drawings"
)

var now = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

func valid() drawings.Drawing {
	return drawings.Drawing{
		ID:      "11111111-1111-4111-8111-111111111111",
		Symbol:  "BTCUSDT",
		Kind:    "trendLine",
		Points:  []drawings.Point{{Time: 1_764_000_000, Price: 60000}, {Time: 1_764_003_600, Price: 61000.5}},
		Style:   drawings.Style{Color: "#f9ad2b", Width: 2, LineStyle: "solid"},
		Visible: true,
	}
}

func fields(d drawings.Drawing) []string {
	var names []string
	for _, issue := range d.Validate(now) {
		names = append(names, issue.Field)
	}
	return names
}

func TestValidDrawingsPass(t *testing.T) {
	assert.Empty(t, valid().Validate(now))

	text := valid()
	text.Kind, text.Points, text.Text = "text", text.Points[:1], strings.Repeat("ä", 200)
	assert.Empty(t, text.Validate(now), "200 characters of text are allowed")

	future := valid()
	future.Points[1].Time = float64(now.Add(365 * 24 * time.Hour).Unix())
	assert.Empty(t, future.Validate(now), "projections into the future are allowed")
}

func TestValidateRejectsUnknownKindsAndWrongPointCounts(t *testing.T) {
	unknown := valid()
	unknown.Kind = "<script>"
	assert.Contains(t, fields(unknown), "kind")

	tooFew := valid()
	tooFew.Kind = "parallelChannel"
	assert.Contains(t, fields(tooFew), "points")

	brush := valid()
	brush.Kind = "brush"
	brush.Points = make([]drawings.Point, 501)
	for i := range brush.Points {
		brush.Points[i] = drawings.Point{Time: 1_764_000_000 + float64(i), Price: 1}
	}
	assert.Contains(t, fields(brush), "points")
}

func TestValidateKnowsTheAnchorCountOfEveryPatternTool(t *testing.T) {
	for kind, count := range map[string]int{"xabcd": 5, "abcd": 4, "headShoulders": 7, "elliottImpulse": 6, "elliottCorrection": 4, "fibExtension": 3, "triangle": 3, "anchoredVwap": 1, "crossLine": 1} {
		t.Run(kind, func(t *testing.T) {
			d := valid()
			d.Kind = kind
			d.Points = make([]drawings.Point, count)
			for i := range d.Points {
				d.Points[i] = drawings.Point{Time: 1_764_000_000 + float64(i*60), Price: 100 + float64(i)}
			}
			assert.Empty(t, d.Validate(now))
			d.Points = append(d.Points, drawings.Point{Time: 1_764_000_000, Price: 1})
			assert.Contains(t, fields(d), "points")
		})
	}
}

func TestValidateChecksFibonacciLevels(t *testing.T) {
	fib := valid()
	fib.Kind = "fibRetracement"
	fib.Levels = []drawings.Level{{Value: 0, Visible: true}, {Value: 0.618, Visible: true, Color: "#26a69a"}, {Value: 4.236, Visible: false}}
	assert.Empty(t, fib.Validate(now))

	for name, change := range map[string]func(*drawings.Drawing){
		"other tool": func(d *drawings.Drawing) { d.Kind = "trendLine" },
		"too many":   func(d *drawings.Drawing) { d.Levels = make([]drawings.Level, drawings.MaxLevels+1) },
		"too large":  func(d *drawings.Drawing) { d.Levels[0].Value = 1001 },
		"bad colour": func(d *drawings.Drawing) { d.Levels[1].Color = "red" },
	} {
		t.Run(name, func(t *testing.T) {
			d := fib
			d.Levels = append([]drawings.Level(nil), fib.Levels...)
			change(&d)
			assert.Contains(t, fields(d), "levels")
		})
	}
}

func TestValidateRejectsPointsOutsideTheChart(t *testing.T) {
	for name, point := range map[string]drawings.Point{
		"before 2009":       {Time: 1_000, Price: 1},
		"far in the future": {Time: float64(now.Add(20 * 365 * 24 * time.Hour).Unix()), Price: 1},
		"absurd price":      {Time: 1_764_000_000, Price: 1e15},
	} {
		t.Run(name, func(t *testing.T) {
			d := valid()
			d.Points[0] = point
			assert.Contains(t, fields(d), "points")
		})
	}
}

func TestValidateChecksStyleAndText(t *testing.T) {
	d := valid()
	d.Style = drawings.Style{Color: "red;background:url(x)", Width: 9, LineStyle: "wavy"}
	d.Text = strings.Repeat("x", 201)

	assert.ElementsMatch(t, []string{"style.color", "style.width", "style.lineStyle", "text"}, fields(d))
}
