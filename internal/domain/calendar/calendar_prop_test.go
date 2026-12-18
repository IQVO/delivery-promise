package calendar

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"
)

// TestClockRoundTripProp: Clock and ParseClock are inverse on every minute of the day.
func TestClockRoundTripProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		minute := rapid.IntRange(0, 24*60-1).Draw(t, "minute")
		got, err := ParseClock(Clock(minute))
		if err != nil || got != minute {
			t.Fatalf("ParseClock(Clock(%d)) = %d, %v", minute, got, err)
		}
	})
}

// FuzzParseClock: an accepted clock is "HH:mm" with 00..23 and 00..59, and re-formats to itself; nothing panics.
func FuzzParseClock(f *testing.F) {
	for _, s := range []string{"", "00:00", "23:59", "24:00", "12:60", "1:00", "12:5", "ab:cd", "12-30", "٣٣:٣٣", "12:30 "} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		minute, err := ParseClock(s)
		if err != nil {
			return
		}
		if minute < 0 || minute >= 24*60 || Clock(minute) != s {
			t.Fatalf("ParseClock(%q) = %d, which formats as %q", s, minute, Clock(minute))
		}
	})
}

// FuzzParseWeekday: only the seven English names, in any case, parse, and the result is the weekday of that name.
func FuzzParseWeekday(f *testing.F) {
	for _, s := range []string{"monday", "SUNDAY", "Friday", "mon", "", "funday", "ſunday"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		d, ok := ParseWeekday(s)
		lowered, name := strings.ToLower(s), strings.ToLower(d.String())
		if ok && lowered != name {
			t.Fatalf("ParseWeekday(%q) = %s, which is not the lower-cased spelling of its name", s, d)
		}
	})
}

// propSchedule draws an operating calendar: a zone, opening hours for some weekdays and a few holidays.
func propSchedule(t *rapid.T) Schedule {
	zones := []*time.Location{time.UTC, time.FixedZone("CDT", -5*3600), time.FixedZone("IST", 5*3600+1800)}
	s := Schedule{Loc: zones[rapid.IntRange(0, len(zones)-1).Draw(t, "zone")], Hours: map[time.Weekday]DayHours{}, Holidays: map[string]bool{}}
	for d := time.Sunday; d <= time.Saturday; d++ {
		if rapid.IntRange(0, 5).Draw(t, fmt.Sprintf("closed%d", d)) == 0 {
			continue
		}
		start := rapid.IntRange(0, 20*60).Draw(t, fmt.Sprintf("start%d", d))
		s.Hours[d] = DayHours{Start: start, End: start + rapid.IntRange(30, 24*60-start).Draw(t, fmt.Sprintf("len%d", d))}
	}
	base := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	for i := range rapid.IntRange(0, 4).Draw(t, "holidays") {
		s.Holidays[base.AddDate(0, 0, rapid.IntRange(0, 40).Draw(t, fmt.Sprintf("holiday%d", i))).Format("2006-01-02")] = true
	}
	return s
}

func propInstant(t *rapid.T, label string) time.Time {
	return time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(rapid.IntRange(0, 30*24*60).Draw(t, label)) * time.Minute)
}

// TestBusinessTimeArithmeticProp: with operating time as the only clock,
//   - AddBusinessMinutes(from, n) is never before from and the operating minutes in [from, result) are exactly n;
//   - it is additive: adding a then b (b >= 1) equals adding a+b; a zero addition at an instant of closed time (such
//     as exactly the closing minute) waits for the next opening, so it is excluded (PBT.md, Observations);
//   - SubBusinessMinutes(to, n) for n >= 1 is not after to, adding n back lands no later than to, and the operating
//     minutes between the two instants are at least n.
func TestBusinessTimeArithmeticProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		s := propSchedule(t)
		from := propInstant(t, "from")
		a, b := rapid.IntRange(0, 3000).Draw(t, "a"), rapid.IntRange(1, 3000).Draw(t, "b")
		end, ok := s.AddBusinessMinutes(from, a)
		if !ok {
			return // never opens within the horizon: nothing to say
		}
		if end.Before(from) {
			t.Fatalf("adding %d minutes to %s went back to %s", a, from, end)
		}
		if got := s.OperatingMinutesBetween(from, end); got != a {
			t.Fatalf("%d business minutes after %s is %s, which has %d operating minutes in between", a, from, end, got)
		}
		more, ok1 := s.AddBusinessMinutes(from, a+b)
		step, ok2 := s.AddBusinessMinutes(end, b)
		// each call walks at most Horizon days, so a sum that does not fit the horizon says nothing about the parts
		if ok1 && (!ok2 || !more.Equal(step)) {
			t.Fatalf("add %d then %d from %s = %s (%t), add %d at once = %s (%t)", a, b, from, step, ok2, a+b, more, ok1)
		}
		// Sub(to, 0) of an instant in closed time is the previous closing instant, whose Add(., 0) waits for the
		// next opening, after `to`: the inverse is stated for at least one minute (PBT.md, Observations).
		n := a + 1
		to := propInstant(t, "to")
		start, ok := s.SubBusinessMinutes(to, n)
		if !ok {
			return
		}
		if start.After(to) {
			t.Fatalf("subtracting %d minutes from %s gave a later instant %s", n, to, start)
		}
		if back, ok := s.AddBusinessMinutes(start, n); !ok || back.After(to) {
			t.Fatalf("Add(Sub(%s, %d), %d) = %s (%t), after %s", to, n, n, back, ok, to)
		}
		if got := s.OperatingMinutesBetween(start, to); got < n {
			t.Fatalf("only %d operating minutes between Sub(%s, %d) = %s and %s", got, to, n, start, to)
		}
	})
}

// TestDaysBetweenProp: whole local calendar days are antisymmetric and additive along a chain of instants.
func TestDaysBetweenProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		s := propSchedule(t)
		x, y, z := propInstant(t, "x"), propInstant(t, "y"), propInstant(t, "z")
		if s.DaysBetween(x, y) != -s.DaysBetween(y, x) {
			t.Fatalf("DaysBetween(%s,%s) = %d but reversed %d", x, y, s.DaysBetween(x, y), s.DaysBetween(y, x))
		}
		if s.DaysBetween(x, z) != s.DaysBetween(x, y)+s.DaysBetween(y, z) {
			t.Fatalf("days %s->%s->%s are not additive", x, y, z)
		}
	})
}
