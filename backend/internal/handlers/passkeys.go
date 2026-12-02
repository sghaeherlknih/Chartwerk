package handlers

import (
	"mime"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/go-webauthn/webauthn/protocol"

	"backend/internal/accounts"
	"backend/internal/apierror"
	"backend/internal/security"
	"backend/internal/store"
)

// The second sign-in step (/auth/v1/passkeys/*, /auth/v1/recovery) and the security overview of
// a fully signed-in user (/api/v1/account/*). The router puts the second-step routes behind the
// session check only, and the account routes behind the complete sign-in.

// Brute-force limits of the second step. Passkey signatures cannot be guessed, but recovery codes
// are typed, and every failed attempt is worth slowing down.
const (
	secondStepAttemptsPerUser = 10
	secondStepAttemptsPerIP   = 30

	// URLParamPasskeyID and URLParamSessionID are the chi route parameters of the account routes.
	URLParamPasskeyID = "passkeyID"
	URLParamSessionID = "sessionID"

	fieldCode = "code"
)

type enrollmentResponse struct {
	Session sessionResponse `json:"session"`
	// RecoveryCodes are secrets, returned exactly once; respond.JSON marks the answer no-store.
	RecoveryCodes []string `json:"recoveryCodes"`
}

type recoveryRequest struct {
	Code string `json:"code"`
}

type passkeyNameRequest struct {
	Name string `json:"name"`
}

type passkeyResponse struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	CreatedAt  time.Time  `json:"createdAt"`
	LastUsedAt *time.Time `json:"lastUsedAt"`
}

type passkeyListResponse struct {
	Items []passkeyResponse `json:"items"`
}

type recoveryStatusResponse struct {
	Unused int `json:"unused"`
}

type recoveryCodesResponse struct {
	RecoveryCodes []string `json:"recoveryCodes"`
}

type accountSessionResponse struct {
	ID         string    `json:"id"`
	Device     string    `json:"device"`
	CreatedAt  time.Time `json:"createdAt"`
	LastSeenAt time.Time `json:"lastSeenAt"`
	Verified   bool      `json:"verified"`
	Current    bool      `json:"current"`
}

type accountSessionListResponse struct {
	Items []accountSessionResponse `json:"items"`
}

type revokedSessionsResponse struct {
	Revoked int64 `json:"revoked"`
}

// PasskeyEnrollBegin starts enrolling the first passkey of a password-step session.
func (h *AuthHandler) PasskeyEnrollBegin(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r)
	if !ok {
		return
	}
	options, err := h.accounts.BeginPasskeyEnrollment(r.Context(), principal)
	if err != nil {
		h.writeAccountError(w, r, "begin passkey enrollment", err)
		return
	}
	writeJSON(w, r, h.logger, http.StatusOK, options)
}

// PasskeyEnrollFinish stores the first passkey, completes the sign-in and returns the recovery
// codes once.
func (h *AuthHandler) PasskeyEnrollFinish(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r)
	if !ok || !h.requireJSON(w, r) {
		return
	}
	parsed, err := protocol.ParseCredentialCreationResponseBody(r.Body)
	if err != nil {
		reject(w, r, h.logger, http.StatusBadRequest, apierror.CodePasskeyInvalid, "The passkey response is malformed.")
		return
	}
	enrollment, err := h.accounts.FinishPasskeyEnrollment(r.Context(), principal, parsed, accounts.DescribeDevice(r.UserAgent()))
	if err != nil {
		h.writeAccountError(w, r, "finish passkey enrollment", err)
		return
	}
	security.SetSessionCookie(w, enrollment.Session.Token, enrollment.Session.ExpiresAt)
	writeJSON(w, r, h.logger, http.StatusOK, enrollmentResponse{
		Session:       sessionBody(enrollment.Session.Principal),
		RecoveryCodes: enrollment.RecoveryCodes,
	})
}

// PasskeyVerifyBegin starts the proof of possession for a password-step session.
func (h *AuthHandler) PasskeyVerifyBegin(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r)
	if !ok {
		return
	}
	options, err := h.accounts.BeginPasskeyVerification(r.Context(), principal)
	if err != nil {
		h.writeAccountError(w, r, "begin passkey verification", err)
		return
	}
	writeJSON(w, r, h.logger, http.StatusOK, options)
}

// PasskeyVerifyFinish checks the signature made with the passkey and completes the sign-in.
func (h *AuthHandler) PasskeyVerifyFinish(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r)
	if !ok || !h.requireJSON(w, r) || !h.allowSecondStep(w, r, principal) {
		return
	}
	parsed, err := protocol.ParseCredentialRequestResponseBody(r.Body)
	if err != nil {
		reject(w, r, h.logger, http.StatusBadRequest, apierror.CodePasskeyInvalid, "The passkey response is malformed.")
		return
	}
	issued, err := h.accounts.FinishPasskeyVerification(r.Context(), principal, parsed, accounts.DescribeDevice(r.UserAgent()))
	if err != nil {
		h.writeAccountError(w, r, "finish passkey verification", err)
		return
	}
	h.secondStepByUser.Reset(principal.UserID)
	h.startSession(w, r, http.StatusOK, issued)
}

