package security

import (
	"encoding/base64"
	"net/http"
	"time"
)

// SessionCookieName uses the __Host- prefix: browsers accept it only with Secure, Path=/ and no
// Domain attribute, so a sibling subdomain can neither set nor overwrite it.
const SessionCookieName = "__Host-session"

// HeaderCSRFToken is the request header that must carry the session's CSRF token on every
// state-changing request.
const HeaderCSRFToken = "X-CSRF-Token"

// sessionTokenLength is the base64url length of a 32-byte token; anything else is rejected
// before it reaches the database.
var sessionTokenLength = base64.RawURLEncoding.EncodedLen(sessionTokenBytes)

// SetSessionCookie stores the session token in the browser.
//
// HttpOnly keeps it away from scripts (XSS cannot steal it), Secure limits it to HTTPS (the
// flag is always set and never derived from the request scheme, because TLS ends at the proxy),
// and SameSite=Lax stops it from riding along on cross-site POSTs.
func SetSessionCookie(w http.ResponseWriter, token string, expiresAt time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    token,
		Path:     "/",
		Expires:  expiresAt,
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
	})
}

// ClearSessionCookie tells the browser to delete the session cookie.
func ClearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
	})
}

// SessionTokenFromRequest returns the session token from the cookie if it is well-formed.
func SessionTokenFromRequest(r *http.Request) (string, bool) {
	cookie, err := r.Cookie(SessionCookieName)
	if err != nil || len(cookie.Value) != sessionTokenLength {
		return "", false
	}
	if _, err := base64.RawURLEncoding.DecodeString(cookie.Value); err != nil {
		return "", false
	}
	return cookie.Value, true
}
