package usecases_test

import (
	"testing"

	"github.com/claudioed/delivery-promise/internal/domain/promise"
)

// flaggedAtPickup flags the worked-example promise PREDICTED_LATE at 19:40, 25
// minutes past the pickup's expected 19:15.
func flaggedAtPickup(t *testing.T) (*env, *lateRiskCounter, string) {
	t.Helper()
	e, counter, id := newLateEnv(t)
	e.clock.Set(at(22, 19, 40))
	eq(t, "flagged", e.flagLate(100), 1)
	return e, counter, id
}

func TestALateLoadThatArrivesClearsTheRisk(t *testing.T) {
	e, counter, id := flaggedAtPickup(t)
	e.arrived("ld-1", "dep-AUS3-1800", "N-SAU1", at(22, 19, 50))
	e.clock.Set(at(22, 19, 55))
	eq(t, "nothing new flagged", e.flagLate(100), 0)
	eq(t, "state", e.state(id), "CONFIRMED")
	eq(t, "reason cleared", e.reason(id), "")
	eq(t, "PromiseRiskCleared raised", count(e.eventNames(), "PromiseRiskCleared"), 1)
	eq(t, "metric", counter.cleared, 1)
	p, err := e.svc.GetPromise(ctx, id)
	must(t, err)
	eq(t, "same terms, no revision", len(p.Revisions), 0)
	// a second pass changes nothing
	e.flagLate(100)
	eq(t, "cleared once", count(e.eventNames(), "PromiseRiskCleared"), 1)
}

func TestAPathStillLateKeepsTheRisk(t *testing.T) {
	e, counter, id := flaggedAtPickup(t)
	e.clock.Set(at(22, 19, 50))
	e.flagLate(100)
	eq(t, "state", e.state(id), "AT_RISK")
	eq(t, "no clear", count(e.eventNames(), "PromiseRiskCleared"), 0)
	eq(t, "metric", counter.cleared, 0)
}

func TestAnUnkeepableLateRiskIsNeverCleared(t *testing.T) {
	e, _, id := flaggedAtPickup(t)
	p, err := e.store.Promises().Get(ctx, promise.ID(id))
	must(t, err)
	_, err = p.MarkUnkeepable(at(22, 19, 41))
	must(t, err)
	must(t, e.store.Promises().Save(ctx, p))
	e.arrived("ld-1", "dep-AUS3-1800", "N-SAU1", at(22, 19, 50))
	e.clock.Set(at(22, 19, 55))
	e.flagLate(100)
	eq(t, "state", e.state(id), "AT_RISK")
	eq(t, "no clear", count(e.eventNames(), "PromiseRiskCleared"), 0)
}

func TestAPathWithACancelledLegIsNotCleared(t *testing.T) {
	e, _, id := flaggedAtPickup(t)
	e.arrived("ld-1", "dep-AUS3-1800", "N-SAU1", at(22, 19, 50))
	d, err := e.store.Network().GetDeparture(ctx, "dep-SAU1-DAU1-2200")
	must(t, err)
	d.Cancelled = true // the read model only: the risk event path is not run
	must(t, e.store.Network().PutDeparture(ctx, d))
	e.clock.Set(at(22, 19, 55))
	e.flagLate(100)
	eq(t, "left to the re-promise", e.state(id), "AT_RISK")
	eq(t, "no clear", count(e.eventNames(), "PromiseRiskCleared"), 0)
}

func TestClearingPagesThroughEveryRecoveredPromise(t *testing.T) {
	e, counter, _ := newLateEnv(t)
	e.confirmedNextDay("ord-2", 1)
	e.confirmedNextDay("ord-3", 1)
	e.clock.Set(at(22, 19, 40))
	eq(t, "three flagged", e.flagLate(1), 3)
	e.arrived("ld-1", "dep-AUS3-1800", "N-SAU1", at(22, 19, 50))
	e.clock.Set(at(22, 19, 55))
	e.flagLate(1)
	eq(t, "every one cleared with a page of one", count(e.eventNames(), "PromiseRiskCleared"), 3)
	eq(t, "metric", counter.cleared, 3)
}

// A carrier-handoff witness (ADR 0026) is never judged by the late-risk sweep,
// so its PREDICTED_LATE flag is not the sweep's to clear either.
func TestACarrierWitnessIsNotClearedByTheSweep(t *testing.T) {
	e, _, id := flaggedAtPickup(t)
	p, err := e.store.Promises().Get(ctx, promise.ID(id))
	must(t, err)
	w := p.Witness()
	w.DeliveryWaveID, w.CarrierID, w.HandoffNodeID = "", "CAR-1", "N-DAU1"
	must(t, p.Rehome(w, p.BookID(), nil))
	must(t, e.store.Promises().Save(ctx, p))
	e.arrived("ld-1", "dep-AUS3-1800", "N-SAU1", at(22, 19, 50))
	e.clock.Set(at(22, 19, 55))
	e.flagLate(100)
	eq(t, "state", e.state(id), "AT_RISK")
	eq(t, "no clear", count(e.eventNames(), "PromiseRiskCleared"), 0)
}
