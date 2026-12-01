// Command loadtest puts a running Chartwerk stack under the load of several users with live charts
// open: every simulated client holds one live chart stream and keeps requesting candles, tickers,
// the screener and symbol searches, as the web app does. At the end it prints request latencies and
// stream statistics and exits non-zero when requests failed or streams broke.
//
// Credentials come from the environment, never from flags (shell history, process list):
//
//	LOADTEST_USERNAME  account name; "{n}" is replaced by the account number (1, 2, ...)
//	LOADTEST_PASSWORD  the password (the same for every account)
//
// One account may hold 12 live connections, so -per-account must stay at 12 or below; for more
// clients create several accounts (for example loadtest1, loadtest2, ... with LOADTEST_USERNAME
// set to "loadtest{n}"). Accounts must have replaced their start password.
//
// Run it only against a stack you operate, such as the local test stack:
//
//	go run ./cmd/loadtest -url http://127.0.0.1:3010 -clients 10 -duration 1m
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"sync"
	"text/tabwriter"
	"time"
)

const (
	sessionCookie        = "__Host-session"
	csrfHeader           = "X-CSRF-Token"
	requestTimeout       = 15 * time.Second
	maxStreamsPerAccount = 12
	maxClients           = 500
)

type options struct {
	baseURL    string
	clients    int
	perAccount int
	duration   time.Duration
	pause      time.Duration
	symbols    []string
	interval   string
	username   string
	password   string
}

func main() {
	opts, err := parseOptions(os.Args[1:], os.Getenv)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	report, err := run(ctx, opts)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	report.print(os.Stdout)
	if !report.healthy() {
		os.Exit(1)
	}
}

func parseOptions(args []string, getenv func(string) string) (options, error) {
	fs := flag.NewFlagSet("loadtest", flag.ContinueOnError)
	opts := options{}
	var symbols string
	fs.StringVar(&opts.baseURL, "url", "http://127.0.0.1:3010", "address of the Chartwerk frontend")
	fs.IntVar(&opts.clients, "clients", 10, "number of simulated clients (one live chart each)")
	fs.IntVar(&opts.perAccount, "per-account", 10, "clients sharing one account (at most 12)")
	fs.DurationVar(&opts.duration, "duration", time.Minute, "how long the load runs")
	fs.DurationVar(&opts.pause, "pause", 2*time.Second, "pause between two requests of one client")
	fs.StringVar(&symbols, "symbols", "BTCUSDT,ETHUSDT,SOLUSDT,BNBUSDT,XRPUSDT", "symbols the clients chart, comma-separated")
	fs.StringVar(&opts.interval, "interval", "1m", "chart timeframe")
	if err := fs.Parse(args); err != nil {
		return opts, err
	}
	opts.baseURL = strings.TrimRight(opts.baseURL, "/")
	opts.symbols = strings.Split(strings.ToUpper(symbols), ",")
	opts.username = getenv("LOADTEST_USERNAME")
	opts.password = getenv("LOADTEST_PASSWORD")
	switch {
	case opts.username == "" || opts.password == "":
		return opts, errors.New("set LOADTEST_USERNAME and LOADTEST_PASSWORD")
	case opts.clients < 1 || opts.clients > maxClients:
		return opts, fmt.Errorf("-clients must be between 1 and %d", maxClients)
	case opts.perAccount < 1 || opts.perAccount > maxStreamsPerAccount:
		return opts, fmt.Errorf("-per-account must be between 1 and %d", maxStreamsPerAccount)
	case opts.duration <= 0 || opts.pause <= 0:
		return opts, errors.New("-duration and -pause must be positive")
	case accounts(opts.clients, opts.perAccount) > 1 && !strings.Contains(opts.username, "{n}"):
		return opts, errors.New(`more clients than -per-account need several accounts: put "{n}" into LOADTEST_USERNAME`)
	}
	if _, err := url.Parse(opts.baseURL); err != nil {
		return opts, fmt.Errorf("-url: %w", err)
	}
	return opts, nil
}

// accounts returns how many accounts the clients need.
func accounts(clients, perAccount int) int {
	return (clients + perAccount - 1) / perAccount
}

// accountName expands "{n}" in the configured name to the account number (1-based).
func accountName(pattern string, number int) string {
	return strings.ReplaceAll(pattern, "{n}", strconv.Itoa(number))
}

