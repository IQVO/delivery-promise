package repocontract

import (
	"slices"
	"testing"
	"time"

	"github.com/claudioed/delivery-promise/internal/application/ports"
	"github.com/claudioed/delivery-promise/internal/application/readmodel"
)

// The disruption read model (ADR 0038).
var disruptionCases = []named{
	{"a missing disruption is not found", disruptionMiss},
	{"a row round-trips and is replaced by the next Put", disruptionRoundTrip},
	{"ListDisruptions returns the rows still in effect, by id", disruptionList},
}

func disruptionMiss(t *testing.T, f Fixture) {
	_, err := f.Disruptions.GetDisruption(ctx, "d-1")
	wantErr(t, err, ports.ErrNotFound)
}

func disruptionRow(id string, ends time.Time) readmodel.Disruption {
	return readmodel.Disruption{
		ID: id, Revision: 1, NodeIDs: []string{"N-A"}, LaneIDs: []string{"lane-1", "lane-2"}, RegionIDs: []string{"R-SC"},
		StartsAt: T0, EndsAt: ends, DelayMinutes: 1440,
	}
}

func disruptionRoundTrip(t *testing.T, f Fixture) {
	r := f.Disruptions
	noErr(t, r.PutDisruption(ctx, disruptionRow("d-1", T0.Add(time.Hour))))
	got, err := r.GetDisruption(ctx, "d-1")
	noErr(t, err)
	eq(t, "lanes", slices.Equal(got.LaneIDs, []string{"lane-1", "lane-2"}), true)
	eq(t, "nodes", slices.Equal(got.NodeIDs, []string{"N-A"}), true)
	eq(t, "regions", slices.Equal(got.RegionIDs, []string{"R-SC"}), true)
	eq(t, "delay", got.DelayMinutes, 1440)
	eqTime(t, "startsAt", got.StartsAt, T0)
	eqTime(t, "endsAt", got.EndsAt, T0.Add(time.Hour))
	eq(t, "not ended", got.EndedAt.IsZero(), true)

	// an ending seen before any declaration: no scope, no span
	noErr(t, r.PutDisruption(ctx, readmodel.Disruption{ID: "d-1", Revision: 3, EndedAt: T0}))
	got, err = r.GetDisruption(ctx, "d-1")
	noErr(t, err)
	eq(t, "revision", got.Revision, 3)
	eq(t, "no lanes", len(got.LaneIDs), 0)
	eq(t, "no span", got.EndsAt.IsZero(), true)
	eqTime(t, "endedAt", got.EndedAt, T0)
}

func disruptionList(t *testing.T, f Fixture) {
	r := f.Disruptions
	ended := disruptionRow("d-b", T0.Add(10*time.Hour))
	ended.EndedAt = T0.Add(time.Hour)
	for _, d := range []readmodel.Disruption{disruptionRow("d-c", T0.Add(5*time.Hour)), ended, disruptionRow("d-a", T0.Add(2*time.Hour))} {
		noErr(t, r.PutDisruption(ctx, d))
	}
	ids := func(after time.Time) string {
		rows, err := r.ListDisruptions(ctx, after)
		noErr(t, err)
		out := ""
		for _, d := range rows {
			out += d.ID + " "
		}
		return out
	}
	eq(t, "every row", ids(time.Time{}), "d-a d-b d-c ")
	eq(t, "the ended one stops at its ending", ids(T0.Add(time.Hour)), "d-a d-c ")
	eq(t, "the span is exclusive at its end", ids(T0.Add(2*time.Hour)), "d-c ")
}
