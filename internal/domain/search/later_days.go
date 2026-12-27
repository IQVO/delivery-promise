package search

import (
	"cmp"
	"slices"
	"time"
)

// MaxLaterDays is how many local days after today a delivery may be moved to
// (ADR 0037). It stays inside the eight days the read models are loaded for.
const MaxLaterDays = 7

// LaterDay is one later local day a station can deliver on, with the window of
// the wave that would take the package.
type LaterDay struct {
	Day         string // YYYY-MM-DD in the station's zone
	WindowStart time.Time
	WindowEnd   time.Time
}

// LaterDays lists, in date order, the local days after the promised one and at
// most MaxLaterDays after today on which the station has a wave with room. Per
// day the wave is the first by induct cutoff, then window end. The room is
// advisory: nothing is reserved.
func LaterDays(waves []Wave, station string, loc *time.Location, promised, now time.Time) []LaterDay {
	after := localDay(promised, loc)
	until := now.In(loc).AddDate(0, 0, MaxLaterDays).Format(time.DateOnly)
	var out []LaterDay
	for _, w := range openWaves(waves, station, loc, now) {
		day := localDay(w.WindowStart, loc)
		if day <= after || day > until {
			continue
		}
		if len(out) > 0 && out[len(out)-1].Day == day {
			continue
		}
		out = append(out, LaterDay{Day: day, WindowStart: w.WindowStart, WindowEnd: w.WindowEnd})
	}
	return out
}

// WaveOn is the wave a delivery moved to the local day (YYYY-MM-DD) would
// take: the first one LaterDays would list for that day (ADR 0037). It reports
// false when the station has no wave with room on the day.
func WaveOn(waves []Wave, station string, loc *time.Location, day string, now time.Time) (Wave, bool) {
	for _, w := range openWaves(waves, station, loc, now) {
		if localDay(w.WindowStart, loc) == day {
			return w, true
		}
	}
	return Wave{}, false
}

// openWaves are the station's waves that can still take a package, by local
// day, induct cutoff and window end.
func openWaves(waves []Wave, station string, loc *time.Location, now time.Time) []Wave {
	open := slices.DeleteFunc(slices.Clone(waves), func(w Wave) bool {
		return w.Station != station || !w.Scheduled || w.Cancelled || w.Remaining < 1 || !w.InductCutoffAt.After(now)
	})
	slices.SortFunc(open, func(a, b Wave) int {
		return cmp.Or(cmp.Compare(localDay(a.WindowStart, loc), localDay(b.WindowStart, loc)),
			a.InductCutoffAt.Compare(b.InductCutoffAt), a.WindowEnd.Compare(b.WindowEnd))
	})
	return open
}

func localDay(at time.Time, loc *time.Location) string { return at.In(loc).Format(time.DateOnly) }
