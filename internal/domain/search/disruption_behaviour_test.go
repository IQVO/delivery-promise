package search

import (
	"testing"
	"time"

	"github.com/claudioed/delivery-promise/internal/domain/shared"
)

func disrupting(in Input, delay time.Duration, d Disruption) Input {
	d.StartsAt, d.EndsAt, d.Delay = in.Now, in.Now.Add(96*time.Hour), delay
	in.Disruptions = []Disruption{d}
	return in
}

func calibrated(in Input) Input {
	return buffered(in, Calibration{Confidence: shared.NewConfidence(0.9)})
}

func standardOf(t *testing.T, in Input) Candidate {
	t.Helper()
	return best(t, onlyGroup(t, Run(in)), shared.TierStandard)
}

// A disruption on a later linehaul lane moves the path to a later wave and
// drops the confidence; one that touches nothing on the path changes neither.
func TestADisruptedLinehaulTakesALaterWave(t *testing.T) {
	in := calibrated(withNextWave(fixture()))
	late := standardOf(t, disrupting(in, 8*time.Hour, Disruption{LaneIDs: []string{"lane-2"}}))
	if !late.Window.Latest.Equal(at(24, 21, 0)) || late.Confidence.Known() {
		t.Fatalf("late = %+v %v", late.Window, late.Confidence)
	}
	clear := standardOf(t, disrupting(in, 8*time.Hour, Disruption{LaneIDs: []string{"lane-elsewhere"}}))
	if !clear.Window.Latest.Equal(at(23, 21, 0)) || clear.Confidence.Value() != 0.9 {
		t.Fatalf("untouched = %+v %v", clear.Window, clear.Confidence)
	}
}

func TestADisruptedNominalPathIsLaterAndUnsure(t *testing.T) {
	in := calibrated(nominalOnly())
	plain := standardOf(t, in)
	late := standardOf(t, disrupting(in, 24*time.Hour, Disruption{NodeIDs: []string{"N-AUS3"}}))
	if !late.Window.Latest.Equal(plain.Window.Latest.Add(24*time.Hour)) || late.Confidence.Known() {
		t.Fatalf("late = %+v %v, plain %+v", late.Window, late.Confidence, plain.Window)
	}
	clear := standardOf(t, disrupting(in, 24*time.Hour, Disruption{NodeIDs: []string{"N-elsewhere"}}))
	if !clear.Window.Latest.Equal(plain.Window.Latest) || clear.Confidence.Value() != 0.9 {
		t.Fatalf("untouched = %+v %v", clear.Window, clear.Confidence)
	}
}

func TestACarrierPathCarriesItsBufferAndKeepsConfidenceWhenUntouched(t *testing.T) {
	in := carrierFixture(CarrierOption{CarrierID: "c-x", HandoffNodeID: "N-DAU1", CostPerPackageCents: 500, TransitMinutes: 600})
	plain := standardOf(t, in)
	in = buffered(in, Calibration{BufferMinutes: 45, Confidence: shared.NewConfidence(0.9)})
	got := standardOf(t, disrupting(in, time.Hour, Disruption{NodeIDs: []string{"N-elsewhere"}}))
	if !got.Window.Earliest.Equal(plain.Window.Earliest.Add(45*time.Minute)) || got.Confidence.Value() != 0.9 {
		t.Fatalf("got = %+v %v, plain %+v", got.Window, got.Confidence, plain.Window)
	}
}

