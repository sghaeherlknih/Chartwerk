package market

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// figuresNewest is the time of the newest synthetic reading, on a five-minute mark.
var figuresNewest = time.Date(2027, time.January, 15, 12, 0, 0, 0, time.UTC)

// ago is the Unix time the given span before figuresNewest.
func ago(span time.Duration) int64 {
	return figuresNewest.Add(-span).Unix()
}

func TestFiguresWeighFundingAndCompareOnlyVenuesThatReportedAtBothEnds(t *testing.T) {
	readings := []VenueReading{
		reading(VenueBinance, "BTCUSDT", ago(24*time.Hour), 100),
		reading(VenueBybit, "BTCUSDT", ago(24*time.Hour), 50),
		reading(VenueBinance, "BTCUSDT", ago(4*time.Hour), 120),
		reading(VenueBybit, "BTCUSDT", ago(4*time.Hour), 50),
		reading(VenueBinance, "BTCUSDT", ago(time.Hour), 120),
		reading(VenueBybit, "BTCUSDT", ago(time.Hour), 60),
		reading(VenueBinance, "BTCUSDT", ago(0), 132, 0.0001),
		reading(VenueBybit, "BTCUSDT", ago(0), 60, 0.0002),
		// OKX joins with the newest reading: no change of positions, so it is left out of every window.
		reading(VenueOKX, "BTC-USDT-SWAP", ago(0), 40),
	}

	figures, ok := FiguresFromReadings(readings)

	require.True(t, ok)
	assert.True(t, figuresNewest.Equal(figures.Time))
	require.NotNil(t, figures.Funding)
	// (0.01 % × 132 + 0.02 % × 60) / 192; OKX reports no funding.
	assert.InDelta(t, 0.013125, *figures.Funding, 1e-9)
	assert.InDelta(t, (192.0-180)/180*100, figures.OpenInterestChange[time.Hour], 1e-9)
	assert.InDelta(t, (192.0-170)/170*100, figures.OpenInterestChange[4*time.Hour], 1e-9)
	assert.InDelta(t, (192.0-150)/150*100, figures.OpenInterestChange[24*time.Hour], 1e-9)
}

func TestFiguresLeaveOutWindowsBeyondTheReadings(t *testing.T) {
	readings := []VenueReading{
		reading(VenueBinance, "BTCUSDT", ago(2*time.Hour), 100),
		reading(VenueBinance, "BTCUSDT", ago(time.Hour), 90),
		reading(VenueBinance, "BTCUSDT", ago(0), 99),
	}

	figures, ok := FiguresFromReadings(readings)

	require.True(t, ok)
	assert.Nil(t, figures.Funding, "histories carry no funding")
	assert.InDelta(t, 10.0, figures.OpenInterestChange[time.Hour], 1e-9)
	assert.NotContains(t, figures.OpenInterestChange, 4*time.Hour, "no reading reaches back four hours")
	assert.NotContains(t, figures.OpenInterestChange, 24*time.Hour)
}

func TestFiguresTakeTheLastReadingBeforeAWindowWithinAnHour(t *testing.T) {
	// The recorder missed the reading an hour back; the one 20 minutes earlier stands for it.
	readings := []VenueReading{
		reading(VenueBinance, "BTCUSDT", ago(80*time.Minute), 100),
		reading(VenueBinance, "BTCUSDT", ago(0), 105),
	}

	figures, ok := FiguresFromReadings(readings)

	require.True(t, ok)
	assert.InDelta(t, 5.0, figures.OpenInterestChange[time.Hour], 1e-9)
}

func TestFiguresNeedReadings(t *testing.T) {
	_, ok := FiguresFromReadings(nil)

	assert.False(t, ok)
}
