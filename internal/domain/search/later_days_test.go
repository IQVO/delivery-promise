package search

import (
	"testing"
	"time"
)

func TestLaterDays(t *testing.T) {
	loc := time.FixedZone("station", -5*3600)
	at := func(day, hour int) time.Time { return time.Date(2026, 10, day, hour, 0, 0, 0, loc) }
	wave := func(id string, day, hour int, edit ...func(*Wave)) Wave {
		w := Wave{ID: id, Station: "st", InductCutoffAt: at(day, hour-2), WindowStart: at(day, hour), WindowEnd: at(day, hour+4), Remaining: 1, Scheduled: true}
		for _, e := range edit {
			e(&w)
		}
		return w
	}
	now, promised := at(22, 9), at(23, 13)
	days := func(waves ...Wave) []LaterDay { return LaterDays(waves, "st", loc, promised, now) }

	rejected := map[string]Wave{
		"the promised day":          wave("a", 23, 18),
		"before the promised day":   wave("a", 22, 14),
		"eight days after today":    wave("a", 30, 10),
		"another station":           wave("a", 24, 10, func(w *Wave) { w.Station = "other" }),
		"not scheduled":             wave("a", 24, 10, func(w *Wave) { w.Scheduled = false }),
		"cancelled":                 wave("a", 24, 10, func(w *Wave) { w.Cancelled = true }),
		"full":                      wave("a", 24, 10, func(w *Wave) { w.Remaining = 0 }),
		"induct cutoff already now": wave("a", 24, 10, func(w *Wave) { w.InductCutoffAt = now }),
	}
	for name, w := range rejected {
		if got := days(w); len(got) != 0 {
			t.Errorf("%s: got %v, want none", name, got)
		}
	}

	got := days(
		wave("z", 29, 10), // seven days after today: the last one offered
		wave("late", 24, 15),
		wave("long", 24, 10, func(w *Wave) { w.WindowEnd = at(24, 20) }),
		wave("first", 24, 10),
		wave("full-early", 25, 8, func(w *Wave) { w.Remaining = 0 }),
		wave("second", 25, 12),
	)
	want := []LaterDay{
		{Day: "2026-10-24", WindowStart: at(24, 10), WindowEnd: at(24, 14)},
		{Day: "2026-10-25", WindowStart: at(25, 12), WindowEnd: at(25, 16)},
		{Day: "2026-10-29", WindowStart: at(29, 10), WindowEnd: at(29, 14)},
	}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("day %d: got %v, want %v", i, got[i], want[i])
		}
	}
}

// The day is the station's local one, not the UTC one: a 22:00 window at UTC-5
// is already the next day in UTC.
func TestLaterDaysAreLocalDays(t *testing.T) {
	loc := time.FixedZone("station", -5*3600)
	at := func(day, hour int) time.Time { return time.Date(2026, 10, day, hour, 0, 0, 0, loc).UTC() }
	w := Wave{ID: "w", Station: "st", InductCutoffAt: at(24, 20), WindowStart: at(24, 22), WindowEnd: at(24, 23), Remaining: 1, Scheduled: true}
	got := LaterDays([]Wave{w}, "st", loc, at(23, 22), at(22, 9))
	if len(got) != 1 || got[0].Day != "2026-10-24" {
		t.Fatalf("got %v, want the local day 2026-10-24", got)
	}
}

func TestWaveOn(t *testing.T) {
	loc := time.FixedZone("station", -5*3600)
	at := func(day, hour int) time.Time { return time.Date(2026, 10, day, hour, 0, 0, 0, loc) }
	wave := func(id string, day, hour, room int) Wave {
		return Wave{ID: id, Station: "st", InductCutoffAt: at(day, hour-2), WindowStart: at(day, hour), WindowEnd: at(day, hour+4), Remaining: room, Scheduled: true}
	}
	waves := []Wave{wave("full", 24, 8, 0), wave("late", 24, 15, 1), wave("first", 24, 10, 1), wave("next", 25, 10, 1)}
	if w, ok := WaveOn(waves, "st", loc, "2026-10-24", at(22, 9)); !ok || w.ID != "first" {
		t.Errorf("got %v %v, want the first wave with room", w.ID, ok)
	}
	if w, ok := WaveOn(waves, "st", loc, "2026-10-26", at(22, 9)); ok {
		t.Errorf("got %v, want none", w.ID)
	}
}
