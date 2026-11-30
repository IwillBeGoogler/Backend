package challenge

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/IWillBeGoogler/iwillbegoogler-monolith-go/internal/domain"
)

// Plan item kinds.
const (
	KindVideo    = "video"
	KindResource = "resource"
	KindTask     = "task"
)

const (
	MaxPlanItems = 10 // items per day

	maxTopic    = 120
	maxWeek     = 120
	maxItemText = 500
	maxItemURL  = 500
	keyLen      = 12
)

// PlanItem is one checklist line of a day.
type PlanItem struct {
	Key  string `json:"key"` // set by Normalize; ignored on input
	Kind string `json:"kind"`
	Text string `json:"text"`
	URL  string `json:"url,omitempty"`
}

// PlanDay is what to do on one day of a challenge.
type PlanDay struct {
	Day   int        `json:"day"`
	Week  string     `json:"week"`
	Topic string     `json:"topic"`
	Items []PlanItem `json:"items"`
}

// PlanInput replaces a challenge's whole plan; no days clears it.
type PlanInput struct {
	Days []PlanDay `json:"days"`
}

// Plan is a challenge's plan with ticks as day -> item keys.
type Plan struct {
	Days        []PlanDay        `json:"days"`
	OwnerChecks map[int][]string `json:"owner_checks"`
	MyChecks    map[int][]string `json:"my_checks"` // empty when signed out
}

// ItemKey identifies an item across re-uploads: by its link, or by its text
// when it has none.
func ItemKey(kind, text, link string) string {
	sum := sha256.Sum256([]byte(kind + "\n" + cmp.Or(link, text)))
	return hex.EncodeToString(sum[:])[:keyLen]
}

// ValidKey reports whether s has the shape of an item key.
func ValidKey(s string) bool {
	return len(s) == keyLen && strings.Trim(s, "0123456789abcdef") == ""
}

// Normalize trims and validates a plan for a challenge of length days, sorts
// it by day and sets the item keys.
func (in PlanInput) Normalize(length int) (PlanInput, error) {
	days := make([]PlanDay, 0, len(in.Days))
	seen := map[int]bool{}
	for _, d := range in.Days {
		if d.Day < 1 || d.Day > length {
			return in, domain.Invalid(fmt.Sprintf("day %d is outside the challenge (1-%d)", d.Day, length))
		}
		if seen[d.Day] {
			return in, domain.Invalid(fmt.Sprintf("day %d appears twice", d.Day))
		}
		seen[d.Day] = true
		d, err := d.normalize()
		if err != nil {
			return in, domain.Invalid(fmt.Sprintf("day %d: %s", d.Day, err))
		}
		days = append(days, d)
	}
	slices.SortFunc(days, func(a, b PlanDay) int { return cmp.Compare(a.Day, b.Day) })
	return PlanInput{Days: days}, nil
}

func (d PlanDay) normalize() (PlanDay, error) {
	d.Topic, d.Week = strings.TrimSpace(d.Topic), strings.TrimSpace(d.Week)
	switch {
	case d.Topic == "" || utf8.RuneCountInString(d.Topic) > maxTopic:
		return d, fmt.Errorf("topic needs 1-%d characters", maxTopic)
	case utf8.RuneCountInString(d.Week) > maxWeek:
		return d, fmt.Errorf("week title too long")
	case len(d.Items) == 0 || len(d.Items) > MaxPlanItems:
		return d, fmt.Errorf("needs 1-%d items", MaxPlanItems)
	}
	items := make([]PlanItem, len(d.Items))
	keys := map[string]bool{}
	for i, it := range d.Items {
		it.Text, it.URL = strings.TrimSpace(it.Text), strings.TrimSpace(it.URL)
		switch {
		case it.Kind != KindVideo && it.Kind != KindResource && it.Kind != KindTask:
			return d, fmt.Errorf("kind must be video, resource or task")
		case it.Text == "" || utf8.RuneCountInString(it.Text) > maxItemText:
			return d, fmt.Errorf("item text needs 1-%d characters", maxItemText)
		case it.URL != "" && !httpsURL(it.URL):
			return d, fmt.Errorf("links must be https URLs of at most %d characters", maxItemURL)
		}
		it.Key = ItemKey(it.Kind, it.Text, it.URL)
		if keys[it.Key] {
			return d, fmt.Errorf("duplicate item")
		}
		keys[it.Key] = true
		items[i] = it
	}
	d.Items = items
	return d, nil
}

func httpsURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && u.Scheme == "https" && u.Host != "" && utf8.RuneCountInString(s) <= maxItemURL
}
