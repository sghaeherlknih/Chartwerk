package push

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
)

// Message encryption for Web Push (RFC 8291) with the aes128gcm content coding (RFC 8188). Only
// the browser that created the subscription can read the message; the push service (Google,
// Apple, Mozilla, Microsoft) relays ciphertext.
const (
	recordSize    = 4096
	saltSize      = 16
	authSecretLen = 16
	publicKeyLen  = 65 // uncompressed P-256 point
	// MaxPayload keeps the plaintext plus padding delimiter and tag inside one record. Push
	// services accept at least 4096 bytes of body; the header takes 86 of them.
	MaxPayload = recordSize - 86 - 16 - 1
)

var errPayloadTooLarge = errors.New("push payload too large")

// encrypt seals payload for the subscription keys with a fresh server key pair and salt.
func encrypt(payload, uaPublic, authSecret []byte) ([]byte, error) {
	serverKey, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("generate key: %w", err)
	}
	salt := make([]byte, saltSize)
	if _, err := rand.Read(salt); err != nil {
		return nil, fmt.Errorf("generate salt: %w", err)
	}
	return encryptWith(payload, uaPublic, authSecret, serverKey, salt)
}

// encryptWith is encrypt with a given server key and salt (deterministic, for tests).
func encryptWith(payload, uaPublic, authSecret []byte, serverKey *ecdh.PrivateKey, salt []byte) ([]byte, error) {
	if len(payload) > MaxPayload {
		return nil, errPayloadTooLarge
	}
	if len(authSecret) != authSecretLen || len(salt) != saltSize {
		return nil, errors.New("invalid auth secret or salt")
	}
	uaKey, err := ecdh.P256().NewPublicKey(uaPublic)
	if err != nil {
		return nil, fmt.Errorf("subscription key: %w", err)
	}
	sharedSecret, err := serverKey.ECDH(uaKey)
	if err != nil {
		return nil, fmt.Errorf("key agreement: %w", err)
	}
	serverPublic := serverKey.PublicKey().Bytes()

	// IKM = HKDF(auth secret, ECDH secret, "WebPush: info" || 0x00 || ua_public || as_public)
	keyInfo := append(append([]byte("WebPush: info\x00"), uaPublic...), serverPublic...)
	ikm, err := hkdf.Key(sha256.New, sharedSecret, authSecret, string(keyInfo), 32)
	if err != nil {
		return nil, err
	}
	prk, err := hkdf.Extract(sha256.New, ikm, salt)
	if err != nil {
		return nil, err
	}
	contentKey, err := hkdf.Expand(sha256.New, prk, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, err
	}
	nonce, err := hkdf.Expand(sha256.New, prk, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(contentKey)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	// One record: the plaintext followed by the delimiter 0x02 that marks the last record.
	plaintext := append(append(make([]byte, 0, len(payload)+1), payload...), 0x02)

	header := make([]byte, 0, saltSize+4+1+publicKeyLen)
	header = append(header, salt...)
	header = binary.BigEndian.AppendUint32(header, recordSize)
	header = append(header, publicKeyLen)
	header = append(header, serverPublic...)
	return gcm.Seal(header, nonce, plaintext, nil), nil
}
