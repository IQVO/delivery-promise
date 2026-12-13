package usecases_test

import (
	"testing"
	"time"

	"github.com/claudioed/delivery-promise/internal/application/usecases"
	"github.com/claudioed/delivery-promise/internal/domain/promise"
)

// placeLate makes a promise, lets its hold lapse (released by the sweep when
// sweep is true) and places an order on it.
func placeLate(t *testing.T, e *env, sweep bool) (promiseID, bookID string) {
	t.Helper()
	p := e.make(offerOf(t, e.quote(), "TWO_DAY").OfferID).Promise
	e.clock.Advance(time.Hour)
	if sweep {
		n, err := e.svc.ReleaseExpiredHolds(ctx, 10)
		must(t, err)
		eq(t, "released", n, 1)
	}
	bookID = e.bookIDOf(p.PromiseID)
	if sweep {
		held := e.bookOf(bookID)
		eq(t, "hold given back", held.Provisional()+held.Confirmed(), 0)
	}
	must(t, e.svc.OnCustomerOrderPlaced(ctx, e.meta("CustomerOrderPlaced"), usecases.CustomerOrderPlaced{OrderID: "ord-9", Groups: []usecases.OrderGroup{{GroupNo: 1, PromiseID: p.PromiseID}}}))
	return p.PromiseID, bookID
}

func (e *env) bookIDOf(id string) string {
	e.t.Helper()
	p, err := e.store.Promises().Get(ctx, promise.ID(id))
	must(e.t, err)
	return p.BookID()
}

func TestAnOrderOnAReleasedHoldIsAdoptedAndBooksCapacity(t *testing.T) {
	for _, sweep := range []bool{true, false} {
		e := newEnv(t)
		id, _ := placeLate(t, e, sweep)
		got, err := e.svc.GetPromise(ctx, id)
		must(t, err)
		eq(t, "revised back to CONFIRMED", got.State, "CONFIRMED")
		eq(t, "order", got.OrderID, "ord-9")
		eq(t, "one revision", len(got.Revisions), 1)
		eq(t, "flagged HOLD_LAPSED once", count(e.eventNames(), "PromiseAtRisk"), 1)
		eq(t, "released once", count(e.eventNames(), "PromiseReleased"), 1)
		p, err := e.store.Promises().Get(ctx, promise.ID(id))
		must(t, err)
		eq(t, "holds capacity", p.HoldsCapacity(), true)
		b := e.bookOf(p.BookID())
		eq(t, "the new witness book carries one confirmed hold", b.Confirmed(), 1)
		eq(t, "and no provisional one", b.Provisional(), 0)
	}
}

func TestARedeliveredOrderOnALapsedHoldChangesNothing(t *testing.T) {
	e := newEnv(t)
	id, _ := placeLate(t, e, true)
	before := len(e.eventNames())
	must(t, e.svc.OnCustomerOrderPlaced(ctx, e.meta("CustomerOrderPlaced"), usecases.CustomerOrderPlaced{OrderID: "ord-9", Groups: []usecases.OrderGroup{{GroupNo: 1, PromiseID: id}}}))
	eq(t, "no new event", len(e.eventNames()), before)
}

func TestAnOrderOnACancelledPromiseIsStillOnlyLogged(t *testing.T) {
	e := newEnv(t)
	p := e.make(offerOf(t, e.quote(), "NEXT_DAY").OfferID).Promise
	_, err := e.svc.ConfirmPromise(ctx, p.PromiseID, "ord-1", 1)
	must(t, err)
	must(t, e.svc.CancelPromises(ctx, "ord-1", nil, "CUSTOMER_REQUEST"))
	must(t, e.svc.OnCustomerOrderPlaced(ctx, e.meta("CustomerOrderPlaced"), usecases.CustomerOrderPlaced{OrderID: "ord-2", Groups: []usecases.OrderGroup{{GroupNo: 1, PromiseID: p.PromiseID}}}))
	got, _ := e.svc.GetPromise(ctx, p.PromiseID)
	eq(t, "still cancelled", got.State, "CANCELLED")
	eq(t, "no risk raised", count(e.eventNames(), "PromiseAtRisk"), 0)
}

func TestAnAdoptedPromiseWithNoPathIsUnkeepableAndCancelsWithoutCapacity(t *testing.T) {
	e := newEnv(t)
	p := e.make(offerOf(t, e.quote(), "TWO_DAY").OfferID).Promise
	quoted := e.bookIDOf(p.PromiseID)
	e.clock.Advance(time.Hour)
	// no path is left: the only node that stocks the item has none any more
	must(t, e.svc.OnListingAvailabilityChanged(ctx, e.meta("ListingAvailabilityChanged"), usecases.ListingAvailabilityChanged{
		ListingID: "lst-1", CatalogItemID: "ci-1001", NodeID: "N-AUS3", AvailableQty: 0, AsOf: at(22, 15, 0),
	}))
	must(t, e.svc.OnCustomerOrderPlaced(ctx, e.meta("CustomerOrderPlaced"), usecases.CustomerOrderPlaced{OrderID: "ord-9", Groups: []usecases.OrderGroup{{GroupNo: 1, PromiseID: p.PromiseID}}}))
	got, err := e.svc.GetPromise(ctx, p.PromiseID)
	must(t, err)
	eq(t, "stays AT_RISK", got.State, "AT_RISK")
	eq(t, "reason", got.AtRiskReason, usecases.ReasonHoldLapsed)
	eq(t, "PromiseUnkeepable raised", count(e.eventNames(), "PromiseUnkeepable"), 1)
	// the sweeper retries and raises nothing more
	_, err = e.svc.RepriceAtRisk(ctx, 10)
	must(t, err)
	eq(t, "raised once", count(e.eventNames(), "PromiseUnkeepable"), 1)
	must(t, e.svc.OnCustomerOrderCancelled(ctx, e.meta("CustomerOrderCancelled"), usecases.CustomerOrderCancelled{OrderID: "ord-9"}))
	got, err = e.svc.GetPromise(ctx, p.PromiseID)
	must(t, err)
	eq(t, "cancelled", got.State, "CANCELLED")
	b := e.bookOf(quoted)
	eq(t, "the quoted book is not touched (no underflow)", b.Provisional()+b.Confirmed(), 0)
}