type session struct {
	cookie *http.Cookie
	csrf   string
}

func run(ctx context.Context, opts options) (*report, error) {
	rest := &http.Client{Timeout: requestTimeout}
	sessions := make([]session, accounts(opts.clients, opts.perAccount))
	for i := range sessions {
		s, err := login(ctx, rest, opts, accountName(opts.username, i+1))
		if err != nil {
			return nil, err
		}
		sessions[i] = s
	}
	defer func() {
		for _, s := range sessions {
			logout(rest, opts.baseURL, s)
		}
	}()

	result := newReport(opts)
	loadCtx, cancel := context.WithTimeout(ctx, opts.duration)
	defer cancel()
	var wg sync.WaitGroup
	for i := range opts.clients {
		wg.Add(2)
		s := sessions[i/opts.perAccount]
		symbol := opts.symbols[i%len(opts.symbols)]
		go func() {
			defer wg.Done()
			result.addStream(holdStream(loadCtx, opts, s, symbol))
		}()
		go func() {
			defer wg.Done()
			browse(loadCtx, rest, opts, s, i, result)
		}()
	}
	wg.Wait()
	return result, nil
}

func login(ctx context.Context, client *http.Client, opts options, username string) (session, error) {
	body, err := json.Marshal(map[string]string{"username": username, "password": opts.password})
	if err != nil {
		return session{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, opts.baseURL+"/auth/v1/login", bytes.NewReader(body))
	if err != nil {
		return session{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return session{}, fmt.Errorf("sign in as account %q: %w", username, err)
	}
	defer resp.Body.Close()
	var payload struct {
		CSRFToken string `json:"csrfToken"`
		User      struct {
			MustChangePassword bool `json:"mustChangePassword"`
		} `json:"user"`
	}
	if resp.StatusCode != http.StatusOK {
		return session{}, fmt.Errorf("sign in as account %q: status %d", username, resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return session{}, fmt.Errorf("sign in as account %q: %w", username, err)
	}
	if payload.User.MustChangePassword {
		return session{}, fmt.Errorf("account %q must replace its start password first (sign in once in the browser)", username)
	}
	for _, cookie := range resp.Cookies() {
		if cookie.Name == sessionCookie {
			return session{cookie: &http.Cookie{Name: cookie.Name, Value: cookie.Value}, csrf: payload.CSRFToken}, nil
		}
	}
	return session{}, fmt.Errorf("sign in as account %q: no session cookie", username)
}

func logout(client *http.Client, baseURL string, s session) {
	req, err := http.NewRequest(http.MethodPost, baseURL+"/auth/v1/logout", nil)
	if err != nil {
		return
	}
	req.AddCookie(s.cookie)
	req.Header.Set(csrfHeader, s.csrf)
	if resp, err := client.Do(req); err == nil {
		resp.Body.Close()
	}
}

type streamResult struct {
	connected  bool
	status     int
	firstEvent time.Duration
	candles    int
	broken     bool
}

// holdStream keeps one live chart stream open until ctx ends and counts its candle events.
func holdStream(ctx context.Context, opts options, s session, symbol string) streamResult {
	query := url.Values{"symbol": {symbol}, "interval": {opts.interval}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, opts.baseURL+"/api/v1/market/stream?"+query.Encode(), nil)
	if err != nil {
		return streamResult{broken: true}
	}
	req.AddCookie(s.cookie)
	start := time.Now()
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return streamResult{broken: ctx.Err() == nil}
	}
	defer resp.Body.Close()
	result := streamResult{status: resp.StatusCode, connected: resp.StatusCode == http.StatusOK}
	if !result.connected {
		return result
	}
	scanner := bufio.NewScanner(resp.Body)
	for scanner.Scan() {
		if scanner.Text() != "event: candle" {
			continue
		}
		if result.candles == 0 {
			result.firstEvent = time.Since(start)
		}
		result.candles++
	}
	// The stream ends when the load is over (context cancelled); anything else is a break.
	result.broken = ctx.Err() == nil
	return result
}

// browse sends the requests a user of the web app causes, round-robin, until ctx ends.
func browse(ctx context.Context, client *http.Client, opts options, s session, clientIndex int, result *report) {
	symbol := opts.symbols[clientIndex%len(opts.symbols)]
	requests := []struct{ name, path string }{
		{"candles", "/api/v1/market/candles?" + url.Values{"symbol": {symbol}, "interval": {opts.interval}, "limit": {"500"}}.Encode()},
		{"tickers", "/api/v1/market/tickers?" + url.Values{"symbols": {strings.Join(opts.symbols, ",")}}.Encode()},
		{"screener", "/api/v1/market/screener?quote=USDT&limit=50"},
		{"symbols", "/api/v1/market/symbols?query=" + url.QueryEscape(symbol[:2]) + "&limit=20"},
	}
	for i := clientIndex; ; i++ {
		request := requests[i%len(requests)]
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, opts.baseURL+request.path, nil)
		if err != nil {
			return
		}
		req.AddCookie(s.cookie)
		start := time.Now()
		resp, err := client.Do(req)
		if ctx.Err() != nil {
			return
		}
		status := 0
		if err == nil {
			status = resp.StatusCode
			_, _ = io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
		}
		result.addRequest(request.name, time.Since(start), status)
		select {
		case <-ctx.Done():
			return
		case <-time.After(opts.pause):
		}
	}
}

type report struct {
	mu        sync.Mutex
	opts      options
	latencies map[string][]time.Duration
	failures  map[string]map[int]int
	streams   []streamResult
}

func newReport(opts options) *report {
	return &report{opts: opts, latencies: map[string][]time.Duration{}, failures: map[string]map[int]int{}}
}

func (r *report) addRequest(name string, took time.Duration, status int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if status == http.StatusOK {
		r.latencies[name] = append(r.latencies[name], took)
		return
	}
	if r.failures[name] == nil {
		r.failures[name] = map[int]int{}
	}
	r.failures[name][status]++
}

func (r *report) addStream(result streamResult) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.streams = append(r.streams, result)
}

