package app_test

import (
	"fmt"
	"slices"
	"testing"
)

type planView struct {
	Days []struct {
		Day   int `json:"day"`
		Items []struct {
			Key string `json:"key"`
		} `json:"items"`
	} `json:"days"`
	OwnerChecks map[string][]string `json:"owner_checks"`
	MyChecks    map[string][]string `json:"my_checks"`
}

func TestChallengePlanAPI(t *testing.T) {
	e := start(t)
	anon := e.anon(t)
	ali := anon.register("ali")
	vali := anon.register("vali")

	create := func(visibility string) string {
		var c challengeView
		ali.do("POST", "/api/challenges", map[string]any{"title": visibility, "days": 100, "visibility": visibility, "timezone": "UTC"}, 201, &c)
		return fmt.Sprintf("/api/challenges/%d", c.ID)
	}
	pub, priv := create("public"), create("private")
	day := func(n int, text, link string) map[string]any {
		return map[string]any{"day": n, "week": "Week 1", "topic": "Topic", "items": []map[string]any{
			{"kind": "resource", "text": text, "url": link},
		}}
	}
	plan := func(days ...map[string]any) map[string]any { return map[string]any{"days": days} }
	first := plan(day(1, "one", "https://example.com/1"), day(2, "two", "https://example.com/2"))

	var got planView
	anon.do("GET", pub+"/plan", nil, 200, &got)
	if len(got.Days) != 0 {
		t.Fatalf("new plan = %+v", got)
	}
	anon.do("PUT", pub+"/plan", first, 401, nil)
	vali.do("PUT", pub+"/plan", first, 403, nil)
	ali.do("PUT", pub+"/plan", plan(day(101, "x", "https://example.com/x")), 400, nil)
	ali.do("PUT", pub+"/plan", plan(day(1, "x", "http://example.com/x")), 400, nil)
	ali.do("PUT", pub+"/plan", first, 200, &got)
	if len(got.Days) != 2 || len(got.Days[0].Items[0].Key) != 12 {
		t.Fatalf("saved plan = %+v", got)
	}
	k1, k2 := got.Days[0].Items[0].Key, got.Days[1].Items[0].Key
	tick := func(base string, n int, key string) string { return fmt.Sprintf("%s/plan/%d/items/%s", base, n, key) }

	vali.do("PUT", tick(pub, 1, k1), nil, 204, nil)
	vali.do("PUT", tick(pub, 1, k1), nil, 204, nil)
	vali.do("PUT", tick(pub, 2, k2), nil, 204, nil)
	got = planView{}
	vali.do("GET", pub+"/plan", nil, 200, &got)
	if !slices.Equal(got.MyChecks["1"], []string{k1}) || len(got.OwnerChecks) != 0 {
		t.Errorf("follower ticks = %+v", got)
	}
	ali.do("PUT", tick(pub, 1, k1), nil, 204, nil)
	got = planView{}
	anon.do("GET", pub+"/plan", nil, 200, &got)
	if !slices.Equal(got.OwnerChecks["1"], []string{k1}) || len(got.MyChecks) != 0 {
		t.Errorf("anonymous view = %+v", got)
	}

	anon.do("PUT", tick(pub, 1, k1), nil, 401, nil)
	vali.do("PUT", tick(pub, 1, "0123456789ab"), nil, 404, nil)
	vali.do("PUT", tick(pub, 1, "xyz"), nil, 400, nil)
	vali.do("PUT", tick(pub, 0, k1), nil, 400, nil)

	// new text on the same link keeps the tick; a new link drops it
	ali.do("PUT", pub+"/plan", plan(day(1, "renamed", "https://example.com/1"), day(2, "two", "https://example.com/new")), 200, nil)
	got = planView{}
	vali.do("GET", pub+"/plan", nil, 200, &got)
	if !slices.Equal(got.MyChecks["1"], []string{k1}) || len(got.MyChecks["2"]) != 0 {
		t.Errorf("ticks after re-upload = %+v", got.MyChecks)
	}
	vali.do("DELETE", tick(pub, 1, k1), nil, 204, nil)
	vali.do("DELETE", tick(pub, 1, k1), nil, 204, nil)

	type progress struct {
		DaysDone int      `json:"days_done"`
		Checked  []string `json:"checked"`
		Copies   int      `json:"copies"`
		Stats    struct {
			DaysDone      int `json:"days_done"`
			CurrentStreak int `json:"current_streak"`
		} `json:"stats"`
		CopiedFrom *struct {
			Author string `json:"author"`
		} `json:"copied_from"`
	}
	read := func(path string) progress {
		var p progress
		anon.do("GET", path, nil, 200, &p)
		return p
	}
	// the owner ticked the whole of today's day; a follower's ticks never count
	if p := read(pub); p.Stats.DaysDone != 1 || p.Stats.CurrentStreak != 1 || p.DaysDone != 1 || len(p.Checked) != 1 {
		t.Errorf("after the owner's full day: %+v", p)
	}
	ali.do("GET", pub+"/plan", nil, 200, &got)
	today := got.Days[0].Items[0].Key
	ali.do("DELETE", tick(pub, 1, today), nil, 204, nil)
	if p := read(pub); p.Stats.DaysDone != 0 || len(p.Checked) != 0 {
		t.Errorf("after unticking: %+v", p)
	}
	ali.do("PUT", tick(pub, 2, got.Days[1].Items[0].Key), nil, 204, nil)
	if p := read(pub); p.Stats.DaysDone != 0 {
		t.Errorf("a day that is not today counted: %+v", p)
	}
	ali.do("PUT", tick(pub, 1, today), nil, 204, nil)

	anon.do("POST", pub+"/copy", map[string]any{"timezone": "UTC"}, 401, nil)
	vali.do("POST", priv+"/copy", map[string]any{"timezone": "UTC"}, 404, nil)
	ali.do("POST", priv+"/copy", map[string]any{"timezone": "UTC"}, 400, nil)
	vali.do("POST", pub+"/copy", map[string]any{"timezone": "Nowhere/City"}, 400, nil)
	var c challengeView
	vali.do("POST", pub+"/copy", map[string]any{"timezone": "UTC"}, 201, &c)
	cp := fmt.Sprintf("/api/challenges/%d", c.ID)
	got = planView{}
	vali.do("GET", cp+"/plan", nil, 200, &got)
	if len(got.Days) != 2 || len(got.OwnerChecks) != 0 {
		t.Errorf("copied plan = %+v", got)
	}
	if p := read(cp); p.CopiedFrom == nil || p.CopiedFrom.Author != "ali" || p.Stats.DaysDone != 0 {
		t.Errorf("copy = %+v", p)
	}
	if p := read(pub); p.Copies != 1 || p.Stats.DaysDone != 1 {
		t.Errorf("source after copy = %+v", p)
	}

	ali.do("PUT", priv+"/plan", first, 200, nil)
	anon.do("GET", priv+"/plan", nil, 404, nil)
	vali.do("GET", priv+"/plan", nil, 404, nil)
	vali.do("PUT", priv+"/plan", first, 404, nil)
	vali.do("PUT", tick(priv, 1, k1), nil, 404, nil)
}
