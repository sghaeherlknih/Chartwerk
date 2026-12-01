package security

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
)

const (
	sessionTokenBytes = 32

	// Domain-separation prefixes: the stored session hash and the CSRF token are both derived
	// from the session token, but must never be equal to each other.
	sessionHashDomain = "session-v1:"
	csrfTokenDomain   = "csrf-v1:"
)

// NewSessionToken returns a new random session token (256 bits, base64url without padding).
func NewSessionToken() string {
	raw := make([]byte, sessionTokenBytes)
	_, _ = rand.Read(raw) // crypto/rand.Read never returns an error since Go 1.24
	return base64.RawURLEncoding.EncodeToString(raw)
}

// HashSessionToken returns the value stored in the database for a session token. Only the hash
// is stored, so a database leak does not reveal usable tokens.
func HashSessionToken(token string) []byte {
	sum := sha256.Sum256([]byte(sessionHashDomain + token))
	return sum[:]
}

// CSRFTokenFor derives the CSRF token that belongs to a session token.
//
// The session token lives in an HttpOnly cookie that scripts cannot read, so only the app's own
// pages - which receive this value from the session endpoint - can send it back in the
// X-CSRF-Token header. A cross-site form or fetch carries the cookie but cannot know the token.
func CSRFTokenFor(sessionToken string) string {
	sum := sha256.Sum256([]byte(csrfTokenDomain + sessionToken))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// ConstantTimeEqual compares two secrets without leaking their common prefix through timing.
func ConstantTimeEqual(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}
