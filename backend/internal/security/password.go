// Package security holds the backend's central security controls: password hashing, session
// tokens and cookies, CSRF protection, rate limiting, client-IP resolution, input validation and
// the authentication middleware. Keeping them in one package makes them auditable in one place.
package security

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"
)

// argon2id parameters (OWASP Password Storage Cheat Sheet minimum: 19 MiB, 2 iterations, 1 lane).
// The memory cost is per hash, so concurrent hashing is capped below to bound total memory.
const (
	argonMemoryKiB   = 19 * 1024
	argonIterations  = 2
	argonParallelism = 1
	argonSaltBytes   = 16
	argonKeyBytes    = 32

	// maxConcurrentHashes caps memory use at about 4 x 19 MiB, protecting the container from
	// exhaustion when many logins arrive at once.
	maxConcurrentHashes = 4

	// Upper bounds accepted when parsing a stored hash, so a corrupted row cannot make the
	// server allocate unbounded memory or CPU.
	maxStoredMemoryKiB  = 256 * 1024
	maxStoredIterations = 10
	maxStoredLanes      = 8
	maxStoredSaltBytes  = 64
	maxStoredKeyBytes   = 64

	phcPrefix = "$argon2id$"
)

// ErrMalformedHash is returned when a stored password hash cannot be parsed.
var ErrMalformedHash = errors.New("malformed password hash")

// PasswordHasher hashes and verifies passwords with argon2id.
// Create it with NewPasswordHasher; it is safe for concurrent use.
type PasswordHasher struct {
	slots chan struct{}
	// dummyHash is verified when a login names an unknown user, so the response time does not
	// reveal whether the account exists.
	dummyHash string
}

// argonParams are the cost parameters encoded in every hash.
type argonParams struct {
	memoryKiB   uint32
	iterations  uint32
	parallelism uint8
}

// NewPasswordHasher returns a hasher that runs at most maxConcurrentHashes hashes at a time.
func NewPasswordHasher() *PasswordHasher {
	hasher := &PasswordHasher{slots: make(chan struct{}, maxConcurrentHashes)}
	salt := make([]byte, argonSaltBytes)
	_, _ = rand.Read(salt) // crypto/rand.Read never returns an error since Go 1.24
	hasher.dummyHash = encodeHash(defaultParams(), salt, deriveKey("dummy-password-for-timing", salt, defaultParams()))
	return hasher
}

func defaultParams() argonParams {
	return argonParams{memoryKiB: argonMemoryKiB, iterations: argonIterations, parallelism: argonParallelism}
}

// Hash returns the PHC-formatted argon2id hash of password with a fresh random salt.
// It waits for a free hashing slot and fails if ctx ends first.
func (h *PasswordHasher) Hash(ctx context.Context, password string) (string, error) {
	if err := h.acquire(ctx); err != nil {
		return "", err
	}
	defer h.release()

	salt := make([]byte, argonSaltBytes)
	_, _ = rand.Read(salt)
	params := defaultParams()
	return encodeHash(params, salt, deriveKey(password, salt, params)), nil
}

// Verify reports whether password matches the stored hash. The comparison runs in constant time.
func (h *PasswordHasher) Verify(ctx context.Context, password, encoded string) (bool, error) {
	params, salt, expected, err := decodeHash(encoded)
	if err != nil {
		return false, err
	}
	if err := h.acquire(ctx); err != nil {
		return false, err
	}
	defer h.release()

	actual := argon2.IDKey([]byte(password), salt, params.iterations, params.memoryKiB, params.parallelism, uint32(len(expected)))
	return subtle.ConstantTimeCompare(actual, expected) == 1, nil
}

// VerifyAgainstDummy spends the same time as a real verification and always reports false.
// Call it when the account does not exist, so timing cannot be used to enumerate usernames.
func (h *PasswordHasher) VerifyAgainstDummy(ctx context.Context, password string) error {
	_, err := h.Verify(ctx, password, h.dummyHash)
	return err
}

func (h *PasswordHasher) acquire(ctx context.Context) error {
	select {
	case h.slots <- struct{}{}:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("wait for password hashing slot: %w", ctx.Err())
	}
}

func (h *PasswordHasher) release() {
	<-h.slots
}

func deriveKey(password string, salt []byte, params argonParams) []byte {
	return argon2.IDKey([]byte(password), salt, params.iterations, params.memoryKiB, params.parallelism, argonKeyBytes)
}

// encodeHash writes the PHC string format: $argon2id$v=19$m=...,t=...,p=...$salt$key.
func encodeHash(params argonParams, salt, key []byte) string {
	return fmt.Sprintf("%sv=%d$m=%d,t=%d,p=%d$%s$%s", phcPrefix, argon2.Version,
		params.memoryKiB, params.iterations, params.parallelism,
		base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(key))
}

// decodeHash parses a PHC argon2id string and rejects anything outside the accepted bounds.
func decodeHash(encoded string) (argonParams, []byte, []byte, error) {
	if !strings.HasPrefix(encoded, phcPrefix) {
		return argonParams{}, nil, nil, ErrMalformedHash
	}
	parts := strings.Split(strings.TrimPrefix(encoded, phcPrefix), "$")
	if len(parts) != 4 {
		return argonParams{}, nil, nil, ErrMalformedHash
	}
	var version int
	if _, err := fmt.Sscanf(parts[0], "v=%d", &version); err != nil || version != argon2.Version {
		return argonParams{}, nil, nil, ErrMalformedHash
	}
	var params argonParams
	if _, err := fmt.Sscanf(parts[1], "m=%d,t=%d,p=%d", &params.memoryKiB, &params.iterations, &params.parallelism); err != nil {
		return argonParams{}, nil, nil, ErrMalformedHash
	}
	if !paramsWithinBounds(params) {
		return argonParams{}, nil, nil, ErrMalformedHash
	}
	salt, saltErr := base64.RawStdEncoding.DecodeString(parts[2])
	key, keyErr := base64.RawStdEncoding.DecodeString(parts[3])
	if saltErr != nil || keyErr != nil || len(salt) == 0 || len(salt) > maxStoredSaltBytes ||
		len(key) == 0 || len(key) > maxStoredKeyBytes {
		return argonParams{}, nil, nil, ErrMalformedHash
	}
	return params, salt, key, nil
}

func paramsWithinBounds(params argonParams) bool {
	return params.memoryKiB > 0 && params.memoryKiB <= maxStoredMemoryKiB &&
		params.iterations > 0 && params.iterations <= maxStoredIterations &&
		params.parallelism > 0 && params.parallelism <= maxStoredLanes
}
