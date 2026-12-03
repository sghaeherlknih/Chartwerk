package handlers

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"backend/internal/accounts"
	"backend/internal/apierror"
	"backend/internal/logging"
	"backend/internal/security"
)

const (
	eventInternalError  = "request.internal_error"
	eventClientCanceled = "request.client_canceled"
)

// accountErrorResponse describes how one accounts error is presented to the client.
type accountErrorResponse struct {
	status  int
	code    string
	message string
	field   string
}

// accountErrors maps every business error of the accounts package to a stable response.
var accountErrors = map[error]accountErrorResponse{
	accounts.ErrInvalidCredentials:   {http.StatusUnauthorized, apierror.CodeInvalidCredentials, "Username or password is wrong.", ""},
	accounts.ErrSetupDisabled:        {http.StatusNotFound, apierror.CodeSetupDisabled, "Setup is not enabled on this server.", ""},
	accounts.ErrSetupCompleted:       {http.StatusConflict, apierror.CodeSetupCompleted, "Setup has already been completed.", ""},
	accounts.ErrSetupCodeInvalid:     {http.StatusForbidden, apierror.CodeSetupCodeInvalid, "The setup code is wrong.", ""},
	accounts.ErrWrongCurrentPassword: {http.StatusBadRequest, apierror.CodeWrongCurrentPassword, "The current password is wrong.", ""},
	accounts.ErrUserNotFound:         {http.StatusNotFound, apierror.CodeUserNotFound, "The user does not exist.", ""},
	accounts.ErrUsernameTaken:        {http.StatusConflict, apierror.CodeUsernameTaken, "The username is already taken.", ""},
	accounts.ErrSelfModification:     {http.StatusConflict, apierror.CodeSelfModification, "Administrators cannot do this to their own account.", ""},
	accounts.ErrLastAdministrator:    {http.StatusConflict, apierror.CodeLastAdministrator, "The last active administrator cannot be removed.", ""},
	accounts.ErrPasswordUnchanged:    {http.StatusBadRequest, apierror.CodeValidationFailed, "", security.FieldNewPassword},

	accounts.ErrSecondFactorCompleted:    {http.StatusConflict, apierror.CodeSecondFactorCompleted, "The sign-in is already complete.", ""},
	accounts.ErrPasskeyAlreadyEnrolled:   {http.StatusForbidden, apierror.CodePasskeyAlreadyEnrolled, "The account already has a passkey; confirm with it.", ""},
	accounts.ErrPasskeyNotEnrolled:       {http.StatusConflict, apierror.CodePasskeyNotEnrolled, "No passkey is enrolled for this account.", ""},
	accounts.ErrPasskeyInvalid:           {http.StatusUnauthorized, apierror.CodePasskeyInvalid, "The passkey response was not accepted.", ""},
	accounts.ErrRecoveryCodeInvalid:      {http.StatusUnauthorized, apierror.CodeRecoveryCodeInvalid, "The recovery code is wrong or already used.", ""},
	accounts.ErrPasskeyNotFound:          {http.StatusNotFound, apierror.CodePasskeyNotFound, "The passkey does not exist.", ""},
	accounts.ErrLastPasskey:              {http.StatusConflict, apierror.CodePasskeyLastOne, "The only passkey of an account cannot be removed.", ""},
	accounts.ErrPasskeyAlreadyRegistered: {http.StatusConflict, apierror.CodePasskeyAlreadyRegistered, "This passkey is already registered.", ""},
	accounts.ErrPasskeyLimit:             {http.StatusConflict, apierror.CodePasskeyLimit, "The account has the maximum number of passkeys.", ""},
	accounts.ErrSessionNotFound:          {http.StatusNotFound, apierror.CodeSessionNotFound, "The session does not exist.", ""},
}

// issueSameAsCurrent is the field issue code for a new password equal to the current one.
const issueSameAsCurrent = "same_as_current"

// writeKnownAccountError writes the response for a known accounts error and reports whether err
// was one. Unknown errors are left to the caller, which logs them and answers 500.
func writeKnownAccountError(w http.ResponseWriter, r *http.Request, err error) bool {
	for known, response := range accountErrors {
		if !errors.Is(err, known) {
			continue
		}
		if response.field != "" {
			apierror.WriteValidation(w, r, []apierror.FieldIssue{{Field: response.field, Code: issueSameAsCurrent}})
			return true
		}
		apierror.Write(w, r, response.status, response.code, response.message)
		return true
	}
	return false
}

// logInternalError records an unexpected failure. The error text goes to the log only. A request
// the client gave up on (a closed tab, a reload) failed for that reason; it is logged at debug level
// so it does not read like an outage.
func logInternalError(logger *logging.Logger, r *http.Request, operation string, err error) {
	if errors.Is(r.Context().Err(), context.Canceled) {
		logger.Debug(r.Context(), eventClientCanceled, "request canceled by the client",
			slog.String("operation", operation), slog.String("error", err.Error()))
		return
	}
	logger.Error(r.Context(), eventInternalError, "request failed unexpectedly",
		slog.String("operation", operation), slog.String("error", err.Error()))
}
