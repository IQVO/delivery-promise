package search

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/claudioed/delivery-promise/internal/domain/shared"
)

// TestCalibrationBufferQuantileProp: the buffer is the smallest b >= 0 such that at least targetPercent% of the
// observations (a negative one counts as 0) have lateBy <= b; the oracle counts, it does not sort.
func TestCalibrationBufferQuantileProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		obs := rapid.SliceOfN(rapid.IntRange(-30, 200), 0, 40).Draw(t, "observations")
		target := rapid.IntRange(50, 99).Draw(t, "targetPercent")
		got := CalibrationBuffer(obs, target)
		if len(obs) == 0 {
			if got != 0 {
				t.Fatalf("no observations gave a buffer of %d", got)
			}
			return
		}
		within := func(b int) bool {
			n := 0
			for _, o := range obs {
				if max(o, 0) <= b {
					n++
				}
			}
			return n*100 >= target*len(obs)
		}
		if got < 0 || !within(got) {
			t.Fatalf("buffer %d does not cover %d%% of %v", got, target, obs)
		}
		if got > 0 && within(got-1) {
			t.Fatalf("buffer %d of %v at %d%% is not the smallest: %d covers it too", got, obs, target, got-1)
		}
		shuffled := rapid.Permutation(obs).Draw(t, "permutation")
		if again := CalibrationBuffer(shuffled, target); again != got {
			t.Fatalf("the order of the observations changed the buffer: %d vs %d", got, again)
		}
	})
}

// propCovers draws, for up to four nodes, which of the lines each can ship.
func propCovers(t *rapid.T, lines []shared.Line) map[string]map[string]bool {
	nodes := []string{"n1", "n2", "n3", "n4"}
	covers := map[string]map[string]bool{}
	for _, id := range nodes[:rapid.IntRange(0, len(nodes)).Draw(t, "nodes")] {
		covers[id] = map[string]bool{}
		for _, l := range lines {
			covers[id][l.CatalogItemID] = rapid.Bool().Draw(t, id+l.CatalogItemID)
		}
	}
	return covers
}

// propCoversAll reports whether one node can ship every line of group.
func propCoversAll(covers map[string]map[string]bool, group []shared.Line) bool {
	for _, c := range covers {
		if !slices.ContainsFunc(group, func(l shared.Line) bool { return !c[l.CatalogItemID] }) {
			return true
		}
	}
	return false
}

// propCheckGroups checks a successful grouping: every line lands in exactly one group, each group is covered whole by one
// node, and nothing is split when a single node covers the cart.
func propCheckGroups(t *rapid.T, lines []shared.Line, covers map[string]map[string]bool, groups [][]shared.Line) {
	t.Helper()
	seen := map[string]int{}
	for _, g := range groups {
		if len(g) == 0 || !propCoversAll(covers, g) {
			t.Fatalf("group %v is empty or not covered by one node", g)
		}
		for _, l := range g {
			seen[l.CatalogItemID]++
		}
	}
	for _, l := range lines {
		if seen[l.CatalogItemID] != 1 {
			t.Fatalf("line %s appears %d times in %v", l.CatalogItemID, seen[l.CatalogItemID], groups)
		}
	}
	if propCoversAll(covers, lines) && len(groups) != 1 {
		t.Fatalf("a single node covers the whole cart but it was split into %v", groups)
	}
}

// TestGroupLinesPartitionProp: when grouping succeeds the groups obey propCheckGroups; when it fails some line is covered by
// no node, and no groups come back.
func TestGroupLinesPartitionProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		n := rapid.IntRange(1, 8).Draw(t, "lines")
		lines := make([]shared.Line, n)
		for i := range lines {
			lines[i] = shared.Line{CatalogItemID: fmt.Sprintf("ci-%d", i), Quantity: i + 1}
		}
		covers := propCovers(t, lines)
		groups, ok := GroupLines(lines, covers)
		if ok {
			propCheckGroups(t, lines, covers, groups)
			return
		}
		someUncovered := slices.ContainsFunc(lines, func(l shared.Line) bool { return !propCoversAll(covers, []shared.Line{l}) })
		if groups != nil || !someUncovered {
			t.Fatalf("grouping failed (%v) although every line is covered, or returned groups", groups)
		}
	})
}

// propBetterCarrier is the ChooseCarrier ordering: the cheaper, then the later transit, then the smaller carrier id.
func propBetterCarrier(a, b CarrierOption) bool {
	if a.CostPerPackageCents != b.CostPerPackageCents {
		return a.CostPerPackageCents < b.CostPerPackageCents
	}
	if a.TransitMinutes != b.TransitMinutes {
		return a.TransitMinutes > b.TransitMinutes
	}
	return a.CarrierID < b.CarrierID
}

