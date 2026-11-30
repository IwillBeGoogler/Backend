package challenge

import (
	"strings"
	"testing"
)

func TestPlanNormalize(t *testing.T) {
	item := PlanItem{Kind: KindResource, Text: "Read", URL: "https://example.com/a"}
	day := func(n int, items ...PlanItem) PlanDay { return PlanDay{Day: n, Topic: "Topic", Items: items} }

	var full []PlanDay
	for n := 100; n >= 1; n-- {
		full = append(full, day(n, item, PlanItem{Kind: KindTask, Text: " Do it "}))
	}
	got, err := PlanInput{Days: full}.Normalize(100)
	if err != nil {
		t.Fatal(err)
	}
	first := got.Days[0]
	if first.Day != 1 || first.Items[1].Text != "Do it" || !ValidKey(first.Items[0].Key) {
		t.Errorf("first day = %+v", first)
	}
	if _, err := (PlanInput{}).Normalize(100); err != nil {
		t.Errorf("empty plan: %v", err)
	}

	many := make([]PlanItem, MaxPlanItems+1)
	for i := range many {
		many[i] = PlanItem{Kind: KindTask, Text: strings.Repeat("x", i+1)}
	}
	bad := map[string][]PlanDay{
		"day zero":       {day(0, item)},
		"past the end":   {day(101, item)},
		"duplicate day":  {day(1, item), day(1, item)},
		"empty topic":    {{Day: 1, Topic: " ", Items: []PlanItem{item}}},
		"long topic":     {{Day: 1, Topic: strings.Repeat("x", 121), Items: []PlanItem{item}}},
		"long week":      {{Day: 1, Week: strings.Repeat("x", 121), Topic: "t", Items: []PlanItem{item}}},
		"no items":       {day(1)},
		"too many items": {day(1, many...)},
		"bad kind":       {day(1, PlanItem{Kind: "quiz", Text: "t"})},
		"empty text":     {day(1, PlanItem{Kind: KindTask, Text: " "})},
		"long text":      {day(1, PlanItem{Kind: KindTask, Text: strings.Repeat("x", 501)})},
		"http link":      {day(1, PlanItem{Kind: KindVideo, Text: "t", URL: "http://example.com"})},
		"script link":    {day(1, PlanItem{Kind: KindVideo, Text: "t", URL: "javascript:alert(1)"})},
		"duplicate item": {day(1, item, item)},
	}
	for name, days := range bad {
		if _, err := (PlanInput{Days: days}).Normalize(100); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestItemKey(t *testing.T) {
	if ItemKey(KindVideo, "a", "https://x.y") != ItemKey(KindVideo, "b", "https://x.y") {
		t.Error("a linked item's key must follow the link")
	}
	if ItemKey(KindTask, "a", "") == ItemKey(KindTask, "b", "") {
		t.Error("a task's key must follow its text")
	}
	if ValidKey("abc") || ValidKey("ABCDEF012345") || !ValidKey("0123456789ab") {
		t.Error("ValidKey")
	}
}
