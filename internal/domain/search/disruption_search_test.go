package search

import (
	"testing"
	"time"

	"github.com/claudioed/delivery-promise/internal/domain/shared"
)

// A carrier area has no wave: the delay moves the window itself.
func TestADisruptedCarrierPathIsLaterByTheDelay(t *testing.T) {
	in := carrierFixture(CarrierOption{CarrierID: "c-x", HandoffNodeID: "N-DAU1", CostPerPackageCents: 500, TransitMinutes: 600})
	base := Run(in).Groups[0].Candidates[shared.TierStandard]
	if len(base) == 0 {
		t.Fatal("no candidate")
	}
	in.Disruptions = []Disruption{{NodeIDs: []string{base[0].Witness.HandoffNodeID}, StartsAt: in.Now, EndsAt: in.Now.Add(96 * time.Hour), Delay: 90 * time.Minute}}
	late := Run(in).Groups[0].Candidates[shared.TierStandard]
	if len(late) == 0 || !late[0].Window.Earliest.Equal(base[0].Window.Earliest.Add(90*time.Minute)) || late[0].Confidence.Known() {
		t.Fatalf("late = %+v, base %+v", late, base[0].Window)
	}
}