// TestChooseCarrierProp: the chosen option is the best by propBetterCarrier, the input order is irrelevant, the input is
// not modified, and 0 or more than four options choose nothing.
func TestChooseCarrierProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		n := rapid.IntRange(0, MaxCarrierOptions+1).Draw(t, "options")
		opts := make([]CarrierOption, n)
		for i := range opts {
			opts[i] = CarrierOption{
				CarrierID: fmt.Sprintf("c%d", i), HandoffNodeID: "h1",
				CostPerPackageCents: int64(rapid.IntRange(0, 3).Draw(t, fmt.Sprintf("cost%d", i))),
				TransitMinutes:      rapid.IntRange(0, 3).Draw(t, fmt.Sprintf("transit%d", i)),
			}
		}
		keep := slices.Clone(opts)
		got, ok := ChooseCarrier(opts)
		if !slices.Equal(opts, keep) {
			t.Fatal("ChooseCarrier modified its input")
		}
		if n == 0 || n > MaxCarrierOptions {
			if ok {
				t.Fatalf("%d options chose %+v", n, got)
			}
			return
		}
		for _, o := range opts {
			if o != got && propBetterCarrier(o, got) {
				t.Fatalf("%+v beats the chosen %+v", o, got)
			}
		}
		if again, _ := ChooseCarrier(rapid.Permutation(opts).Draw(t, "permutation")); again != got {
			t.Fatalf("the order of the options changed the choice: %+v vs %+v", again, got)
		}
	})
}

// TestExpectedArrivalIsOneSidedProp: a measured transit never promises earlier than the timetable, an adjusted arrival is
// exactly the timetable plus the extra measured minutes, and a pair with no measurement is never adjusted.
func TestExpectedArrivalIsOneSidedProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		dep := time.Date(2026, 10, 22, 8, 0, 0, 0, time.UTC)
		scheduled := rapid.IntRange(0, 3000).Draw(t, "scheduledMinutes")
		d := Departure{ID: "d1", Origin: "a", Dest: "b", DepartsAt: dep, ArrivesAt: dep.Add(time.Duration(scheduled) * time.Minute)}
		measuredMinutes := rapid.IntRange(0, 4000).Draw(t, "measuredMinutes")
		known := rapid.Bool().Draw(t, "known")
		at, adjusted := ExpectedArrival(d, func(string, string) (bool, int) { return known, measuredMinutes })
		switch {
		case !known || measuredMinutes <= scheduled:
			if adjusted || !at.Equal(d.ArrivesAt) {
				t.Fatalf("scheduled %d measured %d known %t: adjusted %t to %s", scheduled, measuredMinutes, known, adjusted, at)
			}
		default:
			if !adjusted || !at.Equal(dep.Add(time.Duration(measuredMinutes)*time.Minute)) {
				t.Fatalf("scheduled %d measured %d: adjusted %t to %s", scheduled, measuredMinutes, adjusted, at)
			}
		}
		if at.Before(d.ArrivesAt) {
			t.Fatalf("expected arrival %s is earlier than the timetable %s", at, d.ArrivesAt)
		}
		if again, adj := ExpectedArrival(d, nil); adj || !again.Equal(d.ArrivesAt) {
			t.Fatal("a nil measurement adjusted the arrival")
		}
	})
}

// TestHandicapProp: grade A, PROVISIONAL and no scorecard add nothing; B stretches the handling by a quarter, rounded up,
// and never shortens it; C and D skip one and two pickups and keep the handling.
func TestHandicapProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		handling := rapid.IntRange(0, 100000).Draw(t, "handling")
		for g, want := range map[Grade][2]int{
			"": {handling, 0}, GradeA: {handling, 0}, GradeProvisional: {handling, 0}, GradeC: {handling, 1}, GradeD: {handling, 2},
		} {
			if eff, skip := Handicap(g, handling); eff != want[0] || skip != want[1] {
				t.Fatalf("Handicap(%q, %d) = %d, %d, want %v", g, handling, eff, skip, want)
			}
		}
		eff, skip := Handicap(GradeB, handling)
		if skip != 0 || eff < handling || eff*4 < handling*5 || (eff-1)*4 >= handling*5 {
			t.Fatalf("Handicap(B, %d) = %d, %d, want ceil(1.25 x handling)", handling, eff, skip)
		}
	})
}
