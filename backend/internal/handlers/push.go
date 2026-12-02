package handlers

import (
	"crypto/ecdh"
	"encoding/base64"
	"errors"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"

	"backend/internal/apierror"
	"backend/internal/logging"
	"backend/internal/push"
	"backend/internal/security"
	"backend/internal/store"
)

// URLParamPushSubscriptionID is the chi route parameter holding a push subscription id.
const URLParamPushSubscriptionID = "subscriptionID"

// Push limits.
const (
	// MaxPushSubscriptionsPerUser bounds the devices per account (phone, tablet, a few browsers).
	MaxPushSubscriptionsPerUser = 10
	maxPushLabelLength          = 60
	// Test messages go to real devices through third-party push services, so they are rare.
	pushTestsPerUser = 5
	pushTestWindow   = 10 * time.Minute

	eventPushTestLimited = "push.test_rate_limited"
)

// PushHandler manages the signed-in user's Web Push devices under /api/v1/push. Every query is
// scoped to the user from the session. Endpoints and keys are accepted but never returned.
type PushHandler struct {
	store   *store.Store
	service *push.Service // nil when push is not configured
	tests   *security.RateLimiter
	logger  *logging.Logger
}

// NewPushHandler returns the push handler; service may be nil (push off).
func NewPushHandler(st *store.Store, service *push.Service, logger *logging.Logger) *PushHandler {
	return &PushHandler{store: st, service: service, tests: security.NewRateLimiter(pushTestsPerUser, pushTestWindow, rateLimiterMaxKeys), logger: logger}
}

type pushSubscriptionJSON struct {
	ID            string     `json:"id"`
	Label         string     `json:"label"`
	Service       string     `json:"service"`
	Alerts        bool       `json:"alerts"`
	Orders        bool       `json:"orders"`
	CreatedAt     time.Time  `json:"createdAt"`
	LastSuccessAt *time.Time `json:"lastSuccessAt"`
}

type pushKeysBody struct {
	P256DH string `json:"p256dh"`
	Auth   string `json:"auth"`
}

// pushSubscribeBody matches PushSubscription.toJSON() of the browser plus a device label.
type pushSubscribeBody struct {
	Endpoint       string       `json:"endpoint"`
	ExpirationTime *float64     `json:"expirationTime"`
	Keys           pushKeysBody `json:"keys"`
	Label          string       `json:"label"`
}

type pushChangeBody struct {
	Label  *string `json:"label"`
	Alerts *bool   `json:"alerts"`
	Orders *bool   `json:"orders"`
}

type pushTestBody struct {
	SubscriptionID string `json:"subscriptionId"`
}

func toPushSubscriptionJSON(row store.PushSubscriptionRow) pushSubscriptionJSON {
	return pushSubscriptionJSON{ID: row.ID, Label: row.Label, Service: pushServiceName(row.Endpoint), Alerts: row.Alerts, Orders: row.Orders,
		CreatedAt: row.CreatedAt, LastSuccessAt: row.LastSuccessAt}
}

// pushServiceName tells the user which push service a device uses, without the secret endpoint.
func pushServiceName(endpoint string) string {
	parsed, err := url.Parse(endpoint)
	if err != nil {
		return "other"
	}
	host := parsed.Hostname()
	switch {
	case host == "fcm.googleapis.com":
		return "google"
	case host == "web.push.apple.com" || strings.HasSuffix(host, ".push.apple.com"):
		return "apple"
	case host == "updates.push.services.mozilla.com":
		return "mozilla"
	case strings.HasSuffix(host, ".notify.windows.com"):
		return "microsoft"
	default:
		return "other"
	}
}

// Get returns whether push is available, the key browsers subscribe with, and the user's devices.
func (h *PushHandler) Get(w http.ResponseWriter, r *http.Request) {
	principal, ok := principalOrReject(w, r)
	if !ok {
		return
	}
	rows, err := h.store.Queries().ListPushSubscriptions(r.Context(), principal.UserID)
	if err != nil {
		h.internalError(w, r, "list push subscriptions", err)
		return
	}
	items := make([]pushSubscriptionJSON, 0, len(rows))
	for _, row := range rows {
		items = append(items, toPushSubscriptionJSON(row))
	}
	response := map[string]any{"enabled": h.service != nil, "subscriptions": items}
	if h.service != nil {
		response["publicKey"] = h.service.PublicKey()
	}
	writeJSON(w, r, h.logger, http.StatusOK, response)
}