// RecoveryCode completes the sign-in of a password-step session with a one-time recovery code.
func (h *AuthHandler) RecoveryCode(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r)
	if !ok {
		return
	}
	var input recoveryRequest
	if !decodeJSON(w, r, h.logger, &input) {
		return
	}
	if strings.TrimSpace(input.Code) == "" || len(input.Code) > maxRecoveryCodeInput {
		rejectFields(w, r, h.logger, []apierror.FieldIssue{{Field: fieldCode, Code: security.IssueInvalidValue}})
		return
	}
	if !h.allowSecondStep(w, r, principal) {
		return
	}
	issued, err := h.accounts.RedeemRecoveryCode(r.Context(), principal, input.Code, accounts.DescribeDevice(r.UserAgent()))
	if err != nil {
		h.writeAccountError(w, r, "redeem recovery code", err)
		return
	}
	h.secondStepByUser.Reset(principal.UserID)
	h.startSession(w, r, http.StatusOK, issued)
}

// maxRecoveryCodeInput caps the typed code before it reaches the business layer.
const maxRecoveryCodeInput = 64

// ListPasskeys returns the signed-in user's passkeys.
func (h *AuthHandler) ListPasskeys(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r)
	if !ok {
		return
	}
	passkeys, err := h.accounts.ListPasskeys(r.Context(), principal)
	if err != nil {
		h.internalError(w, r, "list passkeys", err)
		return
	}
	items := make([]passkeyResponse, 0, len(passkeys))
	for _, passkey := range passkeys {
		items = append(items, toPasskeyResponse(passkey))
	}
	writeJSON(w, r, h.logger, http.StatusOK, passkeyListResponse{Items: items})
}

// AddPasskeyBegin starts adding a further passkey to the signed-in user's account.
func (h *AuthHandler) AddPasskeyBegin(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r)
	if !ok {
		return
	}
	name, ok := h.passkeyName(w, r)
	if !ok {
		return
	}
	options, err := h.accounts.BeginPasskeyAddition(r.Context(), principal, name)
	if err != nil {
		h.writeAccountError(w, r, "begin passkey addition", err)
		return
	}
	writeJSON(w, r, h.logger, http.StatusOK, options)
}

// AddPasskeyFinish stores the further passkey.
func (h *AuthHandler) AddPasskeyFinish(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r)
	if !ok || !h.requireJSON(w, r) {
		return
	}
	parsed, err := protocol.ParseCredentialCreationResponseBody(r.Body)
	if err != nil {
		reject(w, r, h.logger, http.StatusBadRequest, apierror.CodePasskeyInvalid, "The passkey response is malformed.")
		return
	}
	added, err := h.accounts.FinishPasskeyAddition(r.Context(), principal, parsed)
	if err != nil {
		h.writeAccountError(w, r, "finish passkey addition", err)
		return
	}
	writeJSON(w, r, h.logger, http.StatusCreated, toPasskeyResponse(added))
}

// RenamePasskey changes the name of one of the signed-in user's passkeys.
func (h *AuthHandler) RenamePasskey(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r)
	if !ok {
		return
	}
	id, ok := h.idParam(w, r, URLParamPasskeyID, apierror.CodePasskeyNotFound, "The passkey does not exist.")
	if !ok {
		return
	}
	name, ok := h.passkeyName(w, r)
	if !ok {
		return
	}
	renamed, err := h.accounts.RenamePasskey(r.Context(), principal, id, name)
	if err != nil {
		h.writeAccountError(w, r, "rename passkey", err)
		return
	}
	writeJSON(w, r, h.logger, http.StatusOK, toPasskeyResponse(renamed))
}

// DeletePasskey removes one of the signed-in user's passkeys (never the last).
func (h *AuthHandler) DeletePasskey(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r)
	if !ok {
		return
	}
	id, ok := h.idParam(w, r, URLParamPasskeyID, apierror.CodePasskeyNotFound, "The passkey does not exist.")
	if !ok {
		return
	}
	if err := h.accounts.DeletePasskey(r.Context(), principal, id); err != nil {
		h.writeAccountError(w, r, "delete passkey", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// RecoveryCodeStatus returns how many recovery codes the signed-in user has left.
func (h *AuthHandler) RecoveryCodeStatus(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r)
	if !ok {
		return
	}
	unused, err := h.accounts.RecoveryCodeStatus(r.Context(), principal)
	if err != nil {
		h.internalError(w, r, "recovery code status", err)
		return
	}
	writeJSON(w, r, h.logger, http.StatusOK, recoveryStatusResponse{Unused: unused})
}

// RenewRecoveryCodes replaces the signed-in user's recovery codes and returns the new ones once.
func (h *AuthHandler) RenewRecoveryCodes(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r)
	if !ok {
		return
	}
	codes, err := h.accounts.RenewRecoveryCodes(r.Context(), principal)
	if err != nil {
		h.internalError(w, r, "renew recovery codes", err)
		return
	}
	writeJSON(w, r, h.logger, http.StatusOK, recoveryCodesResponse{RecoveryCodes: codes})
}

