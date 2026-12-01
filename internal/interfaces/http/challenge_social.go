package http

import (
	"net/http"
	"strconv"
	"time"

	"github.com/IWillBeGoogler/iwillbegoogler-monolith-go/internal/domain/challenge"
)

const inviteNotFound = "invite is not valid anymore"

// pathNumber reads a positive number from the path.
func pathNumber(w http.ResponseWriter, r *http.Request, name string) (int, bool) {
	n, err := strconv.Atoi(r.PathValue(name))
	if err != nil || n <= 0 {
		writeError(w, r, http.StatusBadRequest, "bad "+name)
		return 0, false
	}
	return n, true
}

// challengeCatalog lists the public challenges with a plan offered for
// copying, newest start first.
//
// ?q= filters by title; ?cursor= and ?limit= page the list.
// Auth: none.
//
// spector:tags challenges
func (h *Handler) challengeCatalog(w http.ResponseWriter, r *http.Request) {
	page, err := h.Blog.ChallengeCatalog(r.Context(), r.URL.Query().Get("q"), paging(r))
	respond(w, r, http.StatusOK, page, err, "")
}

// challengeCopies ranks a public challenge and its public copies, at most 50.
//
// Auth: optional.
//
// spector:tags challenges
func (h *Handler) challengeCopies(w http.ResponseWriter, r *http.Request) {
	if id, ok := pathID(w, r); ok {
		list, err := h.Blog.ChallengeCopies(r.Context(), id, h.viewerID(r))
		respond(w, r, http.StatusOK, list, err, challengeNotFound)
	}
}

// addRestDay takes a rest day today or later, at most 2 per month.
//
// Auth: challenge owner.
//
// spector:tags challenges
func (h *Handler) addRestDay(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireUser(w, r)
	if !ok {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		Date string `json:"date"`
	}
	if decode(w, r, &in) {
		noContent(w, r, h.Blog.AddRestDay(r.Context(), actor, id, in.Date), challengeNotFound)
	}
}

