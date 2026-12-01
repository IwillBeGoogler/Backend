package challenge

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/IWillBeGoogler/iwillbegoogler-monolith-go/internal/domain"
)

const (
	// InviteTTL is how long an invite link works.
	InviteTTL = 14 * 24 * time.Hour
	// MaxInviteUses limits a group link; a partner link works once.
	MaxInviteUses = 50
	// MaxStandings caps a leaderboard.
	MaxStandings = 50
	// MaxDayComments caps the comments shown under a day.
	MaxDayComments = 200

	maxAnswer = 1000
	// ReviewQuestions is how many answers a weekly review holds.
	ReviewQuestions = 5
)

var (
	ErrOwnInvite  = domain.Invalid("this is your own challenge")
	ErrPublicOnly = domain.Invalid("only public challenges have comments")
)

// Standing is a challenge with its counted dates, to compare progress.
type Standing struct {
	Challenge
	Done []string
}

// Place is one row of a leaderboard.
type Place struct {
	ChallengeID   int    `json:"challenge_id"`
	UserID        int    `json:"user_id"`
	Author        string `json:"author"`
	StartDate     string `json:"start_date"`
	Days          int    `json:"days"`
	DaysDone      int    `json:"days_done"`
	CurrentStreak int    `json:"current_streak"`
}

// Place is the standing's leaderboard row at now.
func (s Standing) Place(now time.Time) Place {
	st := s.Progress(s.Done, now)
	return Place{ChallengeID: s.ID, UserID: s.UserID, Author: s.Author, StartDate: s.StartDate, Days: s.Days,
		DaysDone: st.DaysDone, CurrentStreak: st.CurrentStreak}
}

// Rank orders the places by days done, then by the running streak.
func Rank(places []Place) []Place {
	slices.SortStableFunc(places, func(a, b Place) int {
		if a.DaysDone != b.DaysDone {
			return b.DaysDone - a.DaysDone
		}
		return b.CurrentStreak - a.CurrentStreak
	})
	return places
}

// Partner is the progress of an accountability partner.
type Partner = Place

// Badge is a streak threshold a user reached in a public challenge.
type Badge struct {
	Threshold   int    `json:"threshold"`
	ChallengeID int    `json:"challenge_id"`
	Title       string `json:"title"`
}

// Badges are the reached thresholds, each from the first challenge that did.
func Badges(list []Standing, now time.Time) []Badge {
	out := []Badge{}
	for _, m := range Milestones {
		for _, s := range list {
			if s.Progress(s.Done, now).BestStreak >= m {
				out = append(out, Badge{Threshold: m, ChallengeID: s.ID, Title: s.Title})
				break
			}
		}
	}
	return out
}

// Invite lets a signed-in user copy a challenge, a private one too. Only the
// hash of its token is stored.
type Invite struct {
	ChallengeID int
	Partner     bool
	MaxUses     int
	ExpiresAt   time.Time
}

// InviteLink is a new invite; the token is never shown again.
type InviteLink struct {
	Token     string    `json:"token"`
	Partner   bool      `json:"partner"`
	ExpiresAt time.Time `json:"expires_at"`
}

// InvitePreview is what a link holder sees before accepting.
type InvitePreview struct {
	ChallengeID int    `json:"challenge_id"`
	Author      string `json:"author"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Days        int    `json:"days"`
	StartDate   string `json:"start_date"`
	Partner     bool   `json:"partner"`
}

// NewInviteToken returns an unguessable 128-bit URL-safe token.
func NewInviteToken() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b) // never fails
	return base64.RawURLEncoding.EncodeToString(b)
}

// HashToken is the stored form of an invite token.
func HashToken(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

// DayComment is a public remark under one day of a challenge.
type DayComment struct {
	ID          int       `json:"id"`
	ChallengeID int       `json:"challenge_id"`
	Day         int       `json:"day"`
	UserID      int       `json:"user_id"`
	Author      string    `json:"author"`
	Body        string    `json:"body"`
	CreatedAt   time.Time `json:"created_at"`
}

// Review is the owner's private answers about one week.
type Review struct {
	Week    int      `json:"week"`
	Answers []string `json:"answers"`
}

// Empty reports whether no question is answered.
func (r Review) Empty() bool { return strings.Join(r.Answers, "") == "" }

// Normalize trims and checks the answers.
func (r Review) Normalize() (Review, error) {
	if len(r.Answers) != ReviewQuestions {
		return r, domain.Invalid("a review has 5 answers")
	}
	answers := make([]string, len(r.Answers))
	for i, a := range r.Answers {
		answers[i] = strings.TrimSpace(a)
		if utf8.RuneCountInString(answers[i]) > maxAnswer || strings.ContainsRune(a, 0) {
			return r, domain.Invalid("answer too long or malformed")
		}
	}
	r.Answers = answers
	return r, nil
}

// Week is the 1-based week of a day number.
func Week(day int) int { return (day + 6) / 7 }

// SocialRepository is the part of Repository shared between challenges.
type SocialRepository interface {
	// ListCatalog lists the public catalog challenges with a plan whose title
	// contains q (any case), newest start first.
	ListCatalog(ctx context.Context, q string, p domain.Paging) (Page, error)
	// CopyStandings lists a challenge and its copies that are public, most
	// done days first, at most MaxStandings.
	CopyStandings(ctx context.Context, source int) ([]Standing, error)
	// UserStandings lists the user's public challenges, oldest first.
	UserStandings(ctx context.Context, userID int) ([]Standing, error)

	CreateInvite(ctx context.Context, hash []byte, in Invite) error
	// FindInvite returns a usable invite: not expired, revoked or used up.
	FindInvite(ctx context.Context, hash []byte, now time.Time) (Invite, error)
	// UseInvite counts one use of a usable invite, atomically.
	UseInvite(ctx context.Context, hash []byte, now time.Time) error
	ReleaseInvite(ctx context.Context, hash []byte) error
	RevokeInvites(ctx context.Context, challengeID int, now time.Time) error
	// Pair makes two challenges partners; Unpair is idempotent.
	Pair(ctx context.Context, a, b int) error
	Unpair(ctx context.Context, a, b int) error
	// PartnerStandings lists the partners of a challenge.
	PartnerStandings(ctx context.Context, id int) ([]Standing, error)

	AddDayComment(ctx context.Context, c DayComment) (DayComment, error)
	DayComment(ctx context.Context, id int) (DayComment, error)
	// DayComments lists one day's newest MaxDayComments, oldest first.
	DayComments(ctx context.Context, id, day int) ([]DayComment, error)
	// DayCommentCounts maps day numbers to comment counts.
	DayCommentCounts(ctx context.Context, id int) (map[int]int, error)
	DeleteDayComment(ctx context.Context, id int) error

	// Reviews lists the weekly reviews in week order.
	Reviews(ctx context.Context, id int) ([]Review, error)
	// SaveReview replaces one week's review; an empty one deletes it.
	SaveReview(ctx context.Context, id int, r Review) error
}
