// Package passkeytest plays the part of a passkey device in tests, taken over from the BTCTracker.
// It holds a real P-256 key and produces the same registration and sign-in answers a browser
// would send, so the backend verifies them with the real WebAuthn library and the tests exercise
// the true cryptographic path without mocks. It is imported by tests only.
package passkeytest

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
)

// Authenticator data flags (WebAuthn section 6.1).
const (
	flagUserPresent    = 0x01
	flagUserVerified   = 0x04
	flagAttestedData   = 0x40
	credentialIDLength = 16
)

var b64 = base64.RawURLEncoding

// Authenticator is one virtual passkey device holding one key.
type Authenticator struct {
	key          *ecdsa.PrivateKey
	credentialID []byte
	relyingParty string
	origin       string
	userHandle   []byte
	signCount    uint32
	// FreezeCounter keeps the signature counter from rising, as a cloned key would.
	FreezeCounter bool
}

// New returns a device for the given relying party ID ("localhost") and browser origin
// ("http://localhost:3000").
func New(relyingParty, origin string) (*Authenticator, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("generate key: %w", err)
	}
	credentialID := make([]byte, credentialIDLength)
	_, _ = rand.Read(credentialID)
	return &Authenticator{key: key, credentialID: credentialID, relyingParty: relyingParty, origin: origin}, nil
}

// WithOrigin returns a copy of the device that answers as if the page ran on another origin, for
// testing that the backend refuses answers from foreign sites.
func (a *Authenticator) WithOrigin(origin string) *Authenticator {
	copied := *a
	copied.origin = origin
	return &copied
}

type creationOptions struct {
	PublicKey struct {
		Challenge string `json:"challenge"`
		User      struct {
			ID string `json:"id"`
		} `json:"user"`
	} `json:"publicKey"`
}

type requestOptions struct {
	PublicKey struct {
		Challenge string `json:"challenge"`
	} `json:"publicKey"`
}

// Register answers the options of a registration ceremony (the JSON the backend returned) and
// returns the JSON body the browser would post back.
func (a *Authenticator) Register(optionsJSON []byte) ([]byte, error) {
	var options creationOptions
	if err := json.Unmarshal(optionsJSON, &options); err != nil {
		return nil, fmt.Errorf("read creation options: %w", err)
	}
	if options.PublicKey.Challenge == "" {
		return nil, errors.New("creation options carry no challenge")
	}
	if userHandle, err := b64.DecodeString(options.PublicKey.User.ID); err == nil {
		a.userHandle = userHandle
	}
	clientData, err := a.clientData("webauthn.create", options.PublicKey.Challenge)
	if err != nil {
		return nil, err
	}

	// Attested credential data: AAGUID (zero), credential ID with length, public key.
	attested := make([]byte, 16)
	attested = binary.BigEndian.AppendUint16(attested, uint16(len(a.credentialID)))
	attested = append(attested, a.credentialID...)
	attested = append(attested, a.coseKey()...)
	authenticatorData := a.authenticatorData(flagUserPresent|flagUserVerified|flagAttestedData, attested)

	// attestationObject = {"fmt": "none", "attStmt": {}, "authData": bytes}
	attestationObject := []byte{0xa3}
	attestationObject = append(attestationObject, cborText("fmt")...)
	attestationObject = append(attestationObject, cborText("none")...)
	attestationObject = append(attestationObject, cborText("attStmt")...)
	attestationObject = append(attestationObject, 0xa0)
	attestationObject = append(attestationObject, cborText("authData")...)
	attestationObject = append(attestationObject, cborBytes(authenticatorData)...)

	return json.Marshal(map[string]any{
		"id":    b64.EncodeToString(a.credentialID),
		"rawId": b64.EncodeToString(a.credentialID),
		"type":  "public-key",
		"response": map[string]any{
			"clientDataJSON":    b64.EncodeToString(clientData),
			"attestationObject": b64.EncodeToString(attestationObject),
			"transports":        []string{"internal"},
		},
		"clientExtensionResults":  map[string]any{},
		"authenticatorAttachment": "platform",
	})
}

