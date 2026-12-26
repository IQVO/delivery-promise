package promise

import (
	"errors"
	"testing"
	"time"

	"github.com/claudioed/delivery-promise/internal/domain/shared"
)

func released(t *testing.T) *Promise {
	t.Helper()
	return inState(t, StateReleased)
}

func TestAdoptLapsedFromAReleasedHold(t *testing.T) {
	p := released(t)
	v := p.Version()
	evs := mustEvents(t, 1)(p.AdoptLapsed("ord-9", 2, t0.Add(2*time.Hour)))
	e, ok := evs[0].(PromiseAtRisk)
	if !ok || e.Reason != ReasonHoldLapsed || e.OrderID != "ord-9" || e.PromiseID != "prm-1" || !e.DetectedAt.Equal(t0.Add(2*time.Hour)) {
		t.Fatalf("event = %#v", evs[0])
	}
	eq(t, "state", p.State(), StateAtRisk)
	eq(t, "reason", p.AtRiskReason(), ReasonHoldLapsed)
	eq(t, "order", p.OrderID(), "ord-9")
	eq(t, "group", p.GroupNo(), 2)
	eq(t, "version", p.Version(), v+1)
	eq(t, "holds capacity", p.HoldsCapacity(), false)
	eqTime(t, "confirmedAt is when the order was taken in", p.ConfirmedAt(), t0.Add(2*time.Hour))
	got, err := Restore(p.Snapshot())
	if err != nil {
		t.Fatalf("adopted promise does not restore: %v", err)
	}
	eqTime(t, "restored confirmedAt", got.ConfirmedAt(), t0.Add(2*time.Hour))
}

func TestAdoptLapsedReleasesAProvisionalPastItsHoldFirst(t *testing.T) {
	p := provisional(t)
	evs := mustEvents(t, 2)(p.AdoptLapsed("ord-9", 1, t0.Add(15*time.Minute)))
	if r, ok := evs[0].(PromiseReleased); !ok || r.Reason != ReleaseHoldExpired {
		t.Fatalf("first event = %#v", evs[0])
	}
	if a, ok := evs[1].(PromiseAtRisk); !ok || a.Reason != ReasonHoldLapsed {
		t.Fatalf("second event = %#v", evs[1])
	}
	eq(t, "state", p.State(), StateAtRisk)
	eq(t, "holds capacity", p.HoldsCapacity(), false)
}

func TestAdoptLapsedIsIdempotentForTheSameOrderGroup(t *testing.T) {
	p := released(t)
	mustEvents(t, 1)(p.AdoptLapsed("ord-9", 1, t0.Add(2*time.Hour)))
	v := p.Version()
	evs, err := p.AdoptLapsed("ord-9", 1, t0.Add(3*time.Hour))
	if err != nil || len(evs) != 0 || p.Version() != v {
		t.Fatalf("redelivery: %v %v version %d", evs, err, p.Version())
	}
	if _, err := p.AdoptLapsed("ord-8", 1, t0.Add(3*time.Hour)); !errors.Is(err, shared.ErrIllegalTransition) {
		t.Fatalf("another order: %v", err)
	}
	if _, err := p.AdoptLapsed("ord-9", 2, t0.Add(3*time.Hour)); !errors.Is(err, shared.ErrIllegalTransition) {
		t.Fatalf("another group: %v", err)
	}
}

func TestAdoptLapsedRefusals(t *testing.T) {
	if _, err := provisional(t).AdoptLapsed("ord-9", 1, t0.Add(15*time.Minute-time.Nanosecond)); !errors.Is(err, shared.ErrIllegalTransition) {
		t.Errorf("inside the hold: %v", err)
	}
	for _, s := range []State{StateKept, StateBroken, StateCancelled} {
		p := inState(t, s)
		if _, err := p.AdoptLapsed("ord-9", 1, t0.Add(2*time.Hour)); !errors.Is(err, ErrPromiseClosed) || p.State() != s {
			t.Errorf("%s: %v", s, err)
		}
	}
	if _, err := confirmed(t).AdoptLapsed("ord-9", 1, t0.Add(2*time.Hour)); !errors.Is(err, shared.ErrIllegalTransition) {
		t.Errorf("confirmed for another order: %v", err)
	}
	for _, c := range []struct {
		order string
		group int
	}{{"", 1}, {"ord-9", 0}, {"ord-9", shared.MaxLines + 1}} {
		if _, err := released(t).AdoptLapsed(c.order, c.group, t0.Add(2*time.Hour)); !errors.Is(err, shared.ErrValidation) {
			t.Errorf("%q/%d: %v", c.order, c.group, err)
		}
	}
	other := released(t)
	other.releaseReason = "OTHER"
	if _, err := other.AdoptLapsed("ord-9", 1, t0.Add(2*time.Hour)); !errors.Is(err, ErrPromiseClosed) {
		t.Errorf("released for another reason: %v", err)
	}
}

