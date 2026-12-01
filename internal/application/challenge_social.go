package application

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/IWillBeGoogler/iwillbegoogler-monolith-go/internal/domain"
	"github.com/IWillBeGoogler/iwillbegoogler-monolith-go/internal/domain/challenge"
	"github.com/IWillBeGoogler/iwillbegoogler-monolith-go/internal/domain/comment"
	"github.com/IWillBeGoogler/iwillbegoogler-monolith-go/internal/domain/social"
	"github.com/IWillBeGoogler/iwillbegoogler-monolith-go/internal/domain/user"
)

// Rest days and pause

// doneOf loads the counted dates of a challenge.
func (b *Blog) doneOf(ctx context.Context, id int) ([]string, error) {
	days, err := b.Challenges.Days(ctx, id)
	if err != nil {
		return nil, err
	}
	checked, err := b.Challenges.CheckedDates(ctx, id)
	if err != nil {
		return nil, err
	}
	return doneDates(days, checked), nil
}

// ownerOnly loads a challenge for a change only its owner may make.
func (b *Blog) ownerOnly(ctx context.Context, actor user.User, id int) (challenge.Challenge, error) {
	c, err := b.Challenges.Get(ctx, id)
	switch {
	case err != nil:
		return c, err
	case !b.canSee(ctx, c, actor.ID):
		return challenge.Challenge{}, domain.ErrNotFound
	case c.UserID != actor.ID:
		return challenge.Challenge{}, domain.ErrForbidden
	}
	return c, nil
}

// AddRestDay makes today or a later date a rest day.
func (b *Blog) AddRestDay(ctx context.Context, actor user.User, id int, date string) error {
	ctx, span := tracer.Start(ctx, "Blog.AddRestDay")
	defer span.End()
	if _, err := b.ownerOnly(ctx, actor, id); err != nil {
		return err
	}
	done, err := b.doneOf(ctx, id)
	if err != nil {
		return err
	}
	return b.Challenges.ChangeSkips(ctx, id, func(c challenge.Challenge) ([]challenge.Skip, error) {
		s, err := challenge.NewRest(c, date, done, b.now())
		return []challenge.Skip{s}, err
	})
}

// RemoveRestDay cancels a rest day that has not come yet.
func (b *Blog) RemoveRestDay(ctx context.Context, actor user.User, id int, date string) error {
	ctx, span := tracer.Start(ctx, "Blog.RemoveRestDay")
	defer span.End()
	c, err := b.ownerOnly(ctx, actor, id)
	if err != nil {
		return err
	}
	if !slices.Contains(c.Skips, challenge.Skip{Date: date, Kind: challenge.SkipRest}) {
		return domain.ErrNotFound
	}
	if date <= challenge.Today(c.Timezone, b.now()) {
		return challenge.ErrRestPassed
	}
	return b.Challenges.RemoveRest(ctx, id, date)
}

// PauseChallenge pauses a running challenge once; it ends that much later.
func (b *Blog) PauseChallenge(ctx context.Context, actor user.User, id int, start string, days int) error {
	ctx, span := tracer.Start(ctx, "Blog.PauseChallenge")
	defer span.End()
	if _, err := b.ownerOnly(ctx, actor, id); err != nil {
		return err
	}
	done, err := b.doneOf(ctx, id)
	if err != nil {
		return err
	}
	return b.Challenges.ChangeSkips(ctx, id, func(c challenge.Challenge) ([]challenge.Skip, error) {
		return challenge.NewPause(c, start, days, done, b.now())
	})
}

// Catalog, leaderboard and badges

// checkCatalog allows listing a public challenge that has a plan.
func (b *Blog) checkCatalog(ctx context.Context, id int, visibility string) error {
	plan, err := b.Challenges.PlanDays(ctx, id)
	if err == nil && (visibility != challenge.Public || len(plan) == 0) {
		err = domain.Invalid("only a public challenge with a plan can be in the catalog")
	}
	return err
}

// ChallengeCatalog lists the challenges offered for copying.
func (b *Blog) ChallengeCatalog(ctx context.Context, q string, p domain.Paging) (challenge.Page, error) {
	ctx, span := tracer.Start(ctx, "Blog.ChallengeCatalog")
	defer span.End()
	q = strings.TrimSpace(q)
	if len(q) > 100 || strings.ContainsRune(q, 0) {
		return challenge.Page{}, domain.Invalid("bad search")
	}
	return b.Challenges.ListCatalog(ctx, q, p)
}

