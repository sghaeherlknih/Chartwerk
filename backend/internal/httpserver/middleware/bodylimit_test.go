package middleware_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/httpserver/middleware"
)

const testBodyLimit = 16

// readBodyThroughLimit sends body through the middleware and returns what the handler could read.
func readBodyThroughLimit(body string) ([]byte, error) {
	var (
		read    []byte
		readErr error
	)
	handler := middleware.BodyLimit(testBodyLimit)(
		http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			read, readErr = io.ReadAll(r.Body)
		}),
	)
	request := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
	handler.ServeHTTP(httptest.NewRecorder(), request)
	return read, readErr
}

func TestBodyLimitAllowsBodiesWithinTheLimit(t *testing.T) {
	read, err := readBodyThroughLimit("small body")

	require.NoError(t, err)
	assert.Equal(t, "small body", string(read))
}

func TestBodyLimitRejectsOversizedBodies(t *testing.T) {
	_, err := readBodyThroughLimit(strings.Repeat("x", testBodyLimit+1))

	var tooLarge *http.MaxBytesError
	require.ErrorAs(t, err, &tooLarge)
	assert.EqualValues(t, testBodyLimit, tooLarge.Limit)
}