func TestReviseOfAnAdoptedPromiseHoldsCapacityAgain(t *testing.T) {
	p := released(t)
	mustEvents(t, 1)(p.AdoptLapsed("ord-9", 1, t0.Add(2*time.Hour)))
	mustEvents(t, 1)(p.Revise(revising(), t0.Add(3*time.Hour)))
	eq(t, "state", p.State(), StateConfirmed)
	eq(t, "holds capacity", p.HoldsCapacity(), true)
	eq(t, "release reason", p.ReleaseReason(), "")
}

func TestAdoptedPromiseUnkeepableStillRestores(t *testing.T) {
	p := released(t)
	mustEvents(t, 1)(p.AdoptLapsed("ord-9", 1, t0.Add(2*time.Hour)))
	evs := mustEvents(t, 1)(p.MarkUnkeepable(t0.Add(3 * time.Hour)))
	if u, ok := evs[0].(PromiseUnkeepable); !ok || u.Reason != ReasonHoldLapsed || u.GroupNo != 1 {
		t.Fatalf("event = %#v", evs[0])
	}
	if _, err := Restore(p.Snapshot()); err != nil {
		t.Fatal(err)
	}
}

func TestRestoreRefusesAReleaseReasonOnAnActivePromise(t *testing.T) {
	for _, p := range []*Promise{confirmed(t), atRisk(t)} {
		s := p.Snapshot()
		s.ReleaseReason = ReleaseHoldExpired
		if _, err := Restore(s); !errors.Is(err, shared.ErrInvalidSnapshot) {
			t.Errorf("%s with a release reason: %v", s.State, err)
		}
	}
}

func predictedLate(t *testing.T) *Promise {
	t.Helper()
	p := confirmed(t)
	mustEvents(t, 1)(p.FlagAtRisk(ReasonPredictedLate, t0.Add(time.Hour)))
	return p
}

func TestClearRisk(t *testing.T) {
	p := predictedLate(t)
	v := p.Version()
	evs := mustEvents(t, 1)(p.ClearRisk(ReasonPredictedLate, t0.Add(2*time.Hour)))
	e, ok := evs[0].(PromiseRiskCleared)
	if !ok || e.PromiseID != "prm-1" || e.OrderID != "ord-1" || e.GroupNo != 1 || e.ClearedReason != ReasonPredictedLate ||
		!e.ClearedAt.Equal(t0.Add(2*time.Hour)) || e.EventName() != "PromiseRiskCleared" || e.Entity() != "promise" || e.SubjectID() != "prm-1" || e.Version != v+1 {
		t.Fatalf("event = %#v", evs[0])
	}
	eq(t, "state", p.State(), StateConfirmed)
	eq(t, "reason", p.AtRiskReason(), "")
	eq(t, "version", p.Version(), v+1)
	again, err := p.ClearRisk(ReasonPredictedLate, t0.Add(3*time.Hour))
	if err != nil || len(again) != 0 || p.Version() != v+1 {
		t.Fatalf("repeat: %v %v", again, err)
	}
	if _, err := Restore(p.Snapshot()); err != nil {
		t.Fatal(err)
	}
}