// ChallengeCopies ranks a public challenge and its public copies. Users in a
// block with the viewer are left out.
func (b *Blog) ChallengeCopies(ctx context.Context, id, viewerID int) ([]challenge.Place, error) {
	ctx, span := tracer.Start(ctx, "Blog.ChallengeCopies")
	defer span.End()
	c, err := b.Challenges.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if !b.canSee(ctx, c, viewerID) {
		return nil, domain.ErrNotFound
	}
	out := []challenge.Place{}
	if c.Visibility != challenge.Public {
		return out, nil
	}
	list, err := b.Challenges.CopyStandings(ctx, id)
	if err != nil {
		return nil, err
	}
	for _, s := range list {
		if viewerID != 0 {
			if err := b.notBlocked(ctx, viewerID, s.UserID); err != nil {
				continue
			}
		}
		out = append(out, s.Place(b.now()))
	}
	return challenge.Rank(out), nil
}

// ChallengeBadges are the streak badges of a user's public challenges.
func (b *Blog) ChallengeBadges(ctx context.Context, username string) ([]challenge.Badge, error) {
	ctx, span := tracer.Start(ctx, "Blog.ChallengeBadges")
	defer span.End()
	u, err := b.Users.GetByUsername(ctx, username)
	if err != nil {
		return nil, err
	}
	list, err := b.Challenges.UserStandings(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	return challenge.Badges(list, b.now()), nil
}

// Invites and partners

// InviteToChallenge makes a link that lets others copy the challenge.
func (b *Blog) InviteToChallenge(ctx context.Context, actor user.User, id int, partner bool) (challenge.InviteLink, error) {
	ctx, span := tracer.Start(ctx, "Blog.InviteToChallenge")
	defer span.End()
	if _, err := b.ownerOnly(ctx, actor, id); err != nil {
		return challenge.InviteLink{}, err
	}
	uses := challenge.MaxInviteUses
	if partner {
		uses = 1
	}
	link := challenge.InviteLink{Token: challenge.NewInviteToken(), Partner: partner, ExpiresAt: b.now().Add(challenge.InviteTTL)}
	err := b.Challenges.CreateInvite(ctx, challenge.HashToken(link.Token),
		challenge.Invite{ChallengeID: id, Partner: partner, MaxUses: uses, ExpiresAt: link.ExpiresAt})
	if err != nil {
		return challenge.InviteLink{}, err
	}
	return link, nil
}

// RevokeChallengeInvites stops every link of the challenge.
func (b *Blog) RevokeChallengeInvites(ctx context.Context, actor user.User, id int) error {
	ctx, span := tracer.Start(ctx, "Blog.RevokeChallengeInvites")
	defer span.End()
	if _, err := b.ownerOnly(ctx, actor, id); err != nil {
		return err
	}
	return b.Challenges.RevokeInvites(ctx, id, b.now())
}

func (b *Blog) invited(ctx context.Context, token string) (challenge.Invite, challenge.Challenge, error) {
	in, err := b.Challenges.FindInvite(ctx, challenge.HashToken(token), b.now())
	if err != nil {
		return in, challenge.Challenge{}, err
	}
	c, err := b.Challenges.Get(ctx, in.ChallengeID)
	return in, c, err
}

// ChallengeInvite shows what a usable link offers.
func (b *Blog) ChallengeInvite(ctx context.Context, token string) (challenge.InvitePreview, error) {
	ctx, span := tracer.Start(ctx, "Blog.ChallengeInvite")
	defer span.End()
	in, c, err := b.invited(ctx, token)
	if err != nil {
		return challenge.InvitePreview{}, err
	}
	return challenge.InvitePreview{ChallengeID: c.ID, Author: c.Author, Title: c.Title, Description: c.Description,
		Days: c.Days, StartDate: c.StartDate, Partner: in.Partner}, nil
}

// AcceptChallengeInvite copies the invited challenge for the actor, starting
// with it if it has not started, and pairs the two for a partner link.
func (b *Blog) AcceptChallengeInvite(ctx context.Context, actor user.User, token string, in challenge.CopyInput) (challenge.Challenge, error) {
	ctx, span := tracer.Start(ctx, "Blog.AcceptChallengeInvite")
	defer span.End()
	var none challenge.Challenge
	if err := b.Authz.Can(ctx, "post", "create", 0, 0); err != nil {
		return none, err
	}
	if err := b.requireVerified(actor); err != nil {
		return none, err
	}
	invite, src, err := b.invited(ctx, token)
	if err != nil {
		return none, err
	}
	if src.UserID == actor.ID {
		return none, challenge.ErrOwnInvite
	}
	if err := b.notBlocked(ctx, actor.ID, src.UserID); err != nil {
		return none, err
	}
	create, err := challenge.Input{Title: src.Title, Description: src.Description, Days: src.Days,
		Visibility: in.Visibility, Timezone: in.Timezone}.Normalize()
	if err != nil {
		return none, err
	}
	now := b.now()
	if challenge.CheckStart(src.StartDate, create.Timezone, now) == nil {
		create.StartDate = src.StartDate
	}
	hash := challenge.HashToken(token)
	if err := b.Challenges.UseInvite(ctx, hash, now); err != nil {
		return none, err
	}
	c, err := b.Challenges.Copy(ctx, actor.ID, src.ID, create, now)
	if err != nil {
		// give the use back even if the caller is gone
		return none, errors.Join(err, b.Challenges.ReleaseInvite(context.WithoutCancel(ctx), hash))
	}
	if invite.Partner {
		if err := b.Challenges.Pair(ctx, src.ID, c.ID); err != nil {
			undo := context.WithoutCancel(ctx)
			return none, errors.Join(err, b.Challenges.Delete(undo, c.ID), b.Challenges.ReleaseInvite(undo, hash))
		}
	}
	return c, nil
}

// RemoveChallengePartner ends a partnership, from either side.
func (b *Blog) RemoveChallengePartner(ctx context.Context, actor user.User, id, partnerID int) error {
	ctx, span := tracer.Start(ctx, "Blog.RemoveChallengePartner")
	defer span.End()
	if _, err := b.ownerOnly(ctx, actor, id); err != nil {
		return err
	}
	return b.Challenges.Unpair(ctx, id, partnerID)
}

func (b *Blog) partners(ctx context.Context, c challenge.Challenge) ([]challenge.Partner, error) {
	list, err := b.Challenges.PartnerStandings(ctx, c.ID)
	if err != nil {
		return nil, err
	}
	var out []challenge.Partner
	for _, s := range list {
		if b.notBlocked(ctx, c.UserID, s.UserID) == nil {
			out = append(out, s.Place(b.now()))
		}
	}
	return out, nil
}

// tellPartners notifies the partners that c's owner missed yesterday, once a
// day. It runs with the reminders, so only owners who keep them on are told of.
func (b *Blog) tellPartners(ctx context.Context, c challenge.Candidate, today string) error {
	list, err := b.Challenges.PartnerStandings(ctx, c.ChallengeID)
	if err != nil {
		return err
	}
	var errs []error
	for _, p := range list {
		if b.notBlocked(ctx, c.UserID, p.UserID) != nil {
			continue
		}
		ok, err := b.Challenges.Claim(ctx, "partner:"+itoa(c.ChallengeID)+":"+itoa(p.ID)+":"+today)
		errs = append(errs, err)
		if ok {
			// the link is the recipient's own challenge: they may not see the other
			b.notifyLogged(ctx, social.Notification{Type: social.NotifyChallengePartner, ActorID: c.UserID, ChallengeID: p.ID}, p.UserID)
		}
	}
	return errors.Join(errs...)
}

// Comments under a day

// commented loads a public challenge for reading or writing its comments.
func (b *Blog) commented(ctx context.Context, id, viewerID, day int) (challenge.Challenge, error) {
	c, err := b.Challenges.Get(ctx, id)
	switch {
	case err != nil:
		return c, err
	case !b.canSee(ctx, c, viewerID):
		return c, domain.ErrNotFound
	case c.Visibility != challenge.Public:
		return c, challenge.ErrPublicOnly
	case day < 1 || day > c.Days:
		return c, domain.Invalid("bad day")
	}
	return c, nil
}

func (b *Blog) DayComments(ctx context.Context, id, day, viewerID int) ([]challenge.DayComment, error) {
	ctx, span := tracer.Start(ctx, "Blog.DayComments")
	defer span.End()
	if _, err := b.commented(ctx, id, viewerID, day); err != nil {
		return nil, err
	}
	list, err := b.Challenges.DayComments(ctx, id, day)
	if err != nil {
		return nil, err
	}
	out := []challenge.DayComment{}
	for _, m := range list {
		if viewerID == 0 || b.notBlocked(ctx, viewerID, m.UserID) == nil {
			out = append(out, m)
		}
	}
	return out, nil
}

// DayCommentCounts maps day numbers to their comments; empty when private.
func (b *Blog) DayCommentCounts(ctx context.Context, id, viewerID int) (map[int]int, error) {
	ctx, span := tracer.Start(ctx, "Blog.DayCommentCounts")
	defer span.End()
	c, err := b.Challenges.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if !b.canSee(ctx, c, viewerID) {
		return nil, domain.ErrNotFound
	}
	if c.Visibility != challenge.Public {
		return map[int]int{}, nil
	}
	return b.Challenges.DayCommentCounts(ctx, id)
}

func (b *Blog) AddDayComment(ctx context.Context, actor user.User, id, day int, text string) (challenge.DayComment, error) {
	ctx, span := tracer.Start(ctx, "Blog.AddDayComment")
	defer span.End()
	var none challenge.DayComment
	if err := b.Authz.Can(ctx, "comment", "create", 0, 0); err != nil {
		return none, err
	}
	if err := b.requireVerified(actor); err != nil {
		return none, err
	}
	c, err := b.commented(ctx, id, actor.ID, day)
	if err != nil {
		return none, err
	}
	if text, err = comment.ValidateText(text); err != nil {
		return none, err
	}
	if err := b.notBlocked(ctx, actor.ID, c.UserID); err != nil {
		return none, err
	}
	m, err := b.Challenges.AddDayComment(ctx, challenge.DayComment{ChallengeID: id, Day: day, UserID: actor.ID, Author: actor.Username, Body: text})
	if err != nil {
		return none, err
	}
	b.notifyLogged(ctx, social.Notification{Type: social.NotifyChallengeComment, ActorID: actor.ID, ChallengeID: id, Text: itoa(day)}, c.UserID)
	return m, nil
}

// visibleDayComment is a comment on a challenge the viewer may read.
func (b *Blog) visibleDayComment(ctx context.Context, viewerID, id int) (challenge.DayComment, error) {
	m, err := b.Challenges.DayComment(ctx, id)
	if err != nil {
		return m, err
	}
	c, err := b.Challenges.Get(ctx, m.ChallengeID)
	if err == nil && !b.canSee(ctx, c, viewerID) {
		err = domain.ErrNotFound
	}
	return m, err
}

// DeleteDayComment is allowed for the author, even once the challenge turned
// private, the challenge owner and roles with comment.delete.
func (b *Blog) DeleteDayComment(ctx context.Context, actor user.User, id int) error {
	ctx, span := tracer.Start(ctx, "Blog.DeleteDayComment")
	defer span.End()
	m, err := b.Challenges.DayComment(ctx, id)
	if err != nil {
		return err
	}
	if m.UserID == actor.ID {
		return b.Challenges.DeleteDayComment(ctx, id)
	}
	c, err := b.Challenges.Get(ctx, m.ChallengeID)
	if err != nil {
		return err
	}
	// comment.delete reaches a comment even under a challenge gone private
	if actor.ID != c.UserID {
		if err := b.Authz.Can(ctx, "comment", "delete", id, m.UserID); err != nil {
			if !b.canSee(ctx, c, actor.ID) {
				return domain.ErrNotFound
			}
			return err
		}
	}
	if err := b.Challenges.DeleteDayComment(ctx, id); err != nil {
		return err
	}
	b.Audit.Record(ctx, actor.ID, "challenge_comment.delete", "challenge_comment:"+itoa(id), nil)
	return nil
}

// Weekly reviews, private to the owner: moderators cannot read them either.

func (b *Blog) WeekReviews(ctx context.Context, actor user.User, id int) ([]challenge.Review, error) {
	ctx, span := tracer.Start(ctx, "Blog.WeekReviews")
	defer span.End()
	if _, err := b.ownerOnly(ctx, actor, id); err != nil {
		return nil, err
	}
	list, err := b.Challenges.Reviews(ctx, id)
	if err == nil && list == nil {
		list = []challenge.Review{}
	}
	return list, err
}

// SaveWeekReview replaces the review of a week that has begun.
func (b *Blog) SaveWeekReview(ctx context.Context, actor user.User, id int, r challenge.Review) error {
	ctx, span := tracer.Start(ctx, "Blog.SaveWeekReview")
	defer span.End()
	c, err := b.ownerOnly(ctx, actor, id)
	if err != nil {
		return err
	}
	now := c.Progress(nil, b.now())
	last := challenge.Week(now.Today)
	if now.Ended {
		last = challenge.Week(c.Days)
	}
	if r.Week < 1 || r.Week > last {
		return domain.Invalid("this week has not begun")
	}
	if r, err = r.Normalize(); err != nil {
		return err
	}
	return b.Challenges.SaveReview(ctx, id, r)
}
