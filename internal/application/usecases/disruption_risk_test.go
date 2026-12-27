package usecases_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/claudioed/delivery-promise/internal/application/usecases"
	"github.com/claudioed/delivery-promise/internal/domain/policy"
	"github.com/claudioed/delivery-promise/internal/domain/shared"
)

func (e *env) disruptions(value string) {
	e.t.Helper()
	_, err := e.svc.PublishPromisePolicy(ctx, policy.Input{
		OfferTTLMinutes: 10, HoldTTLMinutes: 15, PackagesPerOrder: 1, SharePercent: 100, Disruptions: value,
	})
	must(e.t, err)
}

// disrupt declares a disruption from now for 48 hours.
func (e *env) disrupt(f usecases.DisruptionForecast) {
	e.t.Helper()
	if f.StartsAt.IsZero() {
		f.StartsAt, f.EndsAt = e.clock.Now(), e.clock.Now().Add(48*time.Hour)
	}
	if f.Revision == 0 {
		f.Revision = 1
	}
	must(e.t, e.svc.OnDisruptionForecast(ctx, e.meta("DisruptionDeclared"), f))
}

func (e *env) sweepDisruptions(limit int) int {
	e.t.Helper()
	n, err := e.svc.SweepDisruptions(ctx, limit)
	must(e.t, err)
	return n
}

func newDisruptedEnv(t *testing.T) *env {
	t.Helper()
	e := newEnv(t)
	e.svc.Disruptions = e.store.Disruptions()
	e.wave("W-DAU1-1024-B", at(24, 6, 0), at(24, 9, 0), at(24, 21, 0), 320)
	e.disruptions(policy.DisruptionsApply)
	return e
}

func lane2(id string, minutes int) usecases.DisruptionForecast {
	return usecases.DisruptionForecast{DisruptionID: id, LaneIDs: []string{"lane-2"}, ExpectedDelayMinutes: minutes}
}

func TestSweepDisruptionsPagesThroughEveryPromiseAndClearsThemAll(t *testing.T) {
	e := newDisruptedEnv(t)
	a, b, c := e.confirmedNextDay("ord-1", 1), e.confirmedNextDay("ord-2", 1), e.confirmedNextDay("ord-3", 1)
	eq(t, "no disruption yet", e.sweepDisruptions(1), 0)
	e.disrupt(lane2("d-1", 720))
	eq(t, "flagged", e.sweepDisruptions(1), 3)
	eq(t, "flagged once", e.sweepDisruptions(1), 0)
	n, err := e.svc.RepriceAtRisk(ctx, 10)
	must(t, err)
	eq(t, "all held", n, 0)
	e.disruptions(policy.DisruptionsOff)
	eq(t, "switched off: cleared", e.sweepDisruptions(1), 3)
	for _, id := range []string{a, b, c} {
		eq(t, "state", e.state(id), "CONFIRMED")
	}
	eq(t, "off flags nothing", e.sweepDisruptions(10), 0)
}

func TestADisruptionRiskIsRePromisedOnceItsWindowPassed(t *testing.T) {
	e := newDisruptedEnv(t)
	e.confirmedNextDay("ord-1", 1)
	e.disrupt(lane2("d-1", 720))
	eq(t, "flagged", e.sweepDisruptions(10), 1)
	e.clock.Set(at(23, 21, 0))
	eq(t, "not cleared", e.sweepDisruptions(10), 0)
	n, err := e.svc.RepriceAtRisk(ctx, 10)
	must(t, err)
	eq(t, "re-promised or unkeepable", n, 1)
	eq(t, "no clearing", count(e.eventNames(), "PromiseRiskCleared"), 0)
}

func TestADisruptionReplacesPredictedLate(t *testing.T) {
	e := newDisruptedEnv(t)
	e.svc.LateRisk = &lateRiskCounter{}
	id := e.confirmedNextDay("ord-1", 1)
	e.clock.Set(at(22, 19, 40))
	eq(t, "late", e.flagLate(10), 1)
	e.disrupt(lane2("d-1", 720))
	eq(t, "upgraded", e.sweepDisruptions(10), 1)
	eq(t, "reason", e.reason(id), "DISRUPTION")
}

func TestARegionAStationAndAHandlingNodeFlagAPromise(t *testing.T) {
	for name, scope := range map[string]usecases.DisruptionForecast{
		"region":  {DisruptionID: "d", RegionIDs: []string{"R-SC"}, ExpectedDelayMinutes: 720},
		"fc":      {DisruptionID: "d", NodeIDs: []string{"N-AUS3"}, ExpectedDelayMinutes: 720},
		"station": {DisruptionID: "d", NodeIDs: []string{"N-DAU1"}, ExpectedDelayMinutes: 720},
	} {
		e := newDisruptedEnv(t)
		e.confirmedNextDay("ord-1", 1)
		e.disrupt(scope)
		eq(t, name, e.sweepDisruptions(10), 1)
	}
}

