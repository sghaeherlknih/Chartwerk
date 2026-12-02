package push

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// VAPID (RFC 8292) identifies this server to the push services: every request carries a short
// JWT signed with the server's key, and browsers only accept messages signed with the key their
// subscription was created for. The private key comes from the environment
// (PUSH_VAPID_PRIVATE_KEY) and is never logged.
const tokenLifetime = 12 * time.Hour

var b64 = base64.RawURLEncoding

// Keys is the server's VAPID key pair.
type Keys struct {
	private *ecdsa.PrivateKey
	// PublicKey is the uncompressed public key, base64url without padding, as browsers expect it
	// for applicationServerKey.
	PublicKey string
}

// ParseKeys reads a private key encoded as 32 bytes, base64url (padding optional).
func ParseKeys(encoded string) (*Keys, error) {
	raw, err := b64.DecodeString(strings.TrimRight(strings.TrimSpace(encoded), "="))
	if err != nil {
		return nil, errors.New("push key is not base64url")
	}
	private, err := ecdsa.ParseRawPrivateKey(elliptic.P256(), raw)
	if err != nil {
		return nil, errors.New("push key is not a P-256 private key")
	}
	public, err := private.PublicKey.Bytes()
	if err != nil {
		return nil, fmt.Errorf("push public key: %w", err)
	}
	return &Keys{private: private, PublicKey: b64.EncodeToString(public)}, nil
}

// GenerateKey returns a new private key in the form ParseKeys reads.
func GenerateKey() (string, error) {
	private, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", err
	}
	raw, err := private.Bytes()
	if err != nil {
		return "", err
	}
	return b64.EncodeToString(raw), nil
}

// authorization returns the Authorization header value for a request to audience (the push
// service origin, e.g. "https://fcm.googleapis.com").
func (k *Keys) authorization(audience, subject string, now time.Time) (string, error) {
	header := b64.EncodeToString([]byte(`{"typ":"JWT","alg":"ES256"}`))
	claims, err := json.Marshal(map[string]any{"aud": audience, "exp": now.Add(tokenLifetime).Unix(), "sub": subject})
	if err != nil {
		return "", err
	}
	signingInput := header + "." + b64.EncodeToString(claims)
	digest := sha256.Sum256([]byte(signingInput))
	r, s, err := ecdsa.Sign(rand.Reader, k.private, digest[:])
	if err != nil {
		return "", fmt.Errorf("sign push token: %w", err)
	}
	// JWS wants the raw 32-byte r and s, not ASN.1.
	signature := make([]byte, 64)
	r.FillBytes(signature[:32])
	s.FillBytes(signature[32:])
	return "vapid t=" + signingInput + "." + b64.EncodeToString(signature) + ", k=" + k.PublicKey, nil
}

// ValidSubject reports whether subject is a contact the push services accept: a mailto: address
// or an https URL.
func ValidSubject(subject string) bool {
	return (strings.HasPrefix(subject, "mailto:") && strings.Contains(subject, "@") && len(subject) > len("mailto:a@b")) ||
		(strings.HasPrefix(subject, "https://") && len(subject) > len("https://a.b"))
}
