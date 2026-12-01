package security

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"backend/internal/apierror"
)

// Field names and issue codes for account input. The frontend maps the codes to texts.
const (
	FieldUsername        = "username"
	FieldPassword        = "password"
	FieldNewPassword     = "newPassword"
	FieldCurrentPassword = "currentPassword"
	FieldRole            = "role"
	FieldSetupCode       = "code"

	IssueRequired      = "required"
	IssueTooShort      = "too_short"
	IssueTooLong       = "too_long"
	IssueInvalidFormat = "invalid_format"
	IssueInvalidValue  = "invalid_value"
)

// Account input limits. The password maximum bounds the work argon2id does per request.
const (
	UsernameMinLength = 3
	UsernameMaxLength = 32
	PasswordMinLength = 12
	PasswordMaxLength = 128
	// maxPasswordBytes caps compared-only passwords; at most 4 bytes per character keeps
	// every valid new password (<= 128 characters) below it as well.
	maxPasswordBytes  = 512
	SetupCodeMaxBytes = 256
)

// usernamePattern allows lowercase letters, digits, underscore and hyphen. It matches the
// database constraint users_username_format.
var usernamePattern = regexp.MustCompile(`^[a-z0-9_-]+$`)

// NormalizeUsername trims surrounding spaces and lowercases the name, so "Alice " and "alice"
// address the same account.
func NormalizeUsername(raw string) string {
	return strings.ToLower(strings.TrimSpace(raw))
}

// ValidateUsername checks an already normalised username and returns its problems.
func ValidateUsername(username string) []apierror.FieldIssue {
	switch {
	case username == "":
		return issue(FieldUsername, IssueRequired)
	case len(username) < UsernameMinLength:
		return issue(FieldUsername, IssueTooShort)
	case len(username) > UsernameMaxLength:
		return issue(FieldUsername, IssueTooLong)
	case !usernamePattern.MatchString(username):
		return issue(FieldUsername, IssueInvalidFormat)
	}
	return nil
}

// ValidateNewPassword checks a password that is about to be set and returns its problems.
// field names the input, because the same rules apply to "password" and "newPassword".
func ValidateNewPassword(field, password string) []apierror.FieldIssue {
	length := utf8.RuneCountInString(password)
	switch {
	case password == "":
		return issue(field, IssueRequired)
	case !utf8.ValidString(password):
		return issue(field, IssueInvalidFormat)
	case length < PasswordMinLength:
		return issue(field, IssueTooShort)
	case length > PasswordMaxLength:
		return issue(field, IssueTooLong)
	}
	return nil
}

// ValidatePasswordInput checks a password that is only compared, never stored (login, current
// password). It enforces presence and the size cap but not the minimum length, so accounts never
// fail to log in because of a later policy change.
func ValidatePasswordInput(field, password string) []apierror.FieldIssue {
	switch {
	case password == "":
		return issue(field, IssueRequired)
	case len(password) > maxPasswordBytes:
		return issue(field, IssueTooLong)
	}
	return nil
}

func issue(field, code string) []apierror.FieldIssue {
	return []apierror.FieldIssue{{Field: field, Code: code}}
}