// Only a pickup that goes straight to the handoff node from a SUB_SAME_DAY or
// MICRO centre is Direct; InRegion follows the destination region.
func TestACarrierCandidateSaysWhetherItIsDirectAndInRegion(t *testing.T) {
	in := sameDayFixture()
	in.Waves = nil
	in.Carrier = &CarrierArea{Options: []CarrierOption{{CarrierID: "c-x", HandoffNodeID: "N-DAU1", TransitMinutes: 60}}}
	cases := []struct {
		subtype, dest, region string
		direct, inRegion      bool
	}{
		{SubtypeSubSameDay, "N-DAU1", "R-SC", true, true},
		{SubtypeMicro, "N-DAU1", "R-SC", true, true},
		{"SORTABLE", "N-DAU1", "R-SC", false, true},
		{SubtypeSubSameDay, "N-SAU1", "R-other", false, false},
		{SubtypeMicro, "N-SAU1", "R-SC", false, true},
	}
	for _, c := range cases {
		n := in.Nodes["N-AUS3"]
		n.Subtype, n.RegionID = c.subtype, c.region
		d := Departure{ID: "d", Origin: n.ID, Dest: c.dest, CutoffAt: at(22, 11, 0)}
		got, ok := newSearcher(in).carrierCandidate(n, d, arrival{at: at(22, 12, 0)}, 95, shared.TierStandard)
		if !ok || got.Direct != c.direct || got.InRegion != c.inRegion {
			t.Errorf("%+v: ok %t, direct %t, in region %t", c, ok, got.Direct, got.InRegion)
		}
	}
}

func TestNominalArrivalNeedsAStationAndAPath(t *testing.T) {
	in := fixture()
	// 75 + 120 sort dwell + 90 minutes
	got, ok := NominalArrival(in, "N-AUS3", at(22, 18, 0))
	if !ok || !got.Equal(at(22, 22, 45)) {
		t.Fatalf("arrival %s %t", got, ok)
	}
	in.Station = nil
	if got, ok := NominalArrival(in, "N-AUS3", at(22, 18, 0)); ok || !got.IsZero() {
		t.Fatalf("without a station: %s %t", got, ok)
	}
}

// A long direct lane never beats a shorter two-hop path, whatever the ids.
func TestNominalTransitExpandsTheNearestNodeFirst(t *testing.T) {
	in := fixture()
	in.Lanes = append(in.Lanes, Lane{ID: "slow", Origin: "N-AUS3", Dest: "N-DAU1", NominalMinutes: 500, Open: true})
	for range 20 { // the frontier is a map: repeat over its iteration orders
		if got, ok := newSearcher(in).transit("N-AUS3"); !ok || got != 285*time.Minute {
			t.Fatalf("transit %s %t", got, ok)
		}
	}
}

func TestANominalArrivalOnTheChosenDayCannotMakeIt(t *testing.T) {
	win := newSearcher(fixture()).nominalOn(2)
	if w, ok := win(at(23, 23, 0)); !ok || !w.Latest.Equal(at(24, 21, 0)) {
		t.Fatalf("the day before: %+v %t", w, ok)
	}
	if w, ok := win(at(24, 1, 0)); ok {
		t.Fatalf("on the day itself: %+v", w)
	}
}

func TestAtEqualPickupTheHoldPrefersFewerLegsThenTheBetterGrade(t *testing.T) {
	a := Candidate{NodeID: "b", LegCount: 1, Grade: GradeProvisional}
	b := Candidate{NodeID: "a", LegCount: 2, Grade: GradeProvisional}
	if rankHold(a, b) >= 0 || rankHold(b, a) <= 0 {
		t.Fatal("fewer legs must rank first")
	}
	good, bad := Candidate{NodeID: "b", Grade: "A"}, Candidate{NodeID: "a", Grade: "D"}
	if good.Grade.Rank() >= bad.Grade.Rank() {
		t.Fatal("fixture grades are not ordered")
	}
	if rankHold(good, bad) >= 0 || rankHold(bad, good) <= 0 {
		t.Fatal("the better grade must rank first")
	}
}

func TestRequestedTiersAreSortedAndDeduplicated(t *testing.T) {
	in := fixture()
	all := shared.AllTiers()
	for i := len(all) - 1; i >= 0; i-- {
		in.Tiers = append(in.Tiers, all[i], all[i])
	}
	got := newSearcher(in).requestedTiers()
	if len(got) != len(all) {
		t.Fatalf("tiers %v", got)
	}
	for i := 1; i < len(got); i++ {
		if got[i-1].Rank() >= got[i].Rank() {
			t.Fatalf("not in rank order: %v", got)
		}
	}
}