// healthy is false when any request failed or any stream could not connect or broke.
func (r *report) healthy() bool {
	for _, result := range r.streams {
		if !result.connected || result.broken {
			return false
		}
	}
	return len(r.failures) == 0
}

// percentile returns the p-th percentile (0..100) of sorted durations, nearest rank.
func percentile(sorted []time.Duration, p float64) time.Duration {
	if len(sorted) == 0 {
		return 0
	}
	rank := int(float64(len(sorted))*p/100+0.5) - 1
	return sorted[min(max(rank, 0), len(sorted)-1)]
}

func (r *report) print(out io.Writer) {
	fmt.Fprintf(out, "%d clients on %d account(s) for %s against %s\n\n", r.opts.clients, accounts(r.opts.clients, r.opts.perAccount), r.opts.duration, r.opts.baseURL)
	table := tabwriter.NewWriter(out, 0, 0, 2, ' ', tabwriter.AlignRight)
	fmt.Fprintln(table, "request\tok\tfailed\tp50\tp95\tp99\tmax\t")
	names := make([]string, 0, len(r.latencies)+len(r.failures))
	for name := range r.latencies {
		names = append(names, name)
	}
	for name := range r.failures {
		if _, ok := r.latencies[name]; !ok {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	for _, name := range names {
		sorted := slices.Clone(r.latencies[name])
		slices.Sort(sorted)
		failed := 0
		for _, count := range r.failures[name] {
			failed += count
		}
		fmt.Fprintf(table, "%s\t%d\t%d\t%s\t%s\t%s\t%s\t\n", name, len(sorted), failed,
			round(percentile(sorted, 50)), round(percentile(sorted, 95)), round(percentile(sorted, 99)), round(percentile(sorted, 100)))
	}
	_ = table.Flush()
	for name, statuses := range r.failures {
		fmt.Fprintf(out, "  %s failures by status (0 = no response): %v\n", name, statuses)
	}

	connected, broken, candles := 0, 0, 0
	var firsts []time.Duration
	refused := map[int]int{}
	for _, result := range r.streams {
		if result.connected {
			connected++
		} else {
			refused[result.status]++
		}
		if result.broken {
			broken++
		}
		candles += result.candles
		if result.candles > 0 {
			firsts = append(firsts, result.firstEvent)
		}
	}
	slices.Sort(firsts)
	fmt.Fprintf(out, "\nlive streams: %d connected, %d refused %v, %d broken; %d candle events, first event p50 %s, max %s\n",
		connected, len(r.streams)-connected, refused, broken, candles, round(percentile(firsts, 50)), round(percentile(firsts, 100)))
}

func round(d time.Duration) time.Duration {
	return d.Round(time.Millisecond)
}
