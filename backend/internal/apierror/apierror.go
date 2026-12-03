// Package apierror defines the single error envelope every backend route returns.
//
// The backend is not localised (i18n.md): it sends a stable machine-readable code plus an English
// developer message, and the frontend maps the code to a translated text. Messages must never
// contain internal details such as stack traces, SQL or upstream error texts (security.md).
package apierror

import (
	"net/http"

	"backend/internal/logging"
	"backend/internal/respond"
)

// Stable error codes. A published code is part of the API contract and is never renamed.
const (
	CodeInternal           = "internal.error"
	CodeServiceUnavailable = "service.unavailable"
	CodeNotFound           = "request.not_found"
	CodeMethodNotAllowed   = "request.method_not_allowed"
	CodeBodyTooLarge       = "request.body_too_large"
	CodeInvalidBody        = "request.invalid_body"
	CodeValidationFailed   = "request.validation_failed"
	CodeRateLimited        = "request.rate_limited"
	CodeUnsupportedMedia   = "request.unsupported_media_type"

	CodeUnauthenticated        = "auth.unauthenticated"
	CodeInvalidCredentials     = "auth.invalid_credentials"
	CodeForbidden              = "auth.forbidden"
	CodeCSRFInvalid            = "auth.csrf_invalid"
	CodePasswordChangeRequired = "auth.password_change_required"
	CodeWrongCurrentPassword   = "auth.wrong_current_password"
	CodeSetupDisabled          = "auth.setup_disabled"
	CodeSetupCompleted         = "auth.setup_completed"
	CodeSetupCodeInvalid       = "auth.setup_code_invalid"

	// Second sign-in step (passkeys and recovery codes).
	CodeSecondFactorRequired   = "auth.second_factor_required"
	CodeSecondFactorCompleted  = "auth.second_factor_completed"
	CodePasskeyAlreadyEnrolled = "auth.passkey_already_enrolled"
	CodePasskeyNotEnrolled     = "auth.passkey_not_enrolled"
	CodePasskeyInvalid         = "auth.passkey_invalid"
	CodeRecoveryCodeInvalid    = "auth.recovery_code_invalid"

	CodeMarketUnknownSymbol  = "market.unknown_symbol"
	CodeMarketUnavailable    = "market.unavailable"
	CodeMarketTooManyStreams = "market.too_many_streams"
	// CodeMarketUnsupportedInterval: the symbol has no bars of that interval (stocks: seconds).
	CodeMarketUnsupportedInterval = "market.unsupported_interval"

	CodeDrawingNotFound = "drawings.not_found"
	CodeDrawingLimit    = "drawings.limit_reached"

	CodeAlertNotFound       = "alerts.not_found"
	CodeAlertLimit          = "alerts.limit_reached"
	CodeAlertTooManyStreams = "alerts.too_many_streams"

	CodeWatchlistNotFound = "watchlists.not_found"
	CodeWatchlistLimit    = "watchlists.limit_reached"

	CodePaperNotFound          = "paper.not_found"
	CodePaperInsufficientFunds = "paper.insufficient_funds"
	CodePaperTooManyOrders     = "paper.too_many_orders"
	CodePaperUnsupportedSymbol = "paper.unsupported_symbol"
	CodePaperTooManyStreams    = "paper.too_many_streams"

	CodeScriptNotFound = "scripts.not_found"
	CodeScriptLimit    = "scripts.limit_reached"

	CodePushDisabled = "push.disabled"
	CodePushNotFound = "push.not_found"
	CodePushLimit    = "push.limit_reached"

	// CodePortfolioUnavailable: BTCTracker did not answer and no earlier answer is kept.
	CodePortfolioUnavailable = "portfolio.unavailable"

	CodeUserNotFound      = "users.not_found"
	CodeUsernameTaken     = "users.username_taken"
	CodeSelfModification  = "users.self_modification"
	CodeLastAdministrator = "users.last_administrator"

	CodePasskeyNotFound          = "passkeys.not_found"
	CodePasskeyLastOne           = "passkeys.last_one"
	CodePasskeyAlreadyRegistered = "passkeys.already_registered"
	CodePasskeyLimit             = "passkeys.limit_reached"
	CodeSessionNotFound          = "sessions.not_found"
)

// Envelope is the JSON body of every error response.
type Envelope struct {
	Error Detail `json:"error"`
}

// Detail describes one error. RequestID lets a user quote the failing request to an operator.
// Fields lists per-field problems for validation errors.
type Detail struct {
	Code      string       `json:"code"`
	Message   string       `json:"message"`
	RequestID string       `json:"requestId,omitempty"`
	Fields    []FieldIssue `json:"fields,omitempty"`
}

// FieldIssue names one invalid input field and a stable code for the problem, for example
// {"field": "password", "code": "too_short"}.
type FieldIssue struct {
	Field string `json:"field"`
	Code  string `json:"code"`
}

// Write sends an error response with the given status, code and developer message.
// The request's correlation ID is added automatically.
func Write(w http.ResponseWriter, r *http.Request, status int, code, message string) {
	writeDetail(w, r, status, Detail{Code: code, Message: message})
}

// WriteValidation sends a 400 response listing every invalid field.
func WriteValidation(w http.ResponseWriter, r *http.Request, issues []FieldIssue) {
	writeDetail(w, r, http.StatusBadRequest, Detail{
		Code:    CodeValidationFailed,
		Message: "One or more fields are invalid.",
		Fields:  issues,
	})
}

// Internal sends the generic 500 response. Callers log the real cause themselves; it is never
// part of the response.
func Internal(w http.ResponseWriter, r *http.Request) {
	Write(w, r, http.StatusInternalServerError, CodeInternal, "An internal error occurred.")
}

func writeDetail(w http.ResponseWriter, r *http.Request, status int, detail Detail) {
	detail.RequestID = logging.RequestIDFromContext(r.Context())
	// Envelope holds only strings, so encoding cannot fail; a write error means the client is
	// gone and there is nobody left to tell.
	_ = respond.JSON(w, status, Envelope{Error: detail})
}
