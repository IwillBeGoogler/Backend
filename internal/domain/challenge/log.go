package challenge

import (
	"strings"
	"unicode/utf8"

	"github.com/IWillBeGoogler/iwillbegoogler-monolith-go/internal/domain"
)

const (
	maxNote    = 4000
	maxMinutes = 24 * 60
)

// DayLog is the owner's record of one day. Note is private: only the owner
// ever receives it. Minutes and ProofURL are as visible as the challenge.
type DayLog struct {
	Day      int    `json:"day"`
	Note     string `json:"note,omitempty"`
	Minutes  int    `json:"minutes"`
	ProofURL string `json:"proof_url,omitempty"`
}

// Empty reports whether there is nothing to keep.
func (l DayLog) Empty() bool { return l.Note == "" && l.Minutes == 0 && l.ProofURL == "" }

// Normalize trims and validates the record.
func (l DayLog) Normalize() (DayLog, error) {
	l.Note, l.ProofURL = strings.TrimSpace(l.Note), strings.TrimSpace(l.ProofURL)
	switch {
	case utf8.RuneCountInString(l.Note) > maxNote:
		return l, domain.Invalid("note too long")
	case l.Minutes < 0 || l.Minutes > maxMinutes:
		return l, domain.Invalid("minutes must be between 0 and 1440")
	case l.ProofURL != "" && !httpsURL(l.ProofURL):
		return l, domain.Invalid("proof must be an https link")
	}
	return l, nil
}
