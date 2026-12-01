// Package testserver runs the complete backend behind a local HTTPS server for HTTP-level
// integration tests. It is imported by tests only.
package testserver

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"backend/internal/app"
	"backend/internal/config"
	"backend/internal/logging"
	"backend/internal/testsupport"
)

// Synthetic values used by the HTTP integration tests - never real credentials.
const (
	SetupCode      = "synthetic-setup-code-0123456789"
	AdminUsername  = "admin"
	AdminPassword  = "admin password for tests"
	ClientIPHeader = "X-Real-Ip"
)

// Server is the complete backend (real router, real database) behind a local HTTPS listener.
// HTTPS matters: the session cookie is Secure, so a cookie jar only sends it over TLS.
type Server struct {
	t    *testing.T
	URL  string
	tls  *httptest.Server
	logs *syncBuffer
}

// NewServer starts the backend on a fresh database with setup enabled and the client IP taken
// from X-Real-Ip, as behind the production proxy. Market data points at an address where
// nothing listens; tests that need market data use NewServerWith.
func NewServer(t *testing.T) *Server {
	t.Helper()
	return NewServerWith(t, func(cfg *config.Config) {
		cfg.Market.RESTURL = "http://127.0.0.1:1"
		cfg.Market.StreamURL = "ws://127.0.0.1:1"
	})
}

// NewServerWith is NewServer with a hook that adjusts the configuration before start-up.
func NewServerWith(t *testing.T, configure func(cfg *config.Config)) *Server {
	t.Helper()
	database := testsupport.NewDatabase(t) // fails with setup instructions when no test database is configured
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		t.Fatalf("load configuration: %v", err)
	}
	cfg.Database = database
	cfg.Auth.SetupCode = SetupCode
	cfg.Auth.ClientIPHeader = ClientIPHeader
	configure(&cfg)

	logs := &syncBuffer{}
	application, err := app.New(context.Background(), cfg, logging.New(logs, slog.LevelDebug))
	if err != nil {
		t.Fatalf("start backend: %v", err)
	}
	server := httptest.NewTLSServer(application.Handler())
	t.Cleanup(func() {
		server.Close()
		application.Close()
	})
	return &Server{t: t, URL: server.URL, tls: server, logs: logs}
}

// Logs returns everything the backend logged so far.
func (s *Server) Logs() string {
	return s.logs.String()
}

// NewClient returns a browser-like client with its own cookie jar.
func (s *Server) NewClient() *Client {
	s.t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		s.t.Fatalf("create cookie jar: %v", err)
	}
	// httptest.Server.Client returns one shared client; each test client needs its own jar, so
	// only the TLS-trusting transport is reused.
	httpClient := &http.Client{Transport: s.tls.Client().Transport, Jar: jar}
	return &Client{t: s.t, base: s.URL, http: httpClient, headers: http.Header{}}
}

// AdminClient completes setup and returns the signed-in administrator's client.
func (s *Server) AdminClient() *Client {
	s.t.Helper()
	client := s.NewClient()
	response := client.Do(http.MethodPost, "/auth/v1/setup", map[string]string{
		"code": SetupCode, "username": AdminUsername, "password": AdminPassword,
	})
	if response.Status != http.StatusCreated {
		s.t.Fatalf("setup failed with %d: %s", response.Status, response.Body)
	}
	return client
}

// Client sends JSON requests and keeps the session cookie and CSRF token like the frontend does.
type Client struct {
	t       *testing.T
	base    string
	http    *http.Client
	headers http.Header
	CSRF    string
}

// OpenStream starts a GET request and returns the response without reading its body, for
// Server-Sent Events. The caller must close the body.
func (c *Client) OpenStream(ctx context.Context, path string) *http.Response {
	c.t.Helper()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+path, nil)
	if err != nil {
		c.t.Fatalf("build stream request: %v", err)
	}
	request.Header.Set("Accept", "text/event-stream")
	response, err := c.http.Do(request)
	if err != nil {
		c.t.Fatalf("open stream: %v", err)
	}
	return response
}

// Response is a fully read HTTP response.
type Response struct {
	Status int
	Header http.Header
	Body   []byte
}

// SetHeader sends header with every following request (e.g. a client IP).
func (c *Client) SetHeader(name, value string) {
	c.headers.Set(name, value)
}

// Do sends body as JSON (nil sends no body) with the CSRF token, and remembers the CSRF token
// of any session response.
func (c *Client) Do(method, path string, body any) Response {
	c.t.Helper()
	var payload []byte
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			c.t.Fatalf("encode request: %v", err)
		}
		payload = encoded
	}
	return c.DoRaw(method, path, "application/json", payload)
}

// DoRaw sends payload with the given content type.
func (c *Client) DoRaw(method, path, contentType string, payload []byte) Response {
	c.t.Helper()
	request, err := http.NewRequest(method, c.base+path, bytes.NewReader(payload))
	if err != nil {
		c.t.Fatalf("build request: %v", err)
	}
	for name, values := range c.headers {
		request.Header[name] = values
	}
	if payload != nil {
		request.Header.Set("Content-Type", contentType)
	}
	if c.CSRF != "" {
		request.Header.Set("X-CSRF-Token", c.CSRF)
	}
	httpResponse, err := c.http.Do(request)
	if err != nil {
		c.t.Fatalf("send request: %v", err)
	}
	defer func() { _ = httpResponse.Body.Close() }()
	body, err := io.ReadAll(httpResponse.Body)
	if err != nil {
		c.t.Fatalf("read response: %v", err)
	}
	response := Response{Status: httpResponse.StatusCode, Header: httpResponse.Header, Body: body}
	c.rememberCSRF(response)
	return response
}

func (c *Client) rememberCSRF(response Response) {
	var session struct {
		CSRFToken string `json:"csrfToken"`
	}
	if json.Unmarshal(response.Body, &session) == nil && session.CSRFToken != "" {
		c.CSRF = session.CSRFToken
	}
}

// Decode unmarshals the response body into dst. dst is `any` because tests decode many shapes.
func (r Response) Decode(t *testing.T, dst any) {
	t.Helper()
	if err := json.Unmarshal(r.Body, dst); err != nil {
		t.Fatalf("decode response %q: %v", r.Body, err)
	}
}

// ErrorCode returns the error code of an error envelope, or "" for other bodies.
func (r Response) ErrorCode() string {
	var envelope struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	_ = json.Unmarshal(r.Body, &envelope)
	return envelope.Error.Code
}

// SessionCookie returns the Set-Cookie header for the session cookie, or "".
func (r Response) SessionCookie() string {
	for _, header := range r.Header.Values("Set-Cookie") {
		if strings.HasPrefix(header, "__Host-session=") {
			return header
		}
	}
	return ""
}

// syncBuffer is a bytes.Buffer safe for the server's concurrent log writes.
type syncBuffer struct {
	mu     sync.Mutex
	buffer bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buffer.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buffer.String()
}
