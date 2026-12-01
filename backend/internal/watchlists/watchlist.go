// Package watchlists defines watchlists (named, ordered lists of symbols) and validates them.
//
// Data classification: Internal. A watchlist belongs to exactly one user; ownership is enforced
// by the store, which filters every query by the authenticated user's id.
package watchlists

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"backend/internal/apierror"
	"backend/internal/market"
	"backend/internal/security"
	"backend/internal/store"
)

// Limits.
const (
	MaxWatchlistsPerUser = 20
	MaxSymbols           = 200
	MaxNameLength        = 40
)

// Watchlist is the JSON shape shared with the frontend.
type Watchlist struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Symbols []string `json:"symbols"`
}

// FromRow converts a stored watchlist to its JSON shape.
func FromRow(row store.WatchlistRow) Watchlist {
	return Watchlist{ID: row.ID, Name: row.Name, Symbols: row.Symbols}
}

// CreateInput is the request body for a new watchlist.
type CreateInput struct {
	Name    string   `json:"name"`
	Symbols []string `json:"symbols"`
}

// UpdateInput is the request body for changing a watchlist; absent fields stay unchanged.
type UpdateInput struct {
	Name    *string  `json:"name"`
	Symbols []string `json:"symbols"`
}

// NormalizeName trims a name; ValidateName reports a problem with it, or "".
func NormalizeName(name string) string {
	return strings.TrimSpace(name)
}

// ValidateName returns the issue code for an invalid name, or "".
func ValidateName(name string) string {
	switch {
	case name == "":
		return security.IssueRequired
	case !utf8.ValidString(name) || strings.ContainsFunc(name, unicode.IsControl):
		return security.IssueInvalidValue
	case utf8.RuneCountInString(name) > MaxNameLength:
		return security.IssueTooLong
	}
	return ""
}

// NormalizeSymbols upper-cases and trims symbols and drops duplicates, keeping the first
// occurrence and the order.
func NormalizeSymbols(symbols []string) []string {
	seen := make(map[string]bool, len(symbols))
	result := make([]string, 0, len(symbols))
	for _, symbol := range symbols {
		normalized := strings.ToUpper(strings.TrimSpace(symbol))
		if !seen[normalized] {
			seen[normalized] = true
			result = append(result, normalized)
		}
	}
	return result
}

// SymbolsIssue checks the shape and count of symbols (their existence is checked by the caller
// against the catalog); it returns an issue code or "".
func SymbolsIssue(symbols []string) string {
	if len(symbols) > MaxSymbols {
		return security.IssueTooLong
	}
	for _, symbol := range symbols {
		if !market.ValidSymbolFormat(symbol) {
			return security.IssueInvalidValue
		}
	}
	return ""
}

// Issue builds a field issue, or nil for an empty code.
func Issue(field, code string) []apierror.FieldIssue {
	if code == "" {
		return nil
	}
	return []apierror.FieldIssue{{Field: field, Code: code}}
}