// Assert answers the options of a sign-in ceremony and returns the JSON body the browser would
// post back. The signature counter rises with every signature, as on a real device.
func (a *Authenticator) Assert(optionsJSON []byte) ([]byte, error) {
	var options requestOptions
	if err := json.Unmarshal(optionsJSON, &options); err != nil {
		return nil, fmt.Errorf("read request options: %w", err)
	}
	if options.PublicKey.Challenge == "" {
		return nil, errors.New("request options carry no challenge")
	}
	if !a.FreezeCounter {
		a.signCount++
	}
	clientData, err := a.clientData("webauthn.get", options.PublicKey.Challenge)
	if err != nil {
		return nil, err
	}
	authenticatorData := a.authenticatorData(flagUserPresent|flagUserVerified, nil)

	clientDataHash := sha256.Sum256(clientData)
	signed := sha256.Sum256(append(append([]byte{}, authenticatorData...), clientDataHash[:]...))
	signature, err := ecdsa.SignASN1(rand.Reader, a.key, signed[:])
	if err != nil {
		return nil, fmt.Errorf("sign: %w", err)
	}

	response := map[string]any{
		"clientDataJSON":    b64.EncodeToString(clientData),
		"authenticatorData": b64.EncodeToString(authenticatorData),
		"signature":         b64.EncodeToString(signature),
	}
	if len(a.userHandle) > 0 {
		response["userHandle"] = b64.EncodeToString(a.userHandle)
	}
	return json.Marshal(map[string]any{
		"id":                     b64.EncodeToString(a.credentialID),
		"rawId":                  b64.EncodeToString(a.credentialID),
		"type":                   "public-key",
		"response":               response,
		"clientExtensionResults": map[string]any{},
	})
}

func (a *Authenticator) clientData(ceremonyType, challenge string) ([]byte, error) {
	encoded, err := json.Marshal(map[string]any{
		"type":        ceremonyType,
		"challenge":   challenge,
		"origin":      a.origin,
		"crossOrigin": false,
	})
	if err != nil {
		return nil, fmt.Errorf("encode client data: %w", err)
	}
	return encoded, nil
}

func (a *Authenticator) authenticatorData(flags byte, attested []byte) []byte {
	relyingPartyHash := sha256.Sum256([]byte(a.relyingParty))
	data := append([]byte{}, relyingPartyHash[:]...)
	data = append(data, flags)
	data = binary.BigEndian.AppendUint32(data, a.signCount)
	return append(data, attested...)
}

// coseKey encodes the public key as a COSE_Key map (RFC 9052):
// {1: 2 (EC2), 3: -7 (ES256), -1: 1 (P-256), -2: x, -3: y}.
func (a *Authenticator) coseKey() []byte {
	x := a.key.PublicKey.X.FillBytes(make([]byte, 32))
	y := a.key.PublicKey.Y.FillBytes(make([]byte, 32))
	key := []byte{0xa5, 0x01, 0x02, 0x03, 0x26, 0x20, 0x01, 0x21}
	key = append(key, cborBytes(x)...)
	key = append(key, 0x22)
	return append(key, cborBytes(y)...)
}

// cborText and cborBytes encode the two CBOR types needed here (RFC 8949), for lengths below 65536.
func cborText(text string) []byte {
	return append(cborHeader(0x60, len(text)), text...)
}

func cborBytes(data []byte) []byte {
	return append(cborHeader(0x40, len(data)), data...)
}

func cborHeader(majorType byte, length int) []byte {
	switch {
	case length < 24:
		return []byte{majorType | byte(length)}
	case length < 256:
		return []byte{majorType | 24, byte(length)}
	default:
		return []byte{majorType | 25, byte(length >> 8), byte(length)}
	}
}
