package middleware_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"backend/internal/httpserver/middleware"
	"backend/internal/logging"
)

// serveWithRequestID runs the middleware once and returns the ID the handler saw plus the response.
func serveWithRequestID(inboundID string) (string, *httptest.ResponseRecorder) {
	var seenByHandler string
	handler := middleware.RequestID(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		seenByHandler = logging.RequestIDFromContext(r.Context())
	}))
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	if inboundID != "" {
		request.Header.Set(middleware.HeaderRequestID, inboundID)
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return seenByHandler, recorder
}

func TestRequestIDGeneratesIDWhenMissing(t *testing.T) {
	seen, recorder := serveWithRequestID("")

	assert.NotEmpty(t, seen)
	assert.Equal(t, seen, recorder.Header().Get(middleware.HeaderRequestID))
}

func TestRequestIDGeneratesDistinctIDs(t *testing.T) {
	first, _ := serveWithRequestID("")
	second, _ := serveWithRequestID("")

	assert.NotEqual(t, first, second)
}

func TestRequestIDKeepsWellFormedInboundID(t *testing.T) {
	seen, recorder := serveWithRequestID("abc-DEF_12345")

	assert.Equal(t, "abc-DEF_12345", seen)
	assert.Equal(t, "abc-DEF_12345", recorder.Header().Get(middleware.HeaderRequestID))
}

func TestRequestIDReplacesUnsafeInboundID(t *testing.T) {
	unsafeIDs := map[string]string{
		"log injection with line break": "abcdefgh\n{\"severity\":\"ERROR\"}",
		"too short":                     "abc",
		"oversized":                     strings.Repeat("a", 500),
		"contains spaces":               "abcd efgh ijkl",
	}
	for name, inbound := range unsafeIDs {
		t.Run(name, func(t *testing.T) {
			seen, _ := serveWithRequestID(inbound)

			assert.NotEqual(t, inbound, seen)
			assert.Regexp(t, `^[A-Za-z0-9_-]{8,64}$`, seen)
		})
	}
}
