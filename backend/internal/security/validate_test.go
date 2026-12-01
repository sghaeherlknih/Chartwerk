package security_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"backend/internal/apierror"
	"backend/internal/security"
)

func TestNormalizeUsername(t *testing.T) {
	assert.Equal(t, "alice", security.NormalizeUsername("  Alice "))
	assert.Equal(t, "bob_2", security.NormalizeUsername("BOB_2"))
}

func TestValidateUsername(t *testing.T) {
	cases := map[string]string{
		"":                      security.IssueRequired,
		"ab":                    security.IssueTooShort,
		strings.Repeat("a", 33): security.IssueTooLong,
		"has space":             security.IssueInvalidFormat,
		"umlaut-ä":              security.IssueInvalidFormat,
		"semi;colon":            security.IssueInvalidFormat,
		"<script>":              security.IssueInvalidFormat,
		"Upper":                 security.IssueInvalidFormat,
		"name' OR '1'='1":       security.IssueInvalidFormat,
		"../etc/passwd":         security.IssueInvalidFormat,
		"line\nbreak":           security.IssueInvalidFormat,
		"null\x00byte":          security.IssueInvalidFormat,
		"emoji-\U0001F600-name": security.IssueInvalidFormat,
	}
	for input, expectedCode := range cases {
		t.Run(input, func(t *testing.T) {
			assert.Equal(t, []apierror.FieldIssue{{Field: "username", Code: expectedCode}},
				security.ValidateUsername(input))
		})
	}

	for _, valid := range []string{"abc", "alice", "trader_01", "x-y-z", strings.Repeat("a", 32)} {
		assert.Empty(t, security.ValidateUsername(valid), valid)
	}
}

func TestValidateNewPassword(t *testing.T) {
	cases := map[string]struct {
		password string
		code     string
	}{
		"empty":               {"", security.IssueRequired},
		"eleven characters":   {"abcdefghijk", security.IssueTooShort},
		"129 characters":      {strings.Repeat("a", 129), security.IssueTooLong},
		"invalid utf-8":       {"abcdefghijkl\xff", security.IssueInvalidFormat},
		"multibyte too short": {"ääääääääääa", security.IssueTooShort},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, []apierror.FieldIssue{{Field: "newPassword", Code: testCase.code}},
				security.ValidateNewPassword("newPassword", testCase.password))
		})
	}

	assert.Empty(t, security.ValidateNewPassword("password", "twelve chars"))
	assert.Empty(t, security.ValidateNewPassword("password", "äöüäöüäöüäöü"), "12 multibyte characters are enough")
	assert.Empty(t, security.ValidateNewPassword("password", strings.Repeat("a", 128)))
}

func TestValidatePasswordInput(t *testing.T) {
	assert.Equal(t, []apierror.FieldIssue{{Field: "password", Code: security.IssueRequired}},
		security.ValidatePasswordInput("password", ""))
	assert.Equal(t, []apierror.FieldIssue{{Field: "password", Code: security.IssueTooLong}},
		security.ValidatePasswordInput("password", strings.Repeat("a", 513)))
	assert.Empty(t, security.ValidatePasswordInput("password", "short"), "login must not enforce the minimum length")
}
