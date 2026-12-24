package usecases_test

import (
	"testing"

	"github.com/claudioed/delivery-promise/internal/application/usecases"
	"github.com/claudioed/delivery-promise/internal/domain/promise"
)

// An order placed after the hold lapsed (ADR 0033) nets its units like any
// confirmed order: from the instant the order was taken in, not from the
// lapsed hold deadline that came before the order existed (ADR 0015).
func TestAnAdoptedPromiseNetsItsUnitsFromTheAdoption(t *testing.T) {
	e := newEnv(t)
	p := e.make(offerOf(t, e.quote(), "TWO_DAY").OfferID).Promise
	e.clock.Set(at(22, 15, 20)) // the hold lapsed at 14:20, the order comes in an hour later
	must(t, e.svc.OnCustomerOrderPlaced(ctx, e.meta("CustomerOrderPlaced"), usecases.CustomerOrderPlaced{OrderID: "ord-9", Groups: []usecases.OrderGroup{{GroupNo: 1, PromiseID: p.PromiseID}}}))
	got, err := e.store.Promises().Get(ctx, promise.ID(p.PromiseID))
	must(t, err)
	eq(t, "adopted and revised", got.State(), promise.StateConfirmed)
	if !got.ConfirmedAt().Equal(at(22, 15, 20)) {
		t.Fatalf("confirmedAt = %v, want the adoption instant", got.ConfirmedAt())
	}
	// 16:30: past holdExpiresAt + the reservation lag (16:20), still inside
	// adoption + lag (17:20). The figure predates the warehouse reserving
	// ord-9, so the two units stay netted.
	e.clock.Set(at(22, 16, 35))
	e.feed(2, at(22, 16, 30))
	eq(t, "a figure older than the adoption plus the lag still nets the order", e.anyTierPromisesTwoUnits(), false)
	// a figure computed after adoption + lag accounts for the order: trusted again
	e.clock.Set(at(22, 17, 25))
	e.feed(2, at(22, 17, 21))
	eq(t, "a figure newer than adoption plus the lag is trusted", e.anyTierPromisesTwoUnits(), true)
}

// anyTierPromisesTwoUnits reports whether a fresh quote for ci-1001 x2 has an
// offer on any tier (late in the day NEXT_DAY is past its order deadline).
func (e *env) anyTierPromisesTwoUnits() bool {
	e.t.Helper()
	q := e.quote()
	return len(q.Offers) > 0
}