// ListSessions returns the signed-in user's active sessions.
func (h *AuthHandler) ListSessions(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r)
	if !ok {
		return
	}
	sessions, err := h.accounts.ListSessions(r.Context(), principal)
	if err != nil {
		h.internalError(w, r, "list sessions", err)
		return
	}
	items := make([]accountSessionResponse, 0, len(sessions))
	for _, session := range sessions {
		items = append(items, accountSessionResponse{
			ID: session.ID, Device: session.Device, CreatedAt: session.CreatedAt, LastSeenAt: session.LastSeenAt,
			Verified: session.Verified, Current: session.Current,
		})
	}
	writeJSON(w, r, h.logger, http.StatusOK, accountSessionListResponse{Items: items})
}

// RevokeSession ends another session of the signed-in user.
func (h *AuthHandler) RevokeSession(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r)
	if !ok {
		return
	}
	id, ok := h.idParam(w, r, URLParamSessionID, apierror.CodeSessionNotFound, "The session does not exist.")
	if !ok {
		return
	}
	if err := h.accounts.RevokeSession(r.Context(), principal, id); err != nil {
		h.writeAccountError(w, r, "revoke session", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// RevokeOtherSessions ends every session of the signed-in user except the current one.
func (h *AuthHandler) RevokeOtherSessions(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r)
	if !ok {
		return
	}
	revoked, err := h.accounts.RevokeOtherSessions(r.Context(), principal)
	if err != nil {
		h.internalError(w, r, "revoke other sessions", err)
		return
	}
	writeJSON(w, r, h.logger, http.StatusOK, revokedSessionsResponse{Revoked: revoked})
}

// principal returns the authenticated principal or writes 401.
func (h *AuthHandler) principal(w http.ResponseWriter, r *http.Request) (security.Principal, bool) {
	principal, ok := security.PrincipalFromContext(r.Context())
	if !ok {
		apierror.Write(w, r, http.StatusUnauthorized, apierror.CodeUnauthenticated, "Sign-in is required.")
	}
	return principal, ok
}

// requireJSON accepts only application/json bodies, like decodeJSON does for the other routes: a
// cross-site HTML form cannot send that content type.
func (h *AuthHandler) requireJSON(w http.ResponseWriter, r *http.Request) bool {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != contentTypeJSON {
		reject(w, r, h.logger, http.StatusUnsupportedMediaType, apierror.CodeUnsupportedMedia, "The request body must be JSON.")
		return false
	}
	return true
}

// allowSecondStep applies the brute-force limits of the second step per account and per client.
func (h *AuthHandler) allowSecondStep(w http.ResponseWriter, r *http.Request, principal security.Principal) bool {
	return h.allow(w, r, h.secondStepByIP, "ip", h.clientIP.ClientIP(r)) &&
		h.allow(w, r, h.secondStepByUser, "account", principal.UserID)
}

// passkeyName decodes and checks the {"name": ...} body of the passkey routes.
func (h *AuthHandler) passkeyName(w http.ResponseWriter, r *http.Request) (string, bool) {
	var input passkeyNameRequest
	if !decodeJSON(w, r, h.logger, &input) {
		return "", false
	}
	name := strings.TrimSpace(input.Name)
	if utf8.RuneCountInString(name) > accounts.MaxPasskeyNameLength {
		rejectFields(w, r, h.logger, []apierror.FieldIssue{{Field: fieldName, Code: security.IssueTooLong}})
		return "", false
	}
	if strings.ContainsFunc(name, func(c rune) bool { return c < 0x20 || c == 0x7f }) {
		rejectFields(w, r, h.logger, []apierror.FieldIssue{{Field: fieldName, Code: security.IssueInvalidValue}})
		return "", false
	}
	return name, true
}

// idParam reads a UUID route parameter; anything else is answered as not found.
func (h *AuthHandler) idParam(w http.ResponseWriter, r *http.Request, name, code, message string) (string, bool) {
	id := chi.URLParam(r, name)
	if !uuidPattern.MatchString(id) {
		reject(w, r, h.logger, http.StatusNotFound, code, message)
		return "", false
	}
	return id, true
}

func toPasskeyResponse(passkey store.PasskeyInfo) passkeyResponse {
	return passkeyResponse{ID: passkey.ID, Name: passkey.Name, CreatedAt: passkey.CreatedAt, LastUsedAt: passkey.LastUsedAt}
}
