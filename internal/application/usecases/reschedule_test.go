package usecases_test

import (
	"testing"

	"github.com/claudioed/delivery-promise/internal/application/usecases"
)

func (e *env) applyChange(id, orderID string, groupNo int, day string) {
	e.t.Helper()
	must(e.t, e.svc.OnDeliveryChangeApplied(ctx, e.meta("DeliveryChangeApplied"), usecases.DeliveryChangeApplied{
		ChangeID: "c-1", OrderID: orderID, GroupNo: groupNo, PromiseID: id, NotBeforeDate: day,
	}))
}

func TestARescheduleTakesTheWaveOfTheDay(t *testing.T) {
	e := newEnv(t)
	id := e.confirmedNextDay("ord-1", 1)
	e.wave("W-DAU1-1025", at(25, 6, 0), at(25, 10, 0), at(25, 18, 0), 320)
	before, err := e.svc.GetPromise(ctx, id)
	must(t, err)
	books := e.store.Counts()

	e.applyChange(id, "ord-1", 1, "2026-10-25")

	got, err := e.svc.GetPromise(ctx, id)
	must(t, err)
	if !got.Terms.DeliverByEarliest.Equal(at(25, 10, 0)) || !got.Terms.DeliverByLatest.Equal(at(25, 18, 0)) ||
		got.WitnessPath.DeliveryWaveID != "W-DAU1-1025" || !got.Terms.ShipBy.Equal(before.Terms.ShipBy) || got.Terms.Tier != before.Terms.Tier {
		t.Fatalf("promise = %+v / %+v", got.Terms, got.WitnessPath)
	}
	if after := e.store.Counts(); after.Books != books.Books {
		t.Fatalf("books moved: %+v -> %+v", books, after)
	}
}

func TestARescheduleShiftsTheClockWindowWhenTheWaveVanished(t *testing.T) {
	e := newEnv(t)
	id := e.confirmedNextDay("ord-1", 1)
	before, err := e.svc.GetPromise(ctx, id)
	must(t, err)

	e.applyChange(id, "ord-1", 1, "2026-10-26")

	got, err := e.svc.GetPromise(ctx, id)
	must(t, err)
	if !got.Terms.DeliverByEarliest.Equal(before.Terms.DeliverByEarliest.AddDate(0, 0, 3)) ||
		!got.Terms.DeliverByLatest.Equal(before.Terms.DeliverByLatest.AddDate(0, 0, 3)) ||
		got.WitnessPath.DeliveryWaveID != before.WitnessPath.DeliveryWaveID {
		t.Fatalf("promise = %+v, was %+v", got.Terms, before.Terms)
	}
}

func TestAChangeForAnotherOrderGroupOrPromiseChangesNothing(t *testing.T) {
	e := newEnv(t)
	id := e.confirmedNextDay("ord-1", 1)
	e.applyChange(id, "ord-2", 1, "2026-10-26")
	e.applyChange(id, "ord-1", 2, "2026-10-26")
	e.applyChange("prm-nope", "ord-1", 1, "2026-10-26")
	got, err := e.svc.GetPromise(ctx, id)
	must(t, err)
	if len(got.Revisions) != 0 {
		t.Fatalf("revisions = %+v", got.Revisions)
	}
}

func TestARescheduledPromiseIsNotACalibrationSample(t *testing.T) {
	e := newEnv(t)
	id := e.confirmedNextDay("ord-1", 1)
	e.applyChange(id, "ord-1", 1, "2026-10-24")
	e.applyChange(id, "ord-1", 1, "2026-10-24") // a second answer for the same day
	lockAndShip(t, e, id, "TRK-1")
	must(t, e.svc.OnPackageDelivered(ctx, e.meta("PackageDelivered"), usecases.PackageDelivered{TrackingNumber: "TRK-1", DeliveredAt: at(24, 12, 0)}))
	got, err := e.svc.GetPromise(ctx, id)
	must(t, err)
	if got.State != "KEPT" || len(got.Revisions) != 1 {
		t.Fatalf("state = %s, revisions = %d: judged on the new window", got.State, len(got.Revisions))
	}
	if s := e.segments(); len(s) != 0 {
		t.Fatalf("segments = %v", s)
	}
}
