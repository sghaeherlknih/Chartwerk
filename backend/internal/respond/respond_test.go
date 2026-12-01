package respond_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/respond"
)

func TestJSONWritesStatusHeadersAndBody(t *testing.T) {
	recorder := httptest.NewRecorder()

	err := respond.JSON(recorder, http.StatusCreated, map[string]string{"status": "ok"})

	require.NoError(t, err)
	assert.Equal(t, http.StatusCreated, recorder.Code)
	assert.Equal(t, "application/json; charset=utf-8", recorder.Header().Get("Content-Type"))
	assert.Equal(t, "nosniff", recorder.Header().Get("X-Content-Type-Options"))
	assert.Equal(t, "no-store", recorder.Header().Get("Cache-Control"))
	assert.JSONEq(t, `{"status":"ok"}`, recorder.Body.String())
}

func TestJSONWritesNothingWhenEncodingFails(t *testing.T) {
	recorder := httptest.NewRecorder()
	unencodable := map[string]any{"channel": make(chan int)}

	err := respond.JSON(recorder, http.StatusOK, unencodable)

	require.Error(t, err)
	assert.Empty(t, recorder.Body.String(), "a failed encoding must not leave a partial body")
	assert.Empty(t, recorder.Header().Get("Content-Type"))
}
