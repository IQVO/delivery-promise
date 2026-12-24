package usecases_test

import (
	"bytes"
	"log/slog"
	"strings"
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

func TestTheDeadPromiseWarningSaysWhyTheAdoptionWasRefused(t *testing.T) {
	e := newEnv(t)
	var logs bytes.Buffer
	e.svc.Logger = slog.New(slog.NewTextHandler(&logs, nil))
	p := e.make(offerOf(t, e.quote(), "NEXT_DAY").OfferID).Promise
	_, err := e.svc.ConfirmPromise(ctx, p.PromiseID, "ord-1", 1)
	must(t, err)
	must(t, e.svc.CancelPromises(ctx, "ord-1", nil, "CUSTOMER_REQUEST"))
	must(t, e.svc.OnCustomerOrderPlaced(ctx, e.meta("CustomerOrderPlaced"), usecases.CustomerOrderPlaced{OrderID: "ord-2", Groups: []usecases.OrderGroup{{GroupNo: 1, PromiseID: p.PromiseID}}}))
	line := logs.String()
	if !strings.Contains(line, "order placed on a dead promise") || !strings.Contains(line, "AdoptLapsed") {
		t.Fatalf("the warning names the confirm error, not the refused adoption: %s", line)
	}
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

// requireBooksMatchPromises checks the capacity invariant over the books seen
// so far: a book's confirmed count is the active promises on it that hold
// capacity, its provisional count the PROVISIONAL promises on it.
func (e *env) requireBooksMatchPromises(step string, ids []string, books map[string]bool) {
	e.t.Helper()
	wantConfirmed, wantProvisional := map[string]int{}, map[string]int{}
	for _, id := range ids {
		p, err := e.store.Promises().Get(ctx, promise.ID(id))
		must(e.t, err)
		books[p.BookID()] = true
		switch {
		case p.State() == promise.StateProvisional:
			wantProvisional[p.BookID()]++
		case p.State().Active() && p.HoldsCapacity():
			wantConfirmed[p.BookID()]++
		}
	}
	for id := range books {
		b := e.bookOf(id)
		if b.Confirmed() != wantConfirmed[id] || b.Provisional() != wantProvisional[id] {
			e.t.Fatalf("%s: book %s confirmed=%d (want %d) provisional=%d (want %d)", step, id, b.Confirmed(), wantConfirmed[id], b.Provisional(), wantProvisional[id])
		}
	}
}

// A FulfillmentLocked on another node for an adopted promise that was never
// revised moves no charge: it holds none. The re-promise books the locked node,
// and the cancel gives back exactly what was booked.
func TestAnUnrevisedAdoptedPromiseLockedElsewhereMovesNoCharge(t *testing.T) {
	e := newEnv(t)
	bystander := e.confirmedNextDay("ord-1", 1)
	id := e.make(offerOf(t, e.quote(), "TWO_DAY").OfferID).Promise.PromiseID
	ids, books := []string{bystander, id}, map[string]bool{"N-AUS3:dep-AUS3-1800": true}
	e.requireBooksMatchPromises("start", ids, books)
	e.clock.Advance(time.Hour)
	steps := []struct {
		name string
		do   func()
	}{
		{"release sweep", func() { _, err := e.svc.ReleaseExpiredHolds(ctx, 10); must(t, err) }},
		{"no stock left at the quoted node", func() {
			must(t, e.svc.OnListingAvailabilityChanged(ctx, e.meta("ListingAvailabilityChanged"), usecases.ListingAvailabilityChanged{
				ListingID: "lst-1", CatalogItemID: "ci-1001", NodeID: "N-AUS3", AvailableQty: 0, AsOf: at(22, 15, 0),
			}))
		}},
		{"order placed: adopted, unkeepable", func() {
			must(t, e.svc.OnCustomerOrderPlaced(ctx, e.meta("CustomerOrderPlaced"), usecases.CustomerOrderPlaced{OrderID: "ord-9", Groups: []usecases.OrderGroup{{GroupNo: 1, PromiseID: id}}}))
			eq(t, "unkeepable", count(e.eventNames(), "PromiseUnkeepable"), 1)
		}},
		{"a second fulfillment center", e.seedSecondFulfillmentCenter},
		{"locked on the other node", func() {
			must(t, e.svc.OnFulfillmentLocked(ctx, e.meta("FulfillmentLocked"), usecases.FulfillmentLocked{
				AssignmentID: "asg-9", OrderID: "ord-9", GroupNo: 1, PromiseID: id, NodeID: "N-DFW7", PickupDepartureID: "dep-DFW7-1800",
			}))
		}},
		{"reprice", func() { _, err := e.svc.RepriceAtRisk(ctx, 10); must(t, err) }},
		{"order cancelled", func() {
			must(t, e.svc.OnCustomerOrderCancelled(ctx, e.meta("CustomerOrderCancelled"), usecases.CustomerOrderCancelled{OrderID: "ord-9"}))
		}},
	}
	for _, s := range steps {
		s.do()
		e.requireBooksMatchPromises(s.name, ids, books)
	}
	eq(t, "cancelled", e.state(id), "CANCELLED")
	eq(t, "bystander untouched", e.state(bystander), "CONFIRMED")
}