func TestANominalPromiseIsFlaggedByANodeDisruption(t *testing.T) {
	e := newDisruptedEnv(t)
	must(t, e.svc.OnDepartureCancelled(ctx, e.meta("DepartureCancelled"), usecases.DepartureCancelled{DepartureID: "dep-AUS3-1800"}))
	res := e.quote(shared.TierStandard)
	eq(t, "basis", res.Offers[0].Basis, "NOMINAL")
	p, err := e.svc.MakePromise(ctx, usecases.MakePromiseCommand{OfferID: res.Offers[0].OfferID, Lines: []shared.Line{{CatalogItemID: "ci-1001", Quantity: 2}}})
	must(t, err)
	id := p.Promise.PromiseID
	_, err = e.svc.ConfirmPromise(ctx, id, "ord-1", 1)
	must(t, err)
	e.disrupt(usecases.DisruptionForecast{DisruptionID: "d-0", NodeIDs: []string{"N-AUS3"}, ExpectedDelayMinutes: 1})
	eq(t, "a minute fits the next day", e.sweepDisruptions(10), 0)
	e.disrupt(usecases.DisruptionForecast{DisruptionID: "d-1", NodeIDs: []string{"N-AUS3"}, ExpectedDelayMinutes: 1440})
	eq(t, "a day does not", e.sweepDisruptions(10), 1)
	quoted := e.quote(shared.TierStandard)
	eq(t, "quoted a day later", quoted.Offers[0].Window.Latest, res.Offers[0].Window.Latest.Add(24*time.Hour))
}

func TestAJudgementOfADisruptedPromiseIsNotCalibrationEvidence(t *testing.T) {
	for _, disrupted := range []bool{false, true} {
		e := newDisruptedEnv(t)
		id := e.confirmedNextDay("ord-1", 1)
		if disrupted {
			e.disrupt(lane2("d-1", 60))
		}
		must(t, e.svc.OnFulfillmentLocked(ctx, e.meta("FulfillmentLocked"), usecases.FulfillmentLocked{AssignmentID: "a-1", OrderID: "ord-1", GroupNo: 1, PromiseID: id, NodeID: "N-AUS3"}))
		must(t, e.svc.OnFulfillmentShipped(ctx, e.meta("FulfillmentShipped"), usecases.FulfillmentShipped{AssignmentID: "a-1", TrackingNumbers: []string{"T-1"}}))
		must(t, e.svc.OnPackageDelivered(ctx, e.meta("PackageDelivered"), usecases.PackageDelivered{TrackingNumber: "T-1", DeliveredAt: at(23, 12, 0)}))
		eq(t, "judged", e.state(id), "KEPT")
		segments, err := e.store.Calibration().Segments(ctx, 28, at(24, 0, 0))
		must(t, err)
		eq(t, "no sample when disrupted", len(segments) == 0, disrupted)
	}
}

func TestDisruptionFactsAreRefusedWhenUnusable(t *testing.T) {
	e := newDisruptedEnv(t)
	good := lane2("d-1", 60)
	good.Revision, good.StartsAt, good.EndsAt = 1, at(22, 0, 0), at(23, 0, 0)
	for name, mutate := range map[string]func(*usecases.DisruptionForecast){
		"no revision": func(f *usecases.DisruptionForecast) { f.Revision = 0 },
		"no start":    func(f *usecases.DisruptionForecast) { f.StartsAt = time.Time{} },
		"empty span":  func(f *usecases.DisruptionForecast) { f.EndsAt = f.StartsAt },
		"no delay":    func(f *usecases.DisruptionForecast) { f.ExpectedDelayMinutes = 0 },
		"long delay":  func(f *usecases.DisruptionForecast) { f.ExpectedDelayMinutes = 20161 },
	} {
		f := good
		mutate(&f)
		if err := e.svc.OnDisruptionForecast(ctx, e.meta("DisruptionDeclared"), f); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	if err := e.svc.OnDisruptionEnded(ctx, e.meta("DisruptionEnded"), usecases.DisruptionEnded{DisruptionID: "d-1"}); err == nil {
		t.Error("an ending without endedAt accepted")
	}
	good.ExpectedDelayMinutes = 20160
	must(t, e.svc.OnDisruptionForecast(ctx, e.meta("DisruptionDeclared"), good))
}

func TestWithoutTheReadModelNothingHappens(t *testing.T) {
	e := newEnv(t)
	eq(t, "sweep", e.sweepDisruptions(10), 0)
	must(t, e.svc.OnDisruptionEnded(ctx, e.meta("DisruptionEnded"), usecases.DisruptionEnded{DisruptionID: "d", EndedAt: at(22, 14, 0)}))
}

// A carrier witness has no wave: a promise quoted with the delay already in its
// window is not flagged for it, a longer delay is.
func TestACarrierPromiseIsFlaggedOnlyBeyondItsWindow(t *testing.T) {
	e := newDisruptedEnv(t)
	var area usecases.ServiceAreaAssigned
	must(t, json.Unmarshal([]byte(`{"postalPrefix":"787","deliveryStationNodeId":"N-DAU1","regionId":"R-SC","assignmentVersion":2,
		"deliveryMode":"CARRIER_HANDOFF","carriers":[{"carrierId":"c-x","handoffNodeId":"N-DAU1","costPerPackageCents":500,"transitMinutes":600}]}`), &area))
	must(t, e.svc.OnServiceAreaAssigned(ctx, e.meta("ServiceAreaAssigned"), area))
	e.disrupt(lane2("d-1", 2880))
	res := e.quote(shared.TierStandard)
	p, err := e.svc.MakePromise(ctx, usecases.MakePromiseCommand{OfferID: res.Offers[0].OfferID, Lines: []shared.Line{{CatalogItemID: "ci-1001", Quantity: 2}}})
	must(t, err)
	_, err = e.svc.ConfirmPromise(ctx, p.Promise.PromiseID, "ord-1", 1)
	must(t, err)
	eq(t, "quoted with the delay", e.sweepDisruptions(10), 0)
	longer := lane2("d-1", 4320)
	longer.Revision = 2
	e.disrupt(longer)
	eq(t, "a longer one misses", e.sweepDisruptions(10), 1)
}