// Subscribe registers this browser (201) or refreshes its keys (200).
func (h *PushHandler) Subscribe(w http.ResponseWriter, r *http.Request) {
	principal, ok := principalOrReject(w, r)
	if !ok {
		return
	}
	if !h.enabled(w, r) {
		return
	}
	var body pushSubscribeBody
	if !decodeJSON(w, r, h.logger, &body) {
		return
	}
	sub, issues := checkSubscription(body)
	if len(issues) > 0 {
		rejectFields(w, r, h.logger, issues)
		return
	}
	var row store.PushSubscriptionRow
	var created bool
	err := h.store.InTx(r.Context(), func(q *store.Queries) error {
		var err error
		row, created, err = q.SavePushSubscription(r.Context(), principal.UserID, sub, MaxPushSubscriptionsPerUser)
		return err
	})
	if errors.Is(err, store.ErrLimitReached) {
		reject(w, r, h.logger, http.StatusConflict, apierror.CodePushLimit, "The maximum number of devices is reached.")
		return
	}
	if err != nil {
		h.internalError(w, r, "save push subscription", err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeJSON(w, r, h.logger, status, toPushSubscriptionJSON(row))
}

// Update changes label and choices of a device.
func (h *PushHandler) Update(w http.ResponseWriter, r *http.Request) {
	principal, ok := principalOrReject(w, r)
	if !ok {
		return
	}
	id, ok := h.subscriptionID(w, r)
	if !ok {
		return
	}
	var body pushChangeBody
	if !decodeJSON(w, r, h.logger, &body) {
		return
	}
	var issues []apierror.FieldIssue
	if body.Label != nil {
		label, issue := checkPushLabel(*body.Label)
		if issue != nil {
			issues = append(issues, *issue)
		}
		body.Label = &label
	}
	if body.Label == nil && body.Alerts == nil && body.Orders == nil {
		issues = append(issues, apierror.FieldIssue{Field: "label", Code: security.IssueRequired})
	}
	if len(issues) > 0 {
		rejectFields(w, r, h.logger, issues)
		return
	}
	row, err := h.store.Queries().UpdatePushSubscription(r.Context(), principal.UserID, id,
		store.PushSubscriptionChange{Label: body.Label, Alerts: body.Alerts, Orders: body.Orders})
	if errors.Is(err, store.ErrNotFound) {
		h.notFound(w, r)
		return
	}
	if err != nil {
		h.internalError(w, r, "update push subscription", err)
		return
	}
	writeJSON(w, r, h.logger, http.StatusOK, toPushSubscriptionJSON(row))
}

// Delete removes a device; the browser also unsubscribes itself.
func (h *PushHandler) Delete(w http.ResponseWriter, r *http.Request) {
	principal, ok := principalOrReject(w, r)
	if !ok {
		return
	}
	id, ok := h.subscriptionID(w, r)
	if !ok {
		return
	}
	err := h.store.Queries().DeletePushSubscription(r.Context(), principal.UserID, id)
	if errors.Is(err, store.ErrNotFound) {
		h.notFound(w, r)
		return
	}
	if err != nil {
		h.internalError(w, r, "delete push subscription", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Test sends a test message to one device (subscriptionId) or to all of the user's devices and
// reports what happened.
func (h *PushHandler) Test(w http.ResponseWriter, r *http.Request) {
	principal, ok := principalOrReject(w, r)
	if !ok {
		return
	}
	if !h.enabled(w, r) {
		return
	}
	var body pushTestBody
	if !decodeJSON(w, r, h.logger, &body) {
		return
	}
	id := strings.ToLower(body.SubscriptionID)
	if id != "" && !uuidPattern.MatchString(id) {
		h.notFound(w, r)
		return
	}
	if allowed, retryAfter := h.tests.Allow(principal.UserID); !allowed {
		h.logger.Warn(r.Context(), eventPushTestLimited, "push test messages limited")
		w.Header().Set(headerRetryAfter, strconv.Itoa(int(math.Ceil(retryAfter.Seconds()))))
		apierror.Write(w, r, http.StatusTooManyRequests, apierror.CodeRateLimited, "Too many test messages. Try again later.")
		return
	}
	summary, err := h.service.SendTest(r.Context(), principal.UserID, id)
	if errors.Is(err, push.ErrUnknownSubscription) {
		h.notFound(w, r)
		return
	}
	if err != nil {
		h.internalError(w, r, "send push test", err)
		return
	}
	writeJSON(w, r, h.logger, http.StatusOK, summary)
}

// checkSubscription validates what the browser sent: an endpoint of a known push service (SSRF:
// the backend later posts to it), a valid P-256 public key and a 16-byte auth secret.
func checkSubscription(body pushSubscribeBody) (store.NewPushSubscription, []apierror.FieldIssue) {
	var issues []apierror.FieldIssue
	endpoint := strings.TrimSpace(body.Endpoint)
	switch {
	case endpoint == "":
		issues = append(issues, apierror.FieldIssue{Field: "endpoint", Code: security.IssueRequired})
	case push.CheckEndpoint(endpoint) != nil:
		issues = append(issues, apierror.FieldIssue{Field: "endpoint", Code: security.IssueInvalidValue})
	}
	p256dh, err := decodeKey(body.Keys.P256DH)
	if err == nil {
		_, err = ecdh.P256().NewPublicKey(p256dh)
	}
	if err != nil {
		issues = append(issues, apierror.FieldIssue{Field: "keys.p256dh", Code: security.IssueInvalidValue})
	}
	auth, err := decodeKey(body.Keys.Auth)
	if err != nil || len(auth) != 16 {
		issues = append(issues, apierror.FieldIssue{Field: "keys.auth", Code: security.IssueInvalidValue})
	}
	label, issue := checkPushLabel(body.Label)
	if issue != nil {
		issues = append(issues, *issue)
	}
	return store.NewPushSubscription{Endpoint: endpoint, P256DH: p256dh, Auth: auth, Label: label}, issues
}

// decodeKey reads base64url as browsers produce it (padding tolerated).
func decodeKey(value string) ([]byte, error) {
	if len(value) > 128 {
		return nil, errors.New("key too long")
	}
	return base64.RawURLEncoding.DecodeString(strings.TrimRight(value, "="))
}

func checkPushLabel(value string) (string, *apierror.FieldIssue) {
	label := strings.TrimSpace(value)
	switch {
	case label == "":
		return "", &apierror.FieldIssue{Field: "label", Code: security.IssueRequired}
	case !utf8.ValidString(label) || strings.ContainsFunc(label, unicode.IsControl):
		return "", &apierror.FieldIssue{Field: "label", Code: security.IssueInvalidValue}
	case utf8.RuneCountInString(label) > maxPushLabelLength:
		return "", &apierror.FieldIssue{Field: "label", Code: security.IssueTooLong}
	}
	return label, nil
}

func (h *PushHandler) enabled(w http.ResponseWriter, r *http.Request) bool {
	if h.service == nil {
		reject(w, r, h.logger, http.StatusServiceUnavailable, apierror.CodePushDisabled, "Push notifications are not configured on this server.")
		return false
	}
	return true
}

func (h *PushHandler) subscriptionID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := strings.ToLower(chi.URLParam(r, URLParamPushSubscriptionID))
	if !uuidPattern.MatchString(id) {
		h.notFound(w, r)
		return "", false
	}
	return id, true
}

func (h *PushHandler) notFound(w http.ResponseWriter, r *http.Request) {
	reject(w, r, h.logger, http.StatusNotFound, apierror.CodePushNotFound, "The device does not exist.")
}

func (h *PushHandler) internalError(w http.ResponseWriter, r *http.Request, operation string, err error) {
	logInternalError(h.logger, r, operation, err)
	apierror.Internal(w, r)
}

// principalOrReject returns the session's user or answers 401.
func principalOrReject(w http.ResponseWriter, r *http.Request) (security.Principal, bool) {
	principal, ok := security.PrincipalFromContext(r.Context())
	if !ok {
		apierror.Write(w, r, http.StatusUnauthorized, apierror.CodeUnauthenticated, "Sign-in is required.")
	}
	return principal, ok
}
