package search

import (
	"testing"
	"time"
)

var dt0 = time.Date(2026, 10, 22, 12, 0, 0, 0, time.UTC)

func dh(h int) time.Time { return dt0.Add(time.Duration(h) * time.Hour) }

func TestDisruptionDelayMatchesElementAndOverlap(t *testing.T) {
	span := Disruption{NodeIDs: []string{"n"}, LaneIDs: []string{"l"}, RegionIDs: []string{"r"}, StartsAt: dh(2), EndsAt: dh(4), Delay: time.Hour}
	cases := []struct {
		name string
		use  Use
		hit  bool
	}{
		{"lane inside", Use{LaneID: "l", From: dh(3), To: dh(3)}, true},
		{"node", Use{NodeID: "n", From: dh(3), To: dh(3)}, true},
		{"region", Use{RegionID: "r", From: dh(3), To: dh(3)}, true},
		{"other lane", Use{LaneID: "x", NodeID: "x", RegionID: "x", From: dh(3), To: dh(3)}, false},
		{"empty use", Use{From: dh(3), To: dh(3)}, false},
		{"at the start", Use{LaneID: "l", From: dh(2), To: dh(2)}, true},
		{"ends as it starts", Use{LaneID: "l", From: dh(1), To: dh(2)}, true},
		{"before", Use{LaneID: "l", From: dh(0), To: dh(1)}, false},
		{"at the end", Use{LaneID: "l", From: dh(4), To: dh(5)}, false},
		{"straddles the end", Use{LaneID: "l", From: dh(3), To: dh(5)}, true},
	}
	for _, c := range cases {
		got := DisruptionDelay([]Disruption{span}, []Use{c.use})
		if (got == time.Hour) != c.hit || !c.hit && got != 0 {
			t.Errorf("%s: delay %s, hit %t", c.name, got, c.hit)
		}
	}
}

func TestDisruptionDelayIsTheMaximumAndIgnoresAnEmptySpan(t *testing.T) {
	use := []Use{{LaneID: "l", From: dh(3), To: dh(3)}, {LaneID: "l", From: dh(3), To: dh(3)}}
	of := func(from, to, hours int) Disruption {
		return Disruption{LaneIDs: []string{"l"}, StartsAt: dh(from), EndsAt: dh(to), Delay: time.Duration(hours) * time.Hour}
	}
	if got := DisruptionDelay([]Disruption{of(0, 9, 2), of(0, 9, 5), of(0, 9, 3)}, use); got != 5*time.Hour {
		t.Fatalf("delay %s, want the maximum 5h", got)
	}
	// ended before it started: no effect
	if got := DisruptionDelay([]Disruption{of(3, 3, 1), of(4, 2, 1)}, use); got != 0 {
		t.Fatalf("delay %s for empty spans", got)
	}
}

func TestPathUses(t *testing.T) {
	region := func(id string) string { return "R-" + id }
	dep := Departure{ID: "d", LaneID: "l", Origin: "a", Dest: "b", CutoffAt: dh(1), DepartsAt: dh(2), ArrivesAt: dh(3)}
	got := PathUses("fc", dh(0), dh(1), []PathLeg{{Departure: dep}}, region)
	want := []Use{
		{NodeID: "fc", RegionID: "R-fc", From: dh(0), To: dh(1)},
		{LaneID: "l", From: dh(2), To: dh(3)},
		{NodeID: "a", RegionID: "R-a", From: dh(1), To: dh(2)},
		{NodeID: "b", RegionID: "R-b", From: dh(3), To: dh(3)},
	}
	if len(got) != len(want) {
		t.Fatalf("uses %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("use %d = %+v, want %+v", i, got[i], want[i])
		}
	}
	if arrived := PathUses("fc", dh(0), dh(1), []PathLeg{{Departure: dep, Arrived: true}}, region); len(arrived) != 0 {
		t.Fatalf("an arrived path still uses %+v", arrived)
	}
	if nominal := PathUses("fc", dh(0), dh(1), nil, region); len(nominal) != 1 {
		t.Fatalf("a path without departures uses %+v", nominal)
	}
}
