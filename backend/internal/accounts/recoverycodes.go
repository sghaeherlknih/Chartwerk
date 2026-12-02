package accounts

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/hex"
	"strings"
)

// Recovery codes, taken over from the BTCTracker. Ten codes of 80 random bits each: a code is not
// a password someone chose but a random token, so guessing it is hopeless and a plain SHA-256 is
// enough to store it (security.md: hashing SHA-256+).
const (
	recoveryCodeCount = 10
	recoveryCodeBytes = 10
	// 10 bytes are 16 base32 characters, shown as four groups of four.
	recoveryCodeLength    = 16
	recoveryCodeGroupSize = 4
	// recoveryCodeMaxInput caps what is even looked at, before normalisation.
	recoveryCodeMaxInput = 64
)

// Letters A-Z and digits 2-7: no 0, 1, 8 or 9, which are easy to misread.
var recoveryCodeEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)

// newRecoveryCodes returns fresh codes in the form shown to the user (XXXX-XXXX-XXXX-XXXX) and, in
// the same order, the hashes to store.
// Data classification: the codes are secrets; they are returned to the user once and never logged.
func newRecoveryCodes() (codes []string, hashes []string) {
	for range recoveryCodeCount {
		random := make([]byte, recoveryCodeBytes)
		// crypto/rand.Read never returns an error on supported platforms.
		_, _ = rand.Read(random)
		plain := recoveryCodeEncoding.EncodeToString(random)
		codes = append(codes, groupRecoveryCode(plain))
		hashes = append(hashes, hashRecoveryCode(plain))
	}
	return codes, hashes
}

// typedCodeCleanup removes the separators and spaces people add or keep, and reads the two digits
// a code never contains as the letters they are mistaken for: in many fonts O looks like 0 and I
// like 1.
var typedCodeCleanup = strings.NewReplacer("-", "", " ", "", "\t", "", "0", "O", "1", "I")

// normalizeRecoveryCode turns what a user typed into the stored form. ok is false when the result
// cannot be a code at all.
func normalizeRecoveryCode(typed string) (normalized string, ok bool) {
	if len(typed) > recoveryCodeMaxInput {
		return "", false
	}
	cleaned := typedCodeCleanup.Replace(strings.ToUpper(strings.TrimSpace(typed)))
	if len(cleaned) != recoveryCodeLength {
		return "", false
	}
	for _, character := range cleaned {
		isLetter := character >= 'A' && character <= 'Z'
		isAllowedDigit := character >= '2' && character <= '7'
		if !isLetter && !isAllowedDigit {
			return "", false
		}
	}
	return cleaned, true
}

func hashRecoveryCode(normalized string) string {
	sum := sha256.Sum256([]byte(normalized))
	return hex.EncodeToString(sum[:])
}

func groupRecoveryCode(plain string) string {
	groups := make([]string, 0, len(plain)/recoveryCodeGroupSize)
	for start := 0; start < len(plain); start += recoveryCodeGroupSize {
		groups = append(groups, plain[start:start+recoveryCodeGroupSize])
	}
	return strings.Join(groups, "-")
}
