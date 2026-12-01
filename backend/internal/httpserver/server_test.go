package httpserver_test

import (
	"context"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/config"
	"backend/internal/httpserver"
)

func testHTTPConfig() config.HTTPConfig {
	return config.HTTPConfig{
		Port:              3100,
		ReadHeaderTimeout: time.Second,
		ReadTimeout:       2 * time.Second,
		WriteTimeout:      3 * time.Second,
		IdleTimeout:       4 * time.Second,
		ShutdownTimeout:   time.Second,
		MaxBodyBytes:      1024,
	}
}

func TestNewSetsEveryTimeout(t *testing.T) {
	server := httpserver.New(testHTTPConfig(), http.NotFoundHandler())

	assert.Equal(t, ":3100", server.Addr)
	assert.Equal(t, time.Second, server.ReadHeaderTimeout)
	assert.Equal(t, 2*time.Second, server.ReadTimeout)
	assert.Equal(t, 3*time.Second, server.WriteTimeout)
	assert.Equal(t, 4*time.Second, server.IdleTimeout)
}

func TestServeAnswersRequestsAndStopsWhenContextIsCancelled(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	server := httpserver.New(testHTTPConfig(), handler)
	ctx, cancel := context.WithCancel(context.Background())
	finished := make(chan error, 1)
	go func() {
		finished <- httpserver.Serve(ctx, server, listener, time.Second)
	}()

	client := &http.Client{Timeout: 2 * time.Second}
	response, err := client.Get("http://" + listener.Addr().String() + "/")
	require.NoError(t, err)
	require.NoError(t, response.Body.Close())
	assert.Equal(t, http.StatusNoContent, response.StatusCode)

	cancel()
	select {
	case err := <-finished:
		assert.NoError(t, err, "a cancelled context must lead to a clean shutdown")
	case <-time.After(5 * time.Second):
		t.Fatal("server did not shut down after the context was cancelled")
	}
}

func TestServeReportsAListenerThatFails(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	require.NoError(t, listener.Close())
	server := httpserver.New(testHTTPConfig(), http.NotFoundHandler())

	err = httpserver.Serve(context.Background(), server, listener, time.Second)

	require.Error(t, err)
	assert.ErrorContains(t, err, "serve http")
}
