// Package challenge tracks "N days of ..." writing challenges. Progress is
// never stored: it is computed from the linked posts on every read.
package challenge

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/IWillBeGoogler/iwillbegoogler-monolith-go/internal/domain"
)

const (
	MinDays   = 7
	MaxDays   = 365
	MaxActive = 3 // running challenges per user
	// MaxStartAhead is how many days ahead a challenge may be scheduled.
	MaxStartAhead = 365
	MinChars      = 300 // shortest post body that counts as a day

	maxTitle       = 120
	maxDescription = 1000

	Public  = "public"
	Private = "private"

	dateLayout  = "2006-01-02"
	clockLayout = "15:04"
)

var (
	ErrTooManyActive = domain.Invalid("at most 3 running challenges")
	ErrEnded         = domain.Invalid("challenge has ended")
	ErrNotOwnPost    = domain.Invalid("post must belong to the challenge owner")
	ErrBadTimezone   = domain.Invalid("timezone must be an IANA zone name")
	ErrBadStartDate  = domain.Invalid("start date must be between today and a year ahead")
	ErrStarted       = domain.Invalid("start date cannot change once a day is done")
	ErrFutureDay     = domain.Invalid("a future day cannot be ticked yet")
	ErrPostDay       = domain.Invalid("a post fills a day of the challenge from its start to today, not a paused one")
)