// removeRestDay cancels a future rest day.
//
// Auth: challenge owner.
//
// spector:tags challenges
func (h *Handler) removeRestDay(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireUser(w, r)
	if !ok {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	date := r.PathValue("date")
	if _, err := time.Parse(time.DateOnly, date); err != nil {
		writeError(w, r, http.StatusBadRequest, "bad date")
		return
	}
	noContent(w, r, h.Blog.RemoveRestDay(r.Context(), actor, id, date), "rest day not found")
}

// pauseChallenge pauses a running challenge once, for 1-14 days from
// start_date; it ends that much later.
//
// Auth: challenge owner.
//
// spector:tags challenges
func (h *Handler) pauseChallenge(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireUser(w, r)
	if !ok {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		StartDate string `json:"start_date"`
		Days      int    `json:"days"`
	}
	if decode(w, r, &in) {
		noContent(w, r, h.Blog.PauseChallenge(r.Context(), actor, id, in.StartDate, in.Days), challengeNotFound)
	}
}

// createChallengeInvite makes a 14-day invite link; partner=true makes a
// single-use accountability partner link. The token is returned only here.
//
// Auth: challenge owner.
//
// spector:tags challenges
func (h *Handler) createChallengeInvite(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireUser(w, r)
	if !ok || !h.allow(w, r, "challenge-invite", 10, time.Hour) {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		Partner bool `json:"partner"`
	}
	if decode(w, r, &in) {
		link, err := h.Blog.InviteToChallenge(r.Context(), actor, id, in.Partner)
		respond(w, r, http.StatusCreated, link, err, challengeNotFound)
	}
}

// revokeChallengeInvites stops all invite links of a challenge.
//
// Auth: challenge owner.
//
// spector:tags challenges
func (h *Handler) revokeChallengeInvites(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireUser(w, r)
	if !ok {
		return
	}
	if id, ok := pathID(w, r); ok {
		noContent(w, r, h.Blog.RevokeChallengeInvites(r.Context(), actor, id), challengeNotFound)
	}
}

// getChallengeInvite previews a usable invite link.
//
// The token travels in the body so that it reaches no log or cache.
// Auth: none; holding the token is the permission.
//
// spector:tags challenges
func (h *Handler) getChallengeInvite(w http.ResponseWriter, r *http.Request) {
	if !h.allow(w, r, "challenge-invite-read", 30, time.Minute) {
		return
	}
	var in struct {
		Token string `json:"token"`
	}
	if decode(w, r, &in) {
		p, err := h.Blog.ChallengeInvite(r.Context(), in.Token)
		respond(w, r, http.StatusOK, p, err, inviteNotFound)
	}
}

// acceptChallengeInvite copies the invited challenge for the caller.
//
// Auth: post.create.
//
// spector:tags challenges
func (h *Handler) acceptChallengeInvite(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireUser(w, r)
	if !ok || !h.allow(w, r, "challenge-invite-accept", 10, time.Minute) {
		return
	}
	var in struct {
		Token string `json:"token"`
		challenge.CopyInput
	}
	if decode(w, r, &in) {
		c, err := h.Blog.AcceptChallengeInvite(r.Context(), actor, in.Token, in.CopyInput)
		respond(w, r, http.StatusCreated, c, err, inviteNotFound)
	}
}

// removeChallengePartner ends a partnership.
//
// Auth: challenge owner.
//
// spector:tags challenges
func (h *Handler) removeChallengePartner(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireUser(w, r)
	if !ok {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if partner, ok := pathNumber(w, r, "partnerId"); ok {
		noContent(w, r, h.Blog.RemoveChallengePartner(r.Context(), actor, id, partner), challengeNotFound)
	}
}

// challengeCommentCounts maps day numbers to comment counts.
//
// Auth: optional.
//
// spector:tags challenges
func (h *Handler) challengeCommentCounts(w http.ResponseWriter, r *http.Request) {
	if id, ok := pathID(w, r); ok {
		counts, err := h.Blog.DayCommentCounts(r.Context(), id, h.viewerID(r))
		respond(w, r, http.StatusOK, counts, err, challengeNotFound)
	}
}

// listDayComments lists the comments under a day of a public challenge,
// oldest first, at most 200.
//
// Auth: optional.
//
// spector:tags challenges
func (h *Handler) listDayComments(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if day, ok := pathNumber(w, r, "day"); ok {
		list, err := h.Blog.DayComments(r.Context(), id, day, h.viewerID(r))
		respond(w, r, http.StatusOK, list, err, challengeNotFound)
	}
}

// addDayComment comments under a day of a public challenge.
//
// Auth: comment.create.
//
// spector:tags challenges
func (h *Handler) addDayComment(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireUser(w, r)
	if !ok || !h.allow(w, r, "challenge-comment", 10, time.Minute) {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	day, ok := pathNumber(w, r, "day")
	if !ok {
		return
	}
	var in struct {
		Body string `json:"body"`
	}
	if decode(w, r, &in) {
		c, err := h.Blog.AddDayComment(r.Context(), actor, id, day, in.Body)
		respond(w, r, http.StatusCreated, c, err, challengeNotFound)
	}
}

// deleteDayComment deletes a day comment.
//
// Auth: its author, the challenge owner or comment.delete.
//
// spector:tags challenges
func (h *Handler) deleteDayComment(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireUser(w, r)
	if !ok {
		return
	}
	if id, ok := pathID(w, r); ok {
		noContent(w, r, h.Blog.DeleteDayComment(r.Context(), actor, id), "comment not found")
	}
}

// listWeekReviews lists the owner's private weekly reviews.
//
// Auth: challenge owner.
//
// spector:tags challenges
func (h *Handler) listWeekReviews(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireUser(w, r)
	if !ok {
		return
	}
	if id, ok := pathID(w, r); ok {
		list, err := h.Blog.WeekReviews(r.Context(), actor, id)
		respond(w, r, http.StatusOK, list, err, challengeNotFound)
	}
}

// putWeekReview replaces one week's 5 answers; all empty removes the review.
//
// Auth: challenge owner.
//
// spector:tags challenges
func (h *Handler) putWeekReview(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireUser(w, r)
	if !ok {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	week, ok := pathNumber(w, r, "week")
	if !ok {
		return
	}
	var in challenge.Review
	if decode(w, r, &in) {
		in.Week = week
		noContent(w, r, h.Blog.SaveWeekReview(r.Context(), actor, id, in), challengeNotFound)
	}
}

// challengeBadges lists the streak badges earned in a user's public
// challenges.
//
// Auth: none.
//
// spector:tags challenges
func (h *Handler) challengeBadges(w http.ResponseWriter, r *http.Request) {
	list, err := h.Blog.ChallengeBadges(r.Context(), r.PathValue("username"))
	respond(w, r, http.StatusOK, list, err, "user not found")
}
