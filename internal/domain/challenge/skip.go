package challenge

import (
	"slices"
	"strings"
	"time"

	"github.com/IWillBeGoogler/iwillbegoogler-monolith-go/internal/domain"
)

// Kinds of a skipped date.
const (
	SkipRest  = "rest"  // keeps the streak; the day still has its number
	SkipPause = "pause" // outside the timeline: the challenge ends later

	MaxRestPerMonth = 2
	MaxPauseDays    = 14
	// A freeze is earned by every FreezeEvery done days of a streak, at most
	// MaxFreezes are held, and one covers a missed day by itself.
	FreezeEvery = 7
	MaxFreezes  = 2
)

var (
	ErrRestDate    = domain.Invalid("a rest day must be today or later, inside the challenge and not done")
	ErrRestLimit   = domain.Invalid("at most 2 rest days per month")
	ErrRestPassed  = domain.Invalid("only a future rest day can be cancelled")
	ErrPaused      = domain.Invalid("a challenge can be paused only once")
	ErrPauseLength = domain.Invalid("a pause lasts 1 to 14 days")
	ErrPauseDate   = domain.Invalid("a pause starts today or later, in a running challenge, on days not done")
)

// Skip is a date that is not expected to be done.
type Skip struct {
	Date string `json:"date"`
	Kind string `json:"kind"`
}

// Progress is the challenge's stats at now, from the counted dates.
func (c Challenge) Progress(done []string, now time.Time) Stats {
	return ComputeSkips(c.StartDate, c.Days, done, c.Skips, Today(c.Timezone, now))
}

// RestLeft is how many rest days remain in the month of date.
func RestLeft(skips []Skip, date string) int {
	if len(date) < len("2006-01") {
		return 0
	}
	n := MaxRestPerMonth
	for _, s := range skips {
		if s.Kind == SkipRest && strings.HasPrefix(s.Date, date[:len("2006-01")]) {
			n--
		}
	}
	return max(n, 0)
}

// NewRest checks that date may become a rest day.
func NewRest(c Challenge, date string, done []string, now time.Time) (Skip, error) {
	today := Today(c.Timezone, now)
	end := c.Progress(done, now).EndDate
	if _, err := time.Parse(dateLayout, date); err != nil || date < today || date < c.StartDate || date > end ||
		slices.Contains(done, date) || slices.ContainsFunc(c.Skips, func(s Skip) bool { return s.Date == date }) {
		return Skip{}, ErrRestDate
	}
	if RestLeft(c.Skips, date) == 0 {
		return Skip{}, ErrRestLimit
	}
	return Skip{Date: date, Kind: SkipRest}, nil
}

// NewPause checks a pause of n days from start and returns its dates. Rest
// days inside it become paused days.
func NewPause(c Challenge, start string, n int, done []string, now time.Time) ([]Skip, error) {
	if slices.ContainsFunc(c.Skips, func(s Skip) bool { return s.Kind == SkipPause }) {
		return nil, ErrPaused
	}
	if n < 1 || n > MaxPauseDays {
		return nil, ErrPauseLength
	}
	today := Today(c.Timezone, now)
	stats := c.Progress(done, now)
	first, err := time.Parse(dateLayout, start)
	if err != nil || today < c.StartDate || stats.Ended || start < today || start > stats.EndDate {
		return nil, ErrPauseDate
	}
	out := make([]Skip, n)
	for i := range out {
		d := first.AddDate(0, 0, i).Format(dateLayout)
		if slices.Contains(done, d) {
			return nil, ErrPauseDate
		}
		out[i] = Skip{Date: d, Kind: SkipPause}
	}
	return out, nil
}

// CheckPostDay checks that a post may fill date: "" (its publish date), or a
// day from the start to today that is not paused.
func CheckPostDay(c Challenge, date string, now time.Time) error {
	if date == "" {
		return nil
	}
	if _, err := time.Parse(dateLayout, date); err != nil || date < c.StartDate || date > Today(c.Timezone, now) ||
		slices.ContainsFunc(c.Skips, func(s Skip) bool { return s.Date == date && s.Kind == SkipPause }) {
		return ErrPostDay
	}
	return nil
}
