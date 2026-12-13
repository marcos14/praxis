package core

import (
	"testing"
	"time"
)

// The working days: Monday to Friday in the zone of the installation; a weekend does not count.
func TestWorkDays(t *testing.T) {
	loc, err := LoadZone("America/Sao_Paulo")
	if err != nil {
		t.Skip("zone database unavailable:", err)
	}
	prev := Zone()
	SetZone(loc)
	defer SetZone(prev)
	at := func(day, hour int) time.Time { return time.Date(2026, 12, day, hour, 0, 0, 0, loc) } // 7 dec 2026 is a Monday
	cases := []struct {
		from time.Time
		days float64
		want time.Time
	}{
		{at(7, 10), 1, at(8, 10)},   // Monday -> Tuesday
		{at(11, 15), 1, at(14, 15)}, // Friday -> Monday
		{at(12, 9), 1, at(15, 0)},   // Saturday counts from Monday 00:00
		{at(13, 23), 2, at(16, 0)},  // Sunday -> Monday 00:00 + 2 days
		{at(9, 10), 1.5, at(10, 22)},
		{at(10, 10), 5, at(17, 10)}, // a whole week
	}
	for _, c := range cases {
		if got := AddWorkDays(c.from, c.days); !got.Equal(c.want) {
			t.Fatalf("%s + %v: %s, want %s", c.from, c.days, InZone(got), c.want)
		}
	}
	// The moments of a deadline of 3 working days from a Thursday 10:00: half on Friday 22:00, the day
	// before on Monday 10:00 and the end on Tuesday 10:00.
	half, before, due := DeadlineMoments(at(10, 10), 3)
	if !half.Equal(at(11, 22)) || !before.Equal(at(14, 10)) || !due.Equal(at(15, 10)) {
		t.Fatal(InZone(half), InZone(before), InZone(due))
	}
	// One or two days: the notice of the day before would not come after the one at half.
	if _, before, _ = DeadlineMoments(at(7, 10), 2); !before.IsZero() {
		t.Fatal("two days: one notice", before)
	}
	if _, before, _ = DeadlineMoments(at(7, 10), 1); !before.IsZero() {
		t.Fatal("one day: one notice", before)
	}
	w := NewWaitDeadline("d1", "p1", 7, 3, at(10, 10))
	if w.NextAt != w.HalfAt || w.Status != DeadlineActive {
		t.Fatalf("%+v", w)
	}
	w.HalfSent = true
	w.Next()
	if w.NextAt != w.BeforeAt {
		t.Fatalf("%+v", w)
	}
	w.BeforeSent = true
	w.Next()
	if w.NextAt != w.DueAt {
		t.Fatalf("%+v", w)
	}
	w.Restart(at(14, 9))
	if w.HalfSent || w.BeforeSent || w.NextAt != w.HalfAt || w.Since != stampOf(at(14, 9)) {
		t.Fatalf("%+v", w)
	}
	if ValidateWaitDeadline(0) != nil || ValidateWaitDeadline(MaxWaitDeadlineDays) != nil || ValidateWaitDeadline(-1) == nil || ValidateWaitDeadline(MaxWaitDeadlineDays+1) == nil {
		t.Fatal("bounds")
	}
}
