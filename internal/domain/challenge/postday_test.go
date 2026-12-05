package challenge

import (
	"errors"
	"testing"
	"time"
)

func TestCheckPostDay(t *testing.T) {
	now := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	c := Challenge{StartDate: "2026-03-01", Days: 30, Timezone: "UTC",
		Skips: []Skip{{Date: "2026-03-05", Kind: SkipPause}}}
	for _, d := range []string{"", "2026-03-01", "2026-03-04", "2026-03-10"} {
		if err := CheckPostDay(c, d, now); err != nil {
			t.Errorf("%q: %v", d, err)
		}
	}
	for _, d := range []string{"x", "2026-02-28", "2026-03-05", "2026-03-11"} {
		if err := CheckPostDay(c, d, now); !errors.Is(err, ErrPostDay) {
			t.Errorf("%q: %v", d, err)
		}
	}
}

func TestDayIsLate(t *testing.T) {
	if (Day{Date: "2026-03-04", PublishedOn: "2026-03-04"}).IsLate() {
		t.Error("same day is on time")
	}
	if !(Day{Date: "2026-03-04", PublishedOn: "2026-03-06"}).IsLate() {
		t.Error("published after the day is late")
	}
}
