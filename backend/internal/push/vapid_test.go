package push

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGeneratedKeysParseAndExposeTheirPublicKey(t *testing.T) {
	encoded, err := GenerateKey()
	require.NoError(t, err)

	keys, err := ParseKeys(encoded)
	require.NoError(t, err)
	public, err := base64.RawURLEncoding.DecodeString(keys.PublicKey)
	require.NoError(t, err)
	assert.Len(t, public, 65)
	assert.Equal(t, byte(4), public[0], "uncompressed point, as applicationServerKey expects")

	padded, err := ParseKeys(encoded + "=")
	require.NoError(t, err)
	assert.Equal(t, keys.PublicKey, padded.PublicKey, "padding is tolerated")
}

func TestBadKeysAreRefusedWithoutEchoingThem(t *testing.T) {
	for _, value := range []string{"", "not base64!", base64.RawURLEncoding.EncodeToString(make([]byte, 31)), base64.RawURLEncoding.EncodeToString(make([]byte, 32))} {
		_, err := ParseKeys(value)
		require.Error(t, err, value)
		if value != "" {
			assert.NotContains(t, err.Error(), value)
		}
	}
}

func TestAuthorizationIsAVerifiableES256Token(t *testing.T) {
	encoded, err := GenerateKey()
	require.NoError(t, err)
	keys, err := ParseKeys(encoded)
	require.NoError(t, err)
	now := time.Unix(1_800_000_000, 0)

	header, err := keys.authorization("https://fcm.googleapis.com", "mailto:ops@example.org", now)
	require.NoError(t, err)

	require.True(t, strings.HasPrefix(header, "vapid t="))
	token, publicKey, found := strings.Cut(strings.TrimPrefix(header, "vapid t="), ", k=")
	require.True(t, found)
	assert.Equal(t, keys.PublicKey, publicKey)
	parts := strings.Split(token, ".")
	require.Len(t, parts, 3)

	var claims struct {
		Aud string `json:"aud"`
		Exp int64  `json:"exp"`
		Sub string `json:"sub"`
	}
	rawClaims, err := base64.RawURLEncoding.DecodeString(parts[1])
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(rawClaims, &claims))
	assert.Equal(t, "https://fcm.googleapis.com", claims.Aud)
	assert.Equal(t, "mailto:ops@example.org", claims.Sub)
	assert.Equal(t, now.Add(12*time.Hour).Unix(), claims.Exp, "push services accept at most 24 hours")

	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	require.NoError(t, err)
	require.Len(t, signature, 64)
	public, _ := base64.RawURLEncoding.DecodeString(publicKey)
	x, y := elliptic.Unmarshal(elliptic.P256(), public) //nolint:staticcheck // test-only point decoding
	require.NotNil(t, x)
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	verified := ecdsa.Verify(&ecdsa.PublicKey{Curve: elliptic.P256(), X: x, Y: y}, digest[:],
		new(big.Int).SetBytes(signature[:32]), new(big.Int).SetBytes(signature[32:]))
	assert.True(t, verified, "the push service can verify the token with the public key")
}

func TestSubjectsMustBeAContact(t *testing.T) {
	for subject, valid := range map[string]bool{
		"mailto:ops@example.org":    true,
		"https://chart.example.org": true,
		"":                          false,
		"ops@example.org":           false,
		"mailto:":                   false,
		"http://chart.example.org":  false,
	} {
		assert.Equal(t, valid, ValidSubject(subject), subject)
	}
}
