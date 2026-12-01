package challenge

import (
	"hash/fnv"
	"slices"
	"time"
)

// Nudge kinds.
const (
	NudgeEvening = "evening" // today is not done yet
	NudgeBroken  = "broken"  // yesterday broke a streak
	NudgeSilent  = "silent"  // several days without a post

	silentAfter = 3 // missed days before the nudge turns to "silent"
	giveUpAfter = 7 // missed days after which reminders stop until a post

	// Variants is how many wordings each message has.
	Variants = 4
)

// Milestones are the counted-day totals worth announcing.
var Milestones = []int{7, 30, 50, 100}

// Candidate is a challenge that may be due a reminder, with all its counted
// dates.
type Candidate struct {
	ChallengeID int
	UserID      int
	Timezone    string
	RemindAt    string // "HH:MM"
	StartDate   string
	Done        []string
	Skips       []Skip
}

// Due reports whether the reminder time has passed in the challenge's zone.
// Times late in the day are capped so that a periodic check cannot miss them
// before midnight.
func (c Candidate) Due(now time.Time) bool {
	loc, err := time.LoadLocation(c.Timezone)
	if err != nil {
		loc = time.UTC
	}
	return now.In(loc).Format(clockLayout) >= min(c.RemindAt, "23:50")
}

// NudgeKind picks the reminder for today, or "" for none. Skipped dates are
// neither reminded about nor counted as missed.
func NudgeKind(today, start string, done []string, skips ...Skip) string {
	now, err := time.Parse(dateLayout, today)
	skipped := func(d string) bool { return slices.ContainsFunc(skips, func(s Skip) bool { return s.Date == d }) }
	if err != nil || today < start || slices.Contains(done, today) || skipped(today) {
		return ""
	}
	first, err := time.Parse(dateLayout, start)
	if err != nil {
		return ""
	}
	last := ""
	for _, d := range done {
		if d >= start && d < today && d > last {
			last = d
		}
	}
	// missed counts the whole days without a post before today.
	from := first
	if t, err := time.Parse(dateLayout, last); err == nil {
		from = t.AddDate(0, 0, 1)
	}
	missed := 0
	for d := from; d.Before(now); d = d.AddDate(0, 0, 1) {
		if !skipped(d.Format(dateLayout)) {
			missed++
		}
	}
	switch {
	case missed >= giveUpAfter:
		return ""
	case missed >= silentAfter:
		return NudgeSilent
	case missed == 1 && last != "":
		return NudgeBroken
	}
	return NudgeEvening
}

// MissedYesterday reports whether the day before today was expected and not
// done: not skipped and not covered by a freeze.
func (c Candidate) MissedYesterday(today string) bool {
	t, err := time.Parse(dateLayout, today)
	if err != nil {
		return false
	}
	y := t.AddDate(0, 0, -1).Format(dateLayout)
	if y < c.StartDate || slices.Contains(c.Done, y) || slices.ContainsFunc(c.Skips, func(s Skip) bool { return s.Date == y }) {
		return false
	}
	return !slices.Contains(ComputeSkips(c.StartDate, MaxDays, c.Done, c.Skips, today).Frozen, y)
}

// Kind picks today's reminder like NudgeKind, without calling a streak broken
// when a freeze kept it.
func (c Candidate) Kind(today string) string {
	kind := NudgeKind(today, c.StartDate, c.Done, c.Skips...)
	if kind == NudgeBroken && !c.MissedYesterday(today) {
		return NudgeEvening
	}
	return kind
}

// Variant picks a message wording from the date: stable within a day.
func Variant(date string) int {
	h := fnv.New32a()
	_, _ = h.Write([]byte(date))
	return int(h.Sum32() % Variants)
}
