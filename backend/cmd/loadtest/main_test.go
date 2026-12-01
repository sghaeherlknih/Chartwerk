package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func env(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}

func TestOptionsComeFromFlagsAndTheEnvironment(t *testing.T) {
	opts, err := parseOptions([]string{"-url", "http://127.0.0.1:3010/", "-clients", "20", "-per-account", "10", "-symbols", "btcusdt,ethusdt"},
		env(map[string]string{"LOADTEST_USERNAME": "loadtest{n}", "LOADTEST_PASSWORD": "synthetic"}))

	require.NoError(t, err)
	assert.Equal(t, "http://127.0.0.1:3010", opts.baseURL)
	assert.Equal(t, []string{"BTCUSDT", "ETHUSDT"}, opts.symbols)
	assert.Equal(t, 2, accounts(opts.clients, opts.perAccount))
	assert.Equal(t, "loadtest2", accountName(opts.username, 2))
	assert.Equal(t, time.Minute, opts.duration)
}

func TestOptionsAreChecked(t *testing.T) {
	credentials := env(map[string]string{"LOADTEST_USERNAME": "tester", "LOADTEST_PASSWORD": "synthetic"})
	for name, args := range map[string][]string{
		"too many clients":           {"-clients", "501"},
		"over the stream limit":      {"-per-account", "13"},
		"several accounts, one name": {"-clients", "20", "-per-account", "10"},
		"no duration":                {"-duration", "0s"},
		"unknown flag":               {"-password", "x"},
	} {
		_, err := parseOptions(args, credentials)
		assert.Error(t, err, name)
	}

	_, err := parseOptions(nil, env(nil))
	assert.ErrorContains(t, err, "LOADTEST_USERNAME")
}

func TestPercentileUsesTheNearestRank(t *testing.T) {
	sorted := []time.Duration{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}

	assert.Equal(t, time.Duration(5), percentile(sorted, 50))
	assert.Equal(t, time.Duration(10), percentile(sorted, 95))
	assert.Equal(t, time.Duration(10), percentile(sorted, 100))
	assert.Equal(t, time.Duration(1), percentile(sorted, 0))
	assert.Zero(t, percentile(nil, 50))
}

func TestReportIsUnhealthyOnFailuresAndBrokenStreams(t *testing.T) {
	ok := newReport(options{})
	ok.addRequest("candles", time.Millisecond, 200)
	ok.addStream(streamResult{connected: true, status: 200, candles: 3})
	assert.True(t, ok.healthy())

	failed := newReport(options{})
	failed.addRequest("candles", time.Millisecond, 503)
	assert.False(t, failed.healthy())

	broken := newReport(options{})
	broken.addStream(streamResult{connected: true, status: 200, broken: true})
	assert.False(t, broken.healthy())

	refused := newReport(options{})
	refused.addStream(streamResult{status: 429})
	assert.False(t, refused.healthy())
}