// Challenge is the stored aggregate. Dates are "YYYY-MM-DD" in Timezone.
type Challenge struct {
	ID          int       `json:"id"`
	UserID      int       `json:"user_id"`
	Author      string    `json:"author"`
	Title       string    `json:"title"`
	Description string    `json:"description"`
	Days        int       `json:"days"`
	Visibility  string    `json:"visibility"`
	Timezone    string    `json:"timezone"`
	StartDate   string    `json:"start_date"`
	DaysDone    int       `json:"days_done"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
	// PostIDs are all linked posts, drafts too; only on the owner's own list.
	PostIDs []int `json:"post_ids,omitempty"`
	// Skips are the rest and paused dates, in order.
	Skips []Skip `json:"skips"`
	// InCatalog lists a public challenge with a plan in the catalog.
	InCatalog bool `json:"in_catalog"`
	// CopyCount counts the challenges copied from this one.
	CopyCount int `json:"copy_count"`
	// Reminder settings are private: Detail shows them to the owner only.
	Reminders bool   `json:"-"`
	RemindAt  string `json:"-"` // "HH:MM" in Timezone
}

// Input creates a challenge; Days and Timezone cannot change afterwards.
type Input struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	Days        int    `json:"days"`
	Visibility  string `json:"visibility"` // "public" (default) or "private"
	Timezone    string `json:"timezone"`   // IANA name, e.g. "Asia/Tashkent"
	// StartDate "YYYY-MM-DD" in Timezone; empty means today on create and
	// unchanged on update.
	StartDate string `json:"start_date,omitempty"`
	// Update only; left out keeps the current value.
	InCatalog *bool  `json:"in_catalog,omitempty"`
	Reminders *bool  `json:"reminders,omitempty"`
	RemindAt  string `json:"remind_at,omitempty"` // "HH:MM"
}

func (in Input) Normalize() (Input, error) {
	in.Title = strings.TrimSpace(in.Title)
	in.Description = strings.TrimSpace(in.Description)
	in.Timezone = strings.TrimSpace(in.Timezone)
	if in.Visibility == "" {
		in.Visibility = Public
	}
	switch {
	case in.Title == "":
		return in, domain.Invalid("title required")
	case utf8.RuneCountInString(in.Title) > maxTitle:
		return in, domain.Invalid("title too long")
	case utf8.RuneCountInString(in.Description) > maxDescription:
		return in, domain.Invalid("description too long")
	case in.Days < MinDays || in.Days > MaxDays:
		return in, domain.Invalid("days must be between 7 and 365")
	case in.Visibility != Public && in.Visibility != Private:
		return in, domain.Invalid("visibility must be public or private")
	case in.Timezone == "" || in.Timezone == "Local":
		return in, ErrBadTimezone
	}
	if _, err := time.LoadLocation(in.Timezone); err != nil {
		return in, ErrBadTimezone
	}
	if in.RemindAt != "" {
		if _, err := time.Parse(clockLayout, in.RemindAt); err != nil || len(in.RemindAt) != len(clockLayout) {
			return in, domain.Invalid("remind_at must be HH:MM")
		}
	}
	return in, nil
}

// CheckStart reports whether a challenge may be scheduled to start on date:
// from today in the zone up to MaxStartAhead days later.
func CheckStart(date, timezone string, now time.Time) error {
	if _, err := time.Parse(dateLayout, date); err != nil {
		return ErrBadStartDate
	}
	today := Today(timezone, now)
	t, err := time.Parse(dateLayout, today)
	if err != nil || date < today || date > t.AddDate(0, 0, MaxStartAhead).Format(dateLayout) {
		return ErrBadStartDate
	}
	return nil
}

// Today is the calendar date at now in the zone (UTC if the zone is unknown).
func Today(timezone string, now time.Time) string {
	loc, err := time.LoadLocation(timezone)
	if err != nil {
		loc = time.UTC
	}
	return now.In(loc).Format(dateLayout)
}

// Day is a counted day: the first long enough published post of that date.
type Day struct {
	Date   string `json:"date"`
	N      int    `json:"n"` // 1-based day number
	PostID int    `json:"post_id"`
	Title  string `json:"title"`
	Slug   string `json:"slug"`
	Author string `json:"author"`
	// PublishedOn is the post's publish date in the challenge's timezone;
	// Late is true when it is after Date (a missed day filled afterwards).
	PublishedOn string `json:"-"`
	Late        bool   `json:"late,omitempty"`
}

// IsLate reports whether the post was published after the day it fills.
func (d Day) IsLate() bool { return d.PublishedOn > d.Date }

// Stats is the progress on a given date.
type Stats struct {
	DaysDone      int    `json:"days_done"`
	CurrentStreak int    `json:"current_streak"`
	BestStreak    int    `json:"best_streak"`
	Today         int    `json:"today"` // today's day number; 0 outside the challenge
	Ended         bool   `json:"ended"`
	EndDate       string `json:"end_date"` // last day, inclusive
	// Paused is true while today is paused; Today then stays on the last day
	// before the pause.
	Paused bool `json:"paused"`
	// Frozen are the missed dates a freeze covered; Freezes are still held.
	Frozen  []string `json:"frozen"`
	Freezes int      `json:"freezes_available"`
}

// Compute is ComputeSkips without skipped dates.
func Compute(start string, days int, done []string, today string) Stats {
	return ComputeSkips(start, days, done, nil, today)
}

// ComputeSkips derives the stats from the counted dates. A rest day, a pause
// and a day covered by a freeze keep a streak alive without adding to it. The
// current streak stands while today is not done yet. Dates outside the
// challenge, duplicates and paused dates are ignored.
func ComputeSkips(start string, days int, done []string, skips []Skip, today string) Stats {
	first, err := time.Parse(dateLayout, start)
	if err != nil {
		return Stats{}
	}
	now, err := time.Parse(dateLayout, today)
	if err != nil {
		return Stats{}
	}
	// offsets from the start date; both sides are UTC midnights
	offset := func(date string) (int, bool) {
		t, err := time.Parse(dateLayout, date)
		return int(t.Sub(first) / (24 * time.Hour)), err == nil
	}
	skip, total := map[int]string{}, days
	for _, s := range skips {
		if o, ok := offset(s.Date); ok && o >= 0 {
			skip[o] = s.Kind
			if s.Kind == SkipPause {
				total++
			}
		}
	}
	set := map[int]bool{}
	for _, d := range done {
		if o, ok := offset(d); ok {
			set[o] = true
		}
	}
	t := int(now.Sub(first) / (24 * time.Hour))
	s := Stats{Ended: t >= total, EndDate: first.AddDate(0, 0, total-1).Format(dateLayout), Frozen: []string{}}
	run, earned := 0, 0
	for o := range total {
		switch {
		case set[o] && skip[o] != SkipPause:
			s.DaysDone++
			run++
			if earned++; earned%FreezeEvery == 0 {
				s.Freezes = min(s.Freezes+1, MaxFreezes)
			}
			s.BestStreak = max(s.BestStreak, run)
		case skip[o] != "" || o == t:
		case o < t && run > 0 && s.Freezes > 0:
			s.Freezes--
			s.Frozen = append(s.Frozen, first.AddDate(0, 0, o).Format(dateLayout))
		default:
			run, earned = 0, 0
		}
		if o == t {
			s.CurrentStreak = run
		}
	}
	if t == total {
		s.CurrentStreak = run
	}
	if t >= 0 && t < total {
		s.Paused = skip[t] == SkipPause
		for o := range t + 1 {
			if skip[o] != SkipPause {
				s.Today++
			}
		}
	}
	return s
}

// Detail is a challenge with its progress and counted days in order.
type Detail struct {
	Challenge
	Stats   Stats `json:"stats"`
	Entries []Day `json:"entries"`
	// Checked are the dates passed by ticking the whole plan day.
	Checked []string `json:"checked"`
	// CopiedFrom is the public challenge this one was copied from.
	CopiedFrom *Source `json:"copied_from,omitempty"`
	// Copies counts the challenges copied from this one.
	Copies       int  `json:"copies"`
	Followers    int  `json:"followers"`
	IsFollowing  bool `json:"is_following"`
	CheersToday  int  `json:"cheers_today"`
	CheeredToday bool `json:"cheered_today"`
	// CertificateID is the issued certificate, revoked or not.
	CertificateID string `json:"certificate_id,omitempty"`
	// Owner only.
	Reminders *bool     `json:"reminders,omitempty"`
	RemindAt  string    `json:"remind_at,omitempty"`
	RestLeft  *int      `json:"rest_left_this_month,omitempty"`
	Partners  []Partner `json:"partners,omitempty"`
}

// Source names the challenge another was copied from.
type Source struct {
	ID     int    `json:"id"`
	Author string `json:"author"`
	Title  string `json:"title"`
}

// CopyInput starts a copy of a challenge today.
type CopyInput struct {
	Timezone   string `json:"timezone"`
	Visibility string `json:"visibility"` // "public" (default) or "private"
}

// Cheers is the state of today's cheers after cheering.
type Cheers struct {
	CheersToday int  `json:"cheers_today"`
	Cheered     bool `json:"cheered"`
}

// PostPlace is a counted post's place in its challenge.
type PostPlace struct {
	Challenge Challenge `json:"challenge"`
	Day       int       `json:"day"`
	Of        int       `json:"of"`
}

// Page is one page of challenges.
type Page struct {
	Items      []Challenge
	Page       int
	Limit      int
	Total      int
	NextCursor string
}

func (p Page) Paginated() (any, any) {
	return p.Items, domain.NewMeta(p.Page, p.Limit, p.Total, p.NextCursor)
}

// Repository returns domain.ErrNotFound for a missing challenge. "Running"
// means the last day is not over yet at now, in the challenge's zone.
type Repository interface {
	// Create starts the challenge on in.StartDate, else now's date in
	// in.Timezone; it returns ErrTooManyActive when the user already runs MaxActive.
	Create(ctx context.Context, userID int, in Input, now time.Time) (Challenge, error)
	Get(ctx context.Context, id int) (Challenge, error)
	// Update changes title, description, visibility, the start date, the
	// catalog flag and the reminder settings (nil flags and empty dates and
	// times keep them). A new start date drops the skipped dates, a private
	// challenge leaves the catalog.
	Update(ctx context.Context, id int, in Input) (Challenge, error)
	Delete(ctx context.Context, id int) error
	// ListPublicActive lists public running challenges, newest start first.
	ListPublicActive(ctx context.Context, now time.Time, p domain.Paging) (Page, error)
	// ListByUser lists all the user's challenges, newest start first.
	ListByUser(ctx context.Context, userID int, p domain.Paging) (Page, error)
	// Running lists the user's running challenges with PostIDs.
	Running(ctx context.Context, userID int, now time.Time) ([]Challenge, error)
	CountActive(ctx context.Context, userID int, now time.Time) (int, error)
	// Link adds the post; linking it again to the same challenge is a no-op,
	// to another one is domain.ErrConflict.
	// day is the date the post fills; "" means its publish date.
	Link(ctx context.Context, id, postID int, day string) error
	Unlink(ctx context.Context, id, postID int) error
	// Days lists the counted days in date order.
	Days(ctx context.Context, id int) ([]Day, error)
	// OfPost returns the challenge a post is linked to.
	OfPost(ctx context.Context, postID int) (Challenge, error)

	// Follow and Unfollow are idempotent.
	Follow(ctx context.Context, id, userID int) error
	Unfollow(ctx context.Context, id, userID int) error
	// FollowerIDs and CountFollowers skip deleted accounts.
	FollowerIDs(ctx context.Context, id int) ([]int, error)
	CountFollowers(ctx context.Context, id int) (int, error)
	IsFollowing(ctx context.Context, id, userID int) (bool, error)
	// ListFollowed lists the public challenges the user follows.
	ListFollowed(ctx context.Context, userID int, p domain.Paging) (Page, error)
	// Cheer records one cheer per user per day; a repeat is a no-op.
	Cheer(ctx context.Context, id, userID int, day string) error
	CheersOn(ctx context.Context, id int, day string) (int, error)
	Cheered(ctx context.Context, id, userID int, day string) (bool, error)

	// PlanDays lists the plan in day order; empty when there is none.
	PlanDays(ctx context.Context, id int) ([]PlanDay, error)
	// ReplacePlan swaps all days in one transaction and drops the ticks
	// whose item is gone.
	ReplacePlan(ctx context.Context, id int, days []PlanDay) error
	// PlanChecks returns one user's ticks as day -> item keys.
	PlanChecks(ctx context.Context, id, userID int) (map[int][]string, error)
	PlanItemExists(ctx context.Context, id, day int, key string) (bool, error)
	// Tick and Untick are idempotent.
	Tick(ctx context.Context, id, userID, day int, key string) error
	Untick(ctx context.Context, id, userID, day int, key string) error

	// CheckedDates lists the dates passed by checklist, in order.
	CheckedDates(ctx context.Context, id int) ([]string, error)
	// SyncCheckedDay marks date as passed when the user has ticked every item
	// of the plan day, and clears the mark otherwise. It reports a new pass.
	SyncCheckedDay(ctx context.Context, id, userID, day int, date string) (bool, error)
	// Copy is Create for a copy of source, with its plan.
	Copy(ctx context.Context, userID, source int, in Input, now time.Time) (Challenge, error)
	// CopiedFrom is the source of a copy; not found when there is none the
	// public may see.
	CopiedFrom(ctx context.Context, id int) (Source, error)
	CountCopies(ctx context.Context, id int) (int, error)

	// DayLogs lists the owner's records in day order, notes included.
	DayLogs(ctx context.Context, id int) ([]DayLog, error)
	// SaveDayLog replaces one day's record; an empty one deletes it.
	SaveDayLog(ctx context.Context, id int, l DayLog) error

	// ChangeSkips adds the dates change returns, given the challenge locked
	// against other changes; a paused date replaces a rest day.
	ChangeSkips(ctx context.Context, id int, change func(Challenge) ([]Skip, error)) error
	// RemoveRest deletes a rest day; not found when date is none.
	RemoveRest(ctx context.Context, id int, date string) error

	SocialRepository

	// Claim takes a send-once key; false if it was already taken.
	Claim(ctx context.Context, key string) (bool, error)
	// PurgeSent drops keys older than before, except milestone keys, which
	// must hold for the life of the challenge.
	PurgeSent(ctx context.Context, before time.Time) error
	// ReminderCandidates lists running challenges with reminders on whose
	// owner is not deleted.
	ReminderCandidates(ctx context.Context, now time.Time) ([]Candidate, error)

	// Certificate finds one by id; those of deleted accounts are not found.
	Certificate(ctx context.Context, id string) (Certificate, error)
	CertificateOf(ctx context.Context, challengeID int) (Certificate, error)
	// IssueCertificate stores c unless the challenge already has one; it
	// returns the stored one and whether it is new.
	IssueCertificate(ctx context.Context, challengeID int, c Certificate) (Certificate, bool, error)
	ListCertificates(ctx context.Context, p domain.Paging) (CertificatePage, error)
	// RevokeCertificate returns ErrCertificateRevoked on a repeat.
	RevokeCertificate(ctx context.Context, id, reason string) (Certificate, error)
}
