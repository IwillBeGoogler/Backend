package challenge

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

// dates lists the n days from 2026-03-01 + from.
func dates(from, n int) []string {
	var out []string
	for i := range n {
		out = append(out, time.Date(2026, 3, 1+from+i, 0, 0, 0, 0, time.UTC).Format(dateLayout))
	}
	return out
}

func TestComputeSkips(t *testing.T) {
	const start = "2026-03-01"
	rest := []Skip{{Date: "2026-03-03", Kind: SkipRest}}
	s := ComputeSkips(start, 10, []string{"2026-03-01", "2026-03-02", "2026-03-04"}, rest, "2026-03-04")
	if s.CurrentStreak != 3 || s.BestStreak != 3 || s.DaysDone != 3 || s.Today != 4 || s.EndDate != "2026-03-10" {
		t.Errorf("rest bridges: %+v", s)
	}
	pause := []Skip{{Date: "2026-03-02", Kind: SkipPause}, {Date: "2026-03-03", Kind: SkipPause}}
	s = ComputeSkips(start, 10, []string{"2026-03-01", "2026-03-02"}, pause, "2026-03-03")
	if !s.Paused || s.Today != 1 || s.DaysDone != 1 || s.CurrentStreak != 1 || s.EndDate != "2026-03-12" || s.Ended {
		t.Errorf("during pause: %+v", s)
	}
	s = ComputeSkips(start, 10, []string{"2026-03-01", "2026-03-04"}, pause, "2026-03-04")
	if s.Paused || s.Today != 2 || s.CurrentStreak != 2 {
		t.Errorf("after pause: %+v", s)
	}
	// 14 done days hold two freezes; two misses use them, a third breaks
	done := dates(0, 14)
	s = ComputeSkips(start, 30, done, nil, "2026-03-17")
	if s.CurrentStreak != 14 || s.Freezes != 0 || !slices.Equal(s.Frozen, dates(14, 2)) {
		t.Errorf("two freezes: %+v", s)
	}
	s = ComputeSkips(start, 30, done, nil, "2026-03-18")
	if s.CurrentStreak != 0 || s.BestStreak != 14 {
		t.Errorf("third miss: %+v", s)
	}
	if s = ComputeSkips(start, 30, dates(0, 28), nil, "2026-03-28"); s.Freezes != MaxFreezes {
		t.Errorf("cap: %+v", s)
	}
}