func TestClearRiskRefusals(t *testing.T) {
	if _, err := predictedLate(t).ClearRisk("DEPARTURE_CANCELLED", t0.Add(2*time.Hour)); !errors.Is(err, shared.ErrValidation) {
		t.Errorf("other reason argument: %v", err)
	}
	if _, err := atRisk(t).ClearRisk(ReasonPredictedLate, t0.Add(2*time.Hour)); !errors.Is(err, shared.ErrIllegalTransition) {
		t.Errorf("at risk for another reason: %v", err)
	}
	u := predictedLate(t)
	mustEvents(t, 1)(u.MarkUnkeepable(t0.Add(2 * time.Hour)))
	if _, err := u.ClearRisk(ReasonPredictedLate, t0.Add(3*time.Hour)); !errors.Is(err, shared.ErrIllegalTransition) || u.State() != StateAtRisk {
		t.Errorf("unkeepable: %v", err)
	}
	if _, err := provisional(t).ClearRisk(ReasonPredictedLate, t0.Add(time.Minute)); !errors.Is(err, shared.ErrIllegalTransition) {
		t.Errorf("provisional: %v", err)
	}
	for _, s := range []State{StateKept, StateBroken, StateReleased, StateCancelled} {
		if _, err := inState(t, s).ClearRisk(ReasonPredictedLate, t0.Add(2*time.Hour)); !errors.Is(err, ErrPromiseClosed) {
			t.Errorf("%s: %v", s, err)
		}
	}
}

func TestASecondRiskReplacesPredictedLate(t *testing.T) {
	p := predictedLate(t)
	v := p.Version()
	eq(t, "takes the new risk", p.TakesRisk("NODE_UNSOURCEABLE"), true)
	evs := mustEvents(t, 1)(p.FlagAtRisk("NODE_UNSOURCEABLE", t0.Add(2*time.Hour)))
	if e, ok := evs[0].(PromiseAtRisk); !ok || e.Reason != "NODE_UNSOURCEABLE" {
		t.Fatalf("event = %#v", evs[0])
	}
	eq(t, "state", p.State(), StateAtRisk)
	eq(t, "reason", p.AtRiskReason(), "NODE_UNSOURCEABLE")
	eq(t, "version", p.Version(), v+1)
	if _, err := p.ClearRisk(ReasonPredictedLate, t0.Add(3*time.Hour)); !errors.Is(err, shared.ErrIllegalTransition) {
		t.Fatalf("the replaced risk is not clearable: %v", err)
	}
}

func TestARiskIsNotReplacedOtherwise(t *testing.T) {
	late := predictedLate(t)
	eq(t, "the same reason again", late.TakesRisk(ReasonPredictedLate), false)
	if _, err := late.FlagAtRisk(ReasonPredictedLate, t0.Add(2*time.Hour)); !errors.Is(err, shared.ErrIllegalTransition) {
		t.Errorf("PREDICTED_LATE again: %v", err)
	}
	other := atRisk(t) // DEPARTURE_CANCELLED
	eq(t, "another risk on a real risk", other.TakesRisk("NODE_UNSOURCEABLE"), false)
	if _, err := other.FlagAtRisk("NODE_UNSOURCEABLE", t0.Add(2*time.Hour)); !errors.Is(err, shared.ErrIllegalTransition) || other.AtRiskReason() != "DEPARTURE_CANCELLED" {
		t.Errorf("a real risk is kept: %v", err)
	}
	eq(t, "a confirmed promise takes a risk", confirmed(t).TakesRisk("NODE_UNSOURCEABLE"), true)
	eq(t, "a provisional one does not", provisional(t).TakesRisk("NODE_UNSOURCEABLE"), false)
}

func TestTheDisruptionRiskPrecedenceAndClearing(t *testing.T) {
	flagged := func() *Promise {
		p := confirmed(t)
		mustEvents(t, 1)(p.FlagAtRisk(ReasonDisruption, t0.Add(time.Hour)))
		return p
	}
	eq(t, "not by itself", flagged().TakesRisk(ReasonDisruption), false)
	eq(t, "not by PREDICTED_LATE", flagged().TakesRisk(ReasonPredictedLate), false)
	eq(t, "by a harder reason", flagged().TakesRisk("BOOKING_FAILED"), true)
	eq(t, "it replaces PREDICTED_LATE", predictedLate(t).TakesRisk(ReasonDisruption), true)
	p := flagged()
	if _, err := p.ClearRisk(ReasonPredictedLate, t0.Add(2*time.Hour)); !errors.Is(err, shared.ErrIllegalTransition) {
		t.Fatalf("cleared as late: %v", err)
	}
	evs := mustEvents(t, 1)(p.ClearRisk(ReasonDisruption, t0.Add(2*time.Hour)))
	if e, ok := evs[0].(PromiseRiskCleared); !ok || e.ClearedReason != ReasonDisruption {
		t.Fatalf("event = %#v", evs[0])
	}
	eq(t, "state", p.State(), StateConfirmed)
}
