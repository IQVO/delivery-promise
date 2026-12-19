package search

import (
	"fmt"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/claudioed/delivery-promise/internal/domain/shared"
)

// propAssessOracle is the documented verdict of AssessPath written as a plain walk: the first departure without an
// arrival that is past its expected arrival plus the grace is the late one; from it on, the projection is the latest
// expected arrival of the departures still under way shifted by that lateness, and the dwell is the sort dwell of the
// destinations still ahead, except the last leg's (it reaches the delivery station: no sort there).
func propAssessOracle(legs []PathLeg, measured MeasuredTransitFunc, dwell map[string]time.Duration, now time.Time) PathRisk {
	for i, l := range legs {
		expected, _ := ExpectedArrival(l.Departure, measured)
		if l.Arrived || !now.After(expected.Add(LateRiskGrace)) {
			continue
		}
		r := PathRisk{Late: true, LateDepartureID: l.Departure.ID, LateExpected: expected, Projected: expected}
		for j := i; j < len(legs); j++ {
			if legs[j].Arrived {
				continue
			}
			if at, _ := ExpectedArrival(legs[j].Departure, measured); at.After(r.Projected) {
				r.Projected = at
			}
			if j != len(legs)-1 {
				r.Dwell += dwell[legs[j].Departure.Dest]
			}
		}
		r.Projected = r.Projected.Add(now.Sub(expected))
		return r
	}
	return PathRisk{}
}

// TestAssessPathMatchesItsOracleProp: on any path of one to four legs (some arrived, some measured slower than the
// timetable, every node with its own sort dwell, the delivery station included), AssessPath answers what the plain
// walk of propAssessOracle answers.
func TestAssessPathMatchesItsOracleProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		n := rapid.IntRange(1, 4).Draw(t, "legs")
		start := at(22, 18, 0)
		legs := make([]PathLeg, n)
		dwell := map[string]time.Duration{}
		for i := range legs {
			from, to := fmt.Sprintf("N-%d", i), fmt.Sprintf("N-%d", i+1)
			departs := start.Add(time.Duration(i) * 4 * time.Hour)
			legs[i] = PathLeg{
				Departure: Departure{ID: fmt.Sprintf("dep-%d", i), Origin: from, Dest: to, DepartsAt: departs,
					ArrivesAt: departs.Add(time.Duration(rapid.IntRange(30, 180).Draw(t, fmt.Sprintf("transit%d", i))) * time.Minute)},
				Arrived: rapid.IntRange(0, 3).Draw(t, fmt.Sprintf("arrived%d", i)) == 0,
			}
			dwell[to] = time.Duration(rapid.IntRange(0, 240).Draw(t, fmt.Sprintf("dwell%d", i))) * time.Minute
		}
		slower := map[string]int{}
		for i := range legs {
			if rapid.Bool().Draw(t, fmt.Sprintf("measured%d", i)) {
				slower[legs[i].Departure.Origin] = rapid.IntRange(0, 300).Draw(t, fmt.Sprintf("measuredMinutes%d", i))
			}
		}
		measured := func(origin, _ string) (bool, int) { m, ok := slower[origin]; return ok, m }
		now := start.Add(time.Duration(rapid.IntRange(0, 24*60).Draw(t, "nowMinutes")) * time.Minute)
		dwellOf := func(node string) time.Duration { return dwell[node] }
		got := AssessPath(legs, measured, dwellOf, now)
		if want := propAssessOracle(legs, measured, dwell, now); got != want {
			t.Fatalf("AssessPath at %s = %+v, want %+v (legs %+v)", now, got, want, legs)
		}
	})
}

// TestCarrierTransitIsOneSidedProp: the carrier's final leg is its declared transit, pushed later only by a measured
// transit that is strictly longer (an equal one is not "measured": the basis stays SCHEDULED); a nil closure or a
// handoff node without enough observations never measures.
func TestCarrierTransitIsOneSidedProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		declared := rapid.IntRange(0, 600).Draw(t, "declaredMinutes")
		minutes := declared + rapid.IntRange(-3, 3).Draw(t, "measuredMinusDeclared")
		enough := rapid.Bool().Draw(t, "enoughObservations")
		s := &searcher{}
		if rapid.IntRange(0, 4).Draw(t, "closure") > 0 {
			s.in.MeasuredCarrierTransit = func(node string) (bool, int) { return enough && node == "N-HUB", minutes }
		}
		got, pushed := s.carrierTransit(CarrierOption{HandoffNodeID: "N-HUB", TransitMinutes: declared})
		wantPushed := s.in.MeasuredCarrierTransit != nil && enough && minutes > declared
		want := time.Duration(declared) * time.Minute
		if wantPushed {
			want = time.Duration(minutes) * time.Minute
		}
		if got != want || pushed != wantPushed {
			t.Fatalf("declared %d measured %d (enough %t): got %s %t, want %s %t", declared, minutes, enough, got, pushed, want, wantPushed)
		}
	})
}

// propRankHoldOracle compares two CONSOLIDATED candidates key by key as ADR 0024 lists the keys: earliest window
// end, in region first, the later pickup first, fewer legs, better grade, then the node id.
func propRankHoldOracle(a, b Candidate) int {
	keys := [][2]int{
		{a.Window.Latest.Compare(b.Window.Latest), 0},
		{propBoolRank(!a.InRegion), propBoolRank(!b.InRegion)},
		{b.ShipBy.Compare(a.ShipBy), 0},
		{a.LegCount, b.LegCount},
		{a.Grade.Rank(), b.Grade.Rank()},
	}
	for _, k := range keys {
		switch {
		case k[0] < k[1]:
			return -1
		case k[0] > k[1]:
			return 1
		}
	}
	switch {
	case a.NodeID < b.NodeID:
		return -1
	case a.NodeID > b.NodeID:
		return 1
	}
	return 0
}

func propBoolRank(b bool) int {
	if b {
		return 1
	}
	return 0
}

func propSign(c int) int { return min(max(c, -1), 1) }

// TestRankHoldIsTheDocumentedLexicographicOrderProp: rankHold orders two candidates exactly as the key-by-key
// oracle does (drawn from small pools so every key decides some pairs), and swapping the two flips the sign.
func TestRankHoldIsTheDocumentedLexicographicOrderProp(t *testing.T) {
	grades := []Grade{"", GradeA, GradeB, GradeC, GradeD, GradeProvisional}
	draw := func(t *rapid.T, label string) Candidate {
		return Candidate{
			NodeID:   rapid.SampledFrom([]string{"N-1", "N-2"}).Draw(t, label+"Node"),
			ShipBy:   at(22, 18, 0).Add(time.Duration(rapid.IntRange(0, 1).Draw(t, label+"ShipBy")) * time.Hour),
			Window:   shared.Window{Latest: at(23, 21, 0).Add(time.Duration(rapid.IntRange(0, 1).Draw(t, label+"Latest")) * time.Hour)},
			InRegion: rapid.Bool().Draw(t, label+"InRegion"),
			LegCount: rapid.IntRange(0, 3).Draw(t, label+"Legs"),
			Grade:    rapid.SampledFrom(grades).Draw(t, label+"Grade"),
		}
	}
	rapid.Check(t, func(t *rapid.T) {
		a, b := draw(t, "a"), draw(t, "b")
		got, want := propSign(rankHold(a, b)), propRankHoldOracle(a, b)
		if got != want || propSign(rankHold(b, a)) != -want {
			t.Fatalf("rankHold(%+v, %+v) = %d (swapped %d), want %d", a, b, rankHold(a, b), rankHold(b, a), want)
		}
	})
}
