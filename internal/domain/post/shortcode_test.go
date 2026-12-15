package post

import (
	"regexp"
	"testing"
)

func TestNewShortCode(t *testing.T) {
	re := regexp.MustCompile(`^[0-9A-Za-z]{5}$`)
	seen := map[string]bool{}
	for range 2000 {
		c := NewShortCode()
		if !re.MatchString(c) || !ValidShortCode(c) {
			t.Fatalf("bad code %q", c)
		}
		seen[c] = true
	}
	if len(seen) < 1990 {
		t.Errorf("only %d distinct codes of 2000", len(seen))
	}
	for _, bad := range []string{"", "abcd", "abcdef", "ab-de", "ab de"} {
		if ValidShortCode(bad) {
			t.Errorf("%q accepted", bad)
		}
	}
}
