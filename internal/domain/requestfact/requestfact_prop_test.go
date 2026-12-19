package requestfact

import (
	"fmt"
	"testing"
	"time"
	"unicode/utf8"

	"pgregory.net/rapid"
)

var propAnswered = time.Date(2026, 10, 22, 19, 5, 0, 0, time.UTC)

// propZones mixes real station zones (one far east of UTC, one west) with the values that must read as UTC.
var propZones = []string{"", "UTC", "Local", "Not/AZone", "America/Chicago", "Asia/Kolkata", "Pacific/Kiritimati"}

// propZoneOracle: a station zone that is absent, "Local" or unknown to the zone database is read as UTC.
func propZoneOracle(zone string) *time.Location {
	loc, err := time.LoadLocation(zone)
	if zone == "" || zone == "Local" || err != nil {
		return time.UTC
	}
	return loc
}

// propDaysOracle counts the local calendar days from the day of a to the day of b by walking the calendar one day
// at a time (a linear scan, not a subtraction); 0 when b's day is not after a's.
func propDaysOracle(a, b time.Time, loc *time.Location) int {
	ay, am, ad := a.In(loc).Date()
	by, bm, bd := b.In(loc).Date()
	day, last := time.Date(ay, am, ad, 12, 0, 0, 0, time.UTC), time.Date(by, bm, bd, 12, 0, 0, 0, time.UTC)
	n := 0
	for day.Before(last) {
		day = day.AddDate(0, 0, 1)
		n++
	}
	return n
}

// TestPromisedDaysProp: no latest delivery is no promise (nil); otherwise the promised days are the local calendar
// days between the two instants read in the station's zone (a day-by-day count is the oracle), never negative, and
// never fewer when the latest delivery moves later.
func TestPromisedDaysProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		zone := rapid.SampledFrom(propZones).Draw(t, "zone")
		at := propAnswered.Add(time.Duration(rapid.IntRange(-1440, 1440).Draw(t, "answeredMinutes")) * time.Minute)
		latest := at.Add(time.Duration(rapid.IntRange(-3*1440, 40*1440).Draw(t, "latestMinutesFromAnswer")) * time.Minute)
		if PromisedDays(at, time.Time{}, zone) != nil {
			t.Fatalf("a zero latest delivery promised days")
		}
		got := PromisedDays(at, latest, zone)
		if want := propDaysOracle(at, latest, propZoneOracle(zone)); got == nil || *got != want {
			t.Fatalf("PromisedDays(%s, %s, %q) = %v, want %d", at, latest, zone, got, want)
		}
		later := PromisedDays(at, latest.Add(time.Duration(rapid.IntRange(0, 2*1440).Draw(t, "laterMinutes"))*time.Minute), zone)
		if *later < *got {
			t.Fatalf("a later delivery promised fewer days: %d < %d", *later, *got)
		}
	})
}

// TestRegionOfProp: the region is the first two characters of the prefix as sent (all of it when shorter), so it
// never carries more of the destination than that.
func TestRegionOfProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		prefix := rapid.StringOfN(rapid.RuneFrom([]rune("0123456789ABé")), 0, 6, -1).Draw(t, "prefix")
		got := RegionOf(prefix)
		runes := []rune(prefix)
		want := string(runes[:min(2, len(runes))])
		if got != want || utf8.RuneCountInString(got) > 2 {
			t.Fatalf("RegionOf(%q) = %q, want %q", prefix, got, want)
		}
	})
}

