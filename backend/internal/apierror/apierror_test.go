package apierror_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"backend/internal/apierror"
	"backend/internal/logging"
)

func decodeEnvelope(t *testing.T, recorder *httptest.ResponseRecorder) apierror.Envelope {
	t.Helper()
	var envelope apierror.Envelope
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &envelope))
	return envelope
}

func TestWriteProducesEnvelopeWithRequestID(t *testing.T) {
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/anything", nil)
	request = request.WithContext(logging.ContextWithRequestID(request.Context(), "REQ-1"))

	apierror.Write(recorder, request, http.StatusNotFound, apierror.CodeNotFound, "No such route.")

	assert.Equal(t, http.StatusNotFound, recorder.Code)
	envelope := decodeEnvelope(t, recorder)
	assert.Equal(t, apierror.CodeNotFound, envelope.Error.Code)
	assert.Equal(t, "No such route.", envelope.Error.Message)
	assert.Equal(t, "REQ-1", envelope.Error.RequestID)
}

func TestWriteOmitsRequestIDWhenUnknown(t *testing.T) {
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/anything", nil)

	apierror.Write(recorder, request, http.StatusBadRequest, apierror.CodeInvalidBody, "Bad body.")

	assert.NotContains(t, recorder.Body.String(), "requestId")
}

func TestWriteValidationListsEveryField(t *testing.T) {
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/anything", nil)

	apierror.WriteValidation(recorder, request, []apierror.FieldIssue{
		{Field: "username", Code: "invalid_format"},
		{Field: "password", Code: "too_short"},
	})

	assert.Equal(t, http.StatusBadRequest, recorder.Code)
	envelope := decodeEnvelope(t, recorder)
	assert.Equal(t, apierror.CodeValidationFailed, envelope.Error.Code)
	assert.Equal(t, []apierror.FieldIssue{
		{Field: "username", Code: "invalid_format"},
		{Field: "password", Code: "too_short"},
	}, envelope.Error.Fields)
}

func TestWriteOmitsFieldsWhenThereAreNone(t *testing.T) {
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/anything", nil)

	apierror.Write(recorder, request, http.StatusForbidden, apierror.CodeForbidden, "No.")

	assert.NotContains(t, recorder.Body.String(), "fields")
}

func TestInternalHidesDetails(t *testing.T) {
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/anything", nil)

	apierror.Internal(recorder, request)

	assert.Equal(t, http.StatusInternalServerError, recorder.Code)
	envelope := decodeEnvelope(t, recorder)
	assert.Equal(t, apierror.CodeInternal, envelope.Error.Code)
	assert.Equal(t, "An internal error occurred.", envelope.Error.Message)
}
