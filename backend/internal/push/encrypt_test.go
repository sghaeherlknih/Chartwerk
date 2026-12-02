package push

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func decodeB64(t *testing.T, value string) []byte {
	t.Helper()
	data, err := base64.RawURLEncoding.DecodeString(value)
	require.NoError(t, err)
	return data
}

// decrypt is the browser's side of RFC 8291, written independently of encrypt for the tests.
func decrypt(body []byte, uaKey *ecdh.PrivateKey, authSecret []byte) ([]byte, error) {
	if len(body) < 21 {
		return nil, errors.New("short body")
	}
	salt, rs, idLen := body[:16], binary.BigEndian.Uint32(body[16:20]), int(body[20])
	if rs < 18 || len(body) < 21+idLen {
		return nil, errors.New("bad header")
	}
	serverPublic, ciphertext := body[21:21+idLen], body[21+idLen:]
	serverKey, err := ecdh.P256().NewPublicKey(serverPublic)
	if err != nil {
		return nil, err
	}
	shared, err := uaKey.ECDH(serverKey)
	if err != nil {
		return nil, err
	}
	info := append(append([]byte("WebPush: info\x00"), uaKey.PublicKey().Bytes()...), serverPublic...)
	prkKey, _ := hkdf.Extract(sha256.New, shared, authSecret)
	ikm, _ := hkdf.Expand(sha256.New, prkKey, string(info), 32)
	prk, _ := hkdf.Extract(sha256.New, ikm, salt)
	cek, _ := hkdf.Expand(sha256.New, prk, "Content-Encoding: aes128gcm\x00", 16)
	nonce, _ := hkdf.Expand(sha256.New, prk, "Content-Encoding: nonce\x00", 12)
	block, _ := aes.NewCipher(cek)
	gcm, _ := cipher.NewGCM(block)
	plain, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return nil, err
	}
	end := len(plain) - 1
	for end >= 0 && plain[end] == 0 {
		end--
	}
	if end < 0 || plain[end] != 0x02 {
		return nil, errors.New("missing last-record delimiter")
	}
	return plain[:end], nil
}

// TestEncryptionMatchesTheRFCExample uses the worked example of RFC 8291, appendix A.
func TestEncryptionMatchesTheRFCExample(t *testing.T) {
	serverKey, err := ecdh.P256().NewPrivateKey(decodeB64(t, "yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw"))
	require.NoError(t, err)
	uaKey, err := ecdh.P256().NewPrivateKey(decodeB64(t, "q1dXpw3UpT5VOmu_cf_v6ih07Aems3njxI-JWgLcM94"))
	require.NoError(t, err)
	assert.Equal(t, "BP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A8",
		base64.RawURLEncoding.EncodeToString(serverKey.PublicKey().Bytes()))
	assert.Equal(t, "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4",
		base64.RawURLEncoding.EncodeToString(uaKey.PublicKey().Bytes()))

	body, err := encryptWith([]byte("When I grow up, I want to be a watermelon"), uaKey.PublicKey().Bytes(),
		decodeB64(t, "BTBZMqHH6r4Tts7J_aSIgg"), serverKey, decodeB64(t, "DGv6ra1nlYgDCS1FRnbzlw"))

	require.NoError(t, err)
	assert.Equal(t, "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A_yl95bQpu6cVPTpK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN",
		base64.RawURLEncoding.EncodeToString(body))
}

func TestEncryptedMessagesOpenOnlyWithTheSubscriptionKey(t *testing.T) {
	uaKey, err := ecdh.P256().GenerateKey(rand.Reader)
	require.NoError(t, err)
	auth := []byte("0123456789abcdef")
	payload := []byte(`{"kind":"test"}`)

	first, err := encrypt(payload, uaKey.PublicKey().Bytes(), auth)
	require.NoError(t, err)
	second, err := encrypt(payload, uaKey.PublicKey().Bytes(), auth)
	require.NoError(t, err)

	assert.NotEqual(t, first, second, "fresh key and salt per message")
	opened, err := decrypt(first, uaKey, auth)
	require.NoError(t, err)
	assert.Equal(t, payload, opened)

	_, err = decrypt(first, uaKey, []byte("fedcba9876543210"))
	assert.Error(t, err, "a wrong auth secret cannot open it")
	other, _ := ecdh.P256().GenerateKey(rand.Reader)
	_, err = decrypt(first, other, auth)
	assert.Error(t, err, "another browser cannot open it")
}

func TestEncryptionRejectsBadInput(t *testing.T) {
	uaKey, _ := ecdh.P256().GenerateKey(rand.Reader)
	auth := make([]byte, authSecretLen)

	_, err := encrypt(make([]byte, MaxPayload+1), uaKey.PublicKey().Bytes(), auth)
	assert.ErrorIs(t, err, errPayloadTooLarge)
	_, err = encrypt([]byte("x"), []byte{4, 1, 2}, auth)
	assert.Error(t, err)
	_, err = encrypt([]byte("x"), uaKey.PublicKey().Bytes(), auth[:8])
	assert.Error(t, err)

	body, err := encrypt(make([]byte, MaxPayload), uaKey.PublicKey().Bytes(), auth)
	require.NoError(t, err)
	assert.LessOrEqual(t, len(body), recordSize, "the largest payload still fits one record")
}