// TestNewReducesExactlyTheDescribableRequestsProp: a request is described exactly when its kind is QUOTE or
// ESTIMATE, its region is not empty, it asked about at least one item and has an answer instant; the fact keeps
// that region, kind and item count, the instant in UTC, and answers with the shortest promised days over the options
// that carry a latest delivery (none: unanswered, no days). The order of the options does not matter.
func TestNewReducesExactlyTheDescribableRequestsProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		kind := rapid.SampledFrom([]Kind{KindQuote, KindEstimate, "", "quote"}).Draw(t, "kind")
		prefix := rapid.SampledFrom([]string{"", "7", "787", "78701"}).Draw(t, "prefix")
		items := rapid.IntRange(-1, 3).Draw(t, "items")
		at := propAnswered.In(time.FixedZone("CDT", -5*3600))
		if rapid.IntRange(0, 9).Draw(t, "zeroInstant") == 0 {
			at = time.Time{}
		}
		options, shortest := propOptions(t, at)
		f, ok := New(kind, prefix, items, options, at)
		describable := propDescribable(kind, prefix, items, at)
		if ok != describable {
			t.Fatalf("New(%q, %q, %d, at zero %t) ok = %t, want %t", kind, prefix, items, at.IsZero(), ok, describable)
		}
		if !ok {
			if f != (Fact{}) {
				t.Fatalf("an undescribable request still built %+v", f)
			}
			return
		}
		if f.Region != RegionOf(prefix) || f.Kind != kind || f.Items != items || !f.At.Equal(at) || f.At.Location() != time.UTC {
			t.Fatalf("fact %+v of %q %q %d at %s", f, kind, prefix, items, at)
		}
		propCheckShortest(t, f, shortest, options)
		again, _ := New(kind, prefix, items, rapid.Permutation(options).Draw(t, "permutation"), at)
		propCheckShortest(t, again, shortest, options)
		propCheckEvent(t, f, at)
	})
}

// propCheckEvent: the event of a fact carries the fact, version 1, the answer instant and the given request id.
func propCheckEvent(t *rapid.T, f Fact, at time.Time) {
	t.Helper()
	ev := f.Event("req-1")
	if ev.SubjectID() != "req-1" || ev.AggregateVersion() != 1 || !ev.OccurredAt().Equal(at) || ev.Region != f.Region || ev.Answered != f.Answered || ev.ShortestPromisedDays != f.ShortestDays {
		t.Fatalf("event %+v of fact %+v", ev, f)
	}
}

// propDescribable is the documented rule: a QUOTE or ESTIMATE with a region, at least one item and an instant.
func propDescribable(kind Kind, prefix string, items int, at time.Time) bool {
	return (kind == KindQuote || kind == KindEstimate) && prefix != "" && items >= 1 && !at.IsZero()
}

// propOptions draws up to four options, a quarter of them without a latest delivery, and returns the shortest
// promised days over the others by the day-count oracle (-1 when there is none).
func propOptions(t *rapid.T, at time.Time) ([]Option, int) {
	options := make([]Option, rapid.IntRange(0, 4).Draw(t, "options"))
	shortest := -1
	for i := range options {
		options[i].TimeZone = rapid.SampledFrom(propZones).Draw(t, fmt.Sprintf("zone%d", i))
		if rapid.IntRange(0, 3).Draw(t, fmt.Sprintf("noLatest%d", i)) == 0 {
			continue
		}
		options[i].Latest = propAnswered.Add(time.Duration(rapid.IntRange(0, 10*1440).Draw(t, fmt.Sprintf("latest%d", i))) * time.Minute)
		if d := propDaysOracle(at, options[i].Latest, propZoneOracle(options[i].TimeZone)); shortest < 0 || d < shortest {
			shortest = d
		}
	}
	return options, shortest
}

// propCheckShortest: the fact is answered exactly when some option promised, with the shortest promised days.
func propCheckShortest(t *rapid.T, f Fact, shortest int, options []Option) {
	t.Helper()
	switch {
	case shortest < 0 && (f.Answered || f.ShortestDays != nil):
		t.Fatalf("no option promised but the fact says answered %t days %v (%+v)", f.Answered, f.ShortestDays, options)
	case shortest >= 0 && (!f.Answered || f.ShortestDays == nil || *f.ShortestDays != shortest):
		t.Fatalf("fact answered %t days %v, want shortest %d over %+v", f.Answered, f.ShortestDays, shortest, options)
	}
}
