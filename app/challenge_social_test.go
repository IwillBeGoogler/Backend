package app_test

import (
	"context"
	"fmt"
	"testing"
	"time"
)

type socialChallenge struct {
	ID        int    `json:"id"`
	StartDate string `json:"start_date"`
	InCatalog bool   `json:"in_catalog"`
	CopyCount int    `json:"copy_count"`
	Skips     []struct {
		Date string `json:"date"`
		Kind string `json:"kind"`
	} `json:"skips"`
	Stats struct {
		EndDate string `json:"end_date"`
		Paused  bool   `json:"paused"`
	} `json:"stats"`
	RestLeft *int `json:"rest_left_this_month"`
	Partners []struct {
		ChallengeID int `json:"challenge_id"`
	} `json:"partners"`
}

func TestChallengeSocialAPI(t *testing.T) {
	e := start(t)
	anon := e.anon(t)
	ali := anon.register("ali")
	vali := anon.register("vali")
	gani := anon.register("gani")
	date := func(offset int) string { return time.Now().UTC().AddDate(0, 0, offset).Format(time.DateOnly) }

	var c socialChallenge
	ali.do("POST", "/api/challenges", map[string]any{"title": "Go 30", "days": 30, "timezone": "UTC"}, 201, &c)
	var priv socialChallenge
	ali.do("POST", "/api/challenges", map[string]any{"title": "secret", "days": 30, "timezone": "UTC", "visibility": "private"}, 201, &priv)
	base, hidden := fmt.Sprintf("/api/challenges/%d", c.ID), fmt.Sprintf("/api/challenges/%d", priv.ID)

	// catalog: needs a public challenge with a plan
	ali.do("PATCH", base, map[string]any{"in_catalog": true}, 400, nil)
	plan := map[string]any{"days": []map[string]any{{"day": 1, "week": "W", "topic": "T",
		"items": []map[string]any{{"kind": "task", "text": "do"}}}}}
	ali.do("PUT", base+"/plan", plan, 200, nil)
	ali.do("PATCH", base, map[string]any{"in_catalog": true}, 200, &c)
	var catalog struct {
		Items []socialChallenge `json:"items"`
	}
	anon.do("GET", "/api/challenges/catalog?q=go", nil, 200, &catalog)
	if len(catalog.Items) != 1 || !catalog.Items[0].InCatalog {
		t.Fatalf("catalog = %+v", catalog)
	}
	anon.do("GET", "/api/challenges/catalog?q=zzz", nil, 200, &catalog)
	if len(catalog.Items) != 0 {
		t.Errorf("filtered catalog = %+v", catalog)
	}

	// leaderboard
	var copied socialChallenge
	vali.do("POST", base+"/copy", map[string]any{"timezone": "UTC"}, 201, &copied)
	type place struct {
		ChallengeID int    `json:"challenge_id"`
		Author      string `json:"author"`
		DaysDone    int    `json:"days_done"`
	}
	var board []place
	anon.do("GET", base+"/copies", nil, 200, &board)
	if len(board) != 2 {
		t.Errorf("leaderboard = %+v", board)
	}
	ali.do("GET", hidden+"/copies", nil, 200, &board)
	if len(board) != 0 {
		t.Errorf("private leaderboard = %+v", board)
	}
	anon.do("GET", hidden+"/copies", nil, 404, nil)
	anon.do("GET", "/api/users/ali/challenge-badges", nil, 200, &[]any{})
	anon.do("GET", "/api/users/nobody/challenge-badges", nil, 404, nil)

	// invites and partners
	type link struct {
		Token string `json:"token"`
	}
	var group, pair link
	anon.do("POST", hidden+"/invites", map[string]any{}, 401, nil)
	vali.do("POST", base+"/invites", map[string]any{}, 403, nil)
	vali.do("POST", hidden+"/invites", map[string]any{}, 404, nil)
	ali.do("POST", hidden+"/invites", map[string]any{}, 201, &group)
	ali.do("POST", base+"/invites", map[string]any{"partner": true}, 201, &pair)
	anon.do("POST", "/api/challenge-invites/preview", map[string]any{"token": group.Token}, 200, nil)
	anon.do("POST", "/api/challenge-invites/preview", map[string]any{"token": "wrong"}, 404, nil)
	ali.do("POST", "/api/challenge-invites/accept", map[string]any{"token": group.Token, "timezone": "UTC"}, 400, nil)
	gani.do("POST", "/api/challenge-invites/accept", map[string]any{"token": group.Token, "timezone": "bad"}, 400, nil)
	gani.do("POST", "/api/challenge-invites/accept", map[string]any{"token": group.Token, "timezone": "UTC"}, 201, nil)
	ali.do("DELETE", hidden+"/invites", nil, 204, nil)
	vali.do("POST", "/api/challenge-invites/accept", map[string]any{"token": group.Token, "timezone": "UTC"}, 404, nil)
	var mate socialChallenge
	gani.do("POST", "/api/challenge-invites/accept", map[string]any{"token": pair.Token, "timezone": "UTC"}, 201, &mate)
	vali.do("POST", "/api/challenge-invites/accept", map[string]any{"token": pair.Token, "timezone": "UTC"}, 404, nil)
	var got socialChallenge
	ali.do("GET", base, nil, 200, &got)
	if len(got.Partners) != 1 || got.Partners[0].ChallengeID != mate.ID || got.CopyCount != 2 {
		t.Fatalf("partners = %+v", got)
	}
	got = socialChallenge{}
	anon.do("GET", base, nil, 200, &got)
	if got.Partners != nil || got.RestLeft != nil {
		t.Errorf("owner fields leaked: %+v", got)
	}
	gani.do("DELETE", fmt.Sprintf("/api/challenges/%d/partners/%d", mate.ID, c.ID), nil, 204, nil)
	got = socialChallenge{}
	ali.do("GET", base, nil, 200, &got)
	if len(got.Partners) != 0 {
		t.Errorf("after unpair: %+v", got.Partners)
	}

	// comments
	comments := base + "/days/1/comments"
	var m struct {
		ID int `json:"id"`
	}
	anon.do("POST", comments, map[string]any{"body": "hi"}, 401, nil)
	vali.do("POST", comments, map[string]any{"body": " "}, 400, nil)
	vali.do("POST", base+"/days/99/comments", map[string]any{"body": "hi"}, 400, nil)
	vali.do("POST", hidden+"/days/1/comments", map[string]any{"body": "hi"}, 404, nil)
	ali.do("POST", hidden+"/days/1/comments", map[string]any{"body": "hi"}, 400, nil)
	vali.do("POST", comments, map[string]any{"body": "hi"}, 201, &m)
	var list []struct {
		Author string `json:"author"`
	}
	anon.do("GET", comments, nil, 200, &list)
	counts := map[string]int{}
	anon.do("GET", base+"/comment-counts", nil, 200, &counts)
	if len(list) != 1 || list[0].Author != "vali" || counts["1"] != 1 {
		t.Errorf("comments = %+v %v", list, counts)
	}
	ali.do("GET", hidden+"/comment-counts", nil, 200, nil)
	anon.do("GET", hidden+"/comment-counts", nil, 404, nil)
	report := map[string]any{"target_type": "challenge_comment", "target_id": m.ID, "reason": "spam"}
	vali.do("POST", "/api/reports", report, 400, nil)
	gani.do("POST", "/api/reports", report, 201, nil)
	gani.do("DELETE", fmt.Sprintf("/api/challenge-comments/%d", m.ID), nil, 403, nil)
	// the author may delete even once the challenge is private
	var own struct {
		ID int `json:"id"`
	}
	vali.do("POST", comments, map[string]any{"body": "mine"}, 201, &own)
	ali.do("PATCH", base, map[string]any{"visibility": "private"}, 200, nil)
	gani.do("DELETE", fmt.Sprintf("/api/challenge-comments/%d", own.ID), nil, 404, nil)
	vali.do("DELETE", fmt.Sprintf("/api/challenge-comments/%d", own.ID), nil, 204, nil)
	ali.do("PATCH", base, map[string]any{"visibility": "public"}, 200, nil)
	ali.do("DELETE", fmt.Sprintf("/api/challenge-comments/%d", m.ID), nil, 204, nil)
	ali.do("DELETE", fmt.Sprintf("/api/challenge-comments/%d", m.ID), nil, 404, nil)

	// weekly review is the owner's alone
	review := map[string]any{"answers": []string{"a", "b", "c", "d", "5"}}
	anon.do("GET", base+"/reviews", nil, 401, nil)
	vali.do("GET", base+"/reviews", nil, 403, nil)
	ali.do("PUT", base+"/weeks/2/review", review, 400, nil)
	ali.do("PUT", base+"/weeks/1/review", map[string]any{"answers": []string{"a"}}, 400, nil)
	vali.do("PUT", base+"/weeks/1/review", review, 403, nil)
	ali.do("PUT", base+"/weeks/1/review", review, 204, nil)
	var reviews []struct {
		Week    int      `json:"week"`
		Answers []string `json:"answers"`
	}
	ali.do("GET", base+"/reviews", nil, 200, &reviews)
	if len(reviews) != 1 || reviews[0].Answers[4] != "5" {
		t.Errorf("reviews = %+v", reviews)
	}
	ali.do("PUT", base+"/weeks/1/review", map[string]any{"answers": make([]string, 5)}, 204, nil)
	ali.do("GET", base+"/reviews", nil, 200, &reviews)
	if len(reviews) != 0 {
		t.Errorf("after clearing: %+v", reviews)
	}

	// rest days and pause
	rest := func(d string) map[string]any { return map[string]any{"date": d} }
	vali.do("POST", base+"/rest", rest(date(1)), 403, nil)
	ali.do("POST", base+"/rest", rest(date(-1)), 400, nil)
	ali.do("POST", base+"/rest", rest(date(0)), 204, nil)
	ali.do("DELETE", base+"/rest/"+date(0), nil, 400, nil)
	ali.do("DELETE", base+"/rest/"+date(5), nil, 404, nil)
	ali.do("DELETE", base+"/rest/nope", nil, 400, nil)
	ali.do("POST", base+"/rest", rest(date(5)), 204, nil)
	ali.do("DELETE", base+"/rest/"+date(5), nil, 204, nil)
	ali.do("POST", base+"/pause", map[string]any{"start_date": date(1), "days": 20}, 400, nil)
	ali.do("POST", base+"/pause", map[string]any{"start_date": date(0), "days": 3}, 204, nil)
	ali.do("POST", base+"/pause", map[string]any{"start_date": date(9), "days": 1}, 400, nil)
	got = socialChallenge{}
	ali.do("GET", base, nil, 200, &got)
	if len(got.Skips) != 3 || got.Skips[0].Kind != "pause" || !got.Stats.Paused || got.Stats.EndDate != date(32) || got.RestLeft == nil {
		t.Errorf("paused = %+v", got)
	}
	// moving an unstarted record clears the skips
	got = socialChallenge{}
	ali.do("PATCH", base, map[string]any{"start_date": date(2)}, 200, &got)
	if len(got.Skips) != 0 {
		t.Errorf("after reschedule: %+v", got.Skips)
	}
	ali.do("PATCH", base, map[string]any{"visibility": "private"}, 200, &got)
	if got.InCatalog {
		t.Error("private challenge left in the catalog")
	}
	must(t, e.app.Blog.ChallengeReminders(context.Background()))
}