func TestRestAndPauseRules(t *testing.T) {
	now := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	c := Challenge{StartDate: "2026-03-01", Days: 40, Timezone: "UTC"}
	if s, err := NewRest(c, "2026-03-10", nil, now); err != nil || s.Kind != SkipRest {
		t.Errorf("rest today: %v %v", s, err)
	}
	for _, d := range []string{"x", "2026-03-09", "2026-05-01", "2026-03-12"} {
		if _, err := NewRest(c, d, []string{"2026-03-12"}, now); !errors.Is(err, ErrRestDate) {
			t.Errorf("rest %q: %v", d, err)
		}
	}
	c.Skips = []Skip{{Date: "2026-03-20", Kind: SkipRest}, {Date: "2026-03-21", Kind: SkipRest}}
	if _, err := NewRest(c, "2026-03-22", nil, now); !errors.Is(err, ErrRestLimit) {
		t.Errorf("limit: %v", err)
	}
	if _, err := NewRest(c, "2026-04-01", nil, now); err != nil {
		t.Errorf("next month: %v", err)
	}
	if RestLeft(c.Skips, "") != 0 || RestLeft(append(c.Skips, c.Skips[0]), "2026-03-01") != 0 {
		t.Error("rest left")
	}
	got, err := NewPause(c, "2026-03-11", 3, nil, now)
	if err != nil || len(got) != 3 || got[2].Date != "2026-03-13" {
		t.Errorf("pause: %v %v", got, err)
	}
	for name, tc := range map[string]struct {
		start string
		n     int
		done  []string
		want  error
	}{
		"long":  {"2026-03-11", 15, nil, ErrPauseLength},
		"zero":  {"2026-03-11", 0, nil, ErrPauseLength},
		"past":  {"2026-03-09", 1, nil, ErrPauseDate},
		"bad":   {"x", 1, nil, ErrPauseDate},
		"after": {"2026-06-01", 1, nil, ErrPauseDate},
		"done":  {"2026-03-10", 2, []string{"2026-03-11"}, ErrPauseDate},
	} {
		if _, err := NewPause(c, tc.start, tc.n, tc.done, now); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	c.Skips = got
	if _, err := NewPause(c, "2026-03-20", 1, nil, now); !errors.Is(err, ErrPaused) {
		t.Errorf("twice: %v", err)
	}
}

func TestNudgeSkips(t *testing.T) {
	skip := []Skip{{Date: "2026-03-02"}, {Date: "2026-03-03"}}
	if k := NudgeKind("2026-03-02", "2026-03-01", nil, skip...); k != "" {
		t.Errorf("on a skipped day: %q", k)
	}
	if k := NudgeKind("2026-03-05", "2026-03-01", []string{"2026-03-01"}, skip...); k != NudgeBroken {
		t.Errorf("one real miss: %q", k)
	}
}

func TestCandidateKind(t *testing.T) {
	c := Candidate{StartDate: "2026-03-01", Done: dates(0, 7)}
	if c.MissedYesterday("2026-03-09") || c.Kind("2026-03-09") != NudgeEvening {
		t.Error("a frozen day counted as missed")
	}
	c.Done = dates(0, 2)
	if !c.MissedYesterday("2026-03-04") || c.Kind("2026-03-04") != NudgeBroken {
		t.Error("miss not seen")
	}
	c.Skips = []Skip{{Date: "2026-03-03", Kind: SkipRest}}
	if c.MissedYesterday("2026-03-04") || c.MissedYesterday("x") || c.MissedYesterday("2026-03-01") {
		t.Error("skipped, bad or first day counted as missed")
	}
}

func TestSocial(t *testing.T) {
	if _, err := (Review{Answers: []string{"a"}}).Normalize(); err == nil {
		t.Error("short review")
	}
	if _, err := (Review{Answers: []string{strings.Repeat("a", 1001), "", "", "", ""}}).Normalize(); err == nil {
		t.Error("long answer")
	}
	r, err := (Review{Answers: []string{" a ", "", "", "", ""}}).Normalize()
	if err != nil || r.Answers[0] != "a" || r.Empty() || !(Review{Answers: make([]string, 5)}).Empty() {
		t.Errorf("review %+v %v", r, err)
	}
	if Week(1) != 1 || Week(7) != 1 || Week(8) != 2 {
		t.Error("week")
	}
	a, b := NewInviteToken(), NewInviteToken()
	if a == b || len(a) != 22 || len(HashToken(a)) != 32 {
		t.Error("token")
	}
	now := time.Date(2026, 3, 8, 12, 0, 0, 0, time.UTC)
	list := []Standing{
		{Challenge: Challenge{ID: 1, Title: "a", StartDate: "2026-03-01", Days: 30, Timezone: "UTC"}, Done: dates(0, 2)},
		{Challenge: Challenge{ID: 2, Title: "b", StartDate: "2026-03-01", Days: 30, Timezone: "UTC"}, Done: dates(0, 8)},
	}
	if got := Badges(list, now); !slices.Equal(got, []Badge{{Threshold: 7, ChallengeID: 2, Title: "b"}}) {
		t.Errorf("badges %+v", got)
	}
	ranked := Rank([]Place{list[0].Place(now), list[1].Place(now), {ChallengeID: 3, DaysDone: 8, CurrentStreak: 99}})
	if ranked[0].ChallengeID != 3 || ranked[2].ChallengeID != 1 {
		t.Errorf("rank %+v", ranked)
	}
}
