package usecases_test

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/claudioed/delivery-promise/internal/adapters/kafka/cloudevents"
	outkafka "github.com/claudioed/delivery-promise/internal/adapters/outbound/kafka"
	"github.com/claudioed/delivery-promise/internal/application/ports"
	"github.com/claudioed/delivery-promise/internal/application/usecases"
	"github.com/claudioed/delivery-promise/internal/domain/book"
	"github.com/claudioed/delivery-promise/internal/domain/offer"
	"github.com/claudioed/delivery-promise/internal/domain/promise"
	"github.com/claudioed/delivery-promise/internal/domain/shared"
)

// The application model: the main use cases of the promise side (quote, make, confirm, cancel, and the two clock
// sweeps) run over the in-memory adapters against a model of offers, promises, books and the outbox written from the
// use-case documentation. The default policy (v0) holds an offer 10 minutes and a promise 15.
const (
	svcmOfferTTL = 10 * time.Minute
	svcmHoldTTL  = 15 * time.Minute
	// svcmClockBudget keeps the clock well before the 18:00 pickup's hold deadline, so every quote finds the
	// worked-example path and the model never has to predict the search.
	svcmClockBudget = 70 * time.Minute
	svcmMaxQuotes   = 4
	svcmUnknownID   = "zz-unknown"
)

type svcmOffer struct {
	id, state string
	expires   time.Time
}

type svcmPromise struct {
	id, offer, state, order, book string
	group                         int
	hold                          time.Time
}

// svcmEvent is what the model expects on the outbox: the event name, its CloudEvents entity and its subject.
type svcmEvent struct{ name, entity, subject string }

type svcmBook struct{ prov, conf int }

type serviceModel struct {
	e        *env
	start    time.Time
	quotes   int
	offers   []*svcmOffer
	promises []*svcmPromise
	books    map[string]*svcmBook
	events   []svcmEvent
	checked  int
	label    string
	seen     map[string]int
}

func (m *serviceModel) now() time.Time { return m.e.clock.Now().UTC() }

func (m *serviceModel) offerByID(id string) *svcmOffer {
	for _, o := range m.offers {
		if o.id == id {
			return o
		}
	}
	return nil
}

func (m *serviceModel) promiseByID(id string) *svcmPromise {
	for _, p := range m.promises {
		if p.id == id {
			return p
		}
	}
	return nil
}

func (m *serviceModel) promiseOfOffer(id string) *svcmPromise {
	for _, p := range m.promises {
		if p.offer == id {
			return p
		}
	}
	return nil
}

// fail reports the error a use case must answer with: nil = accepted.
func svcmExpect(t *rapid.T, name string, err, want error) bool {
	t.Helper()
	switch {
	case want != nil && !errors.Is(err, want):
		t.Fatalf("%s: got %v, want %v", name, err, want)
	case want == nil && err != nil:
		t.Fatalf("%s: %v", name, err)
	}
	return want == nil
}

func (m *serviceModel) quote(t *rapid.T) {
	if m.quotes >= svcmMaxQuotes {
		return
	}
	m.quotes++
	res, err := m.e.svc.QuoteDeliveryOffers(ctx, usecases.QuoteCommand{DestinationPostalPrefix: "787", Lines: lines()})
	if err != nil || len(res.Offers) == 0 {
		t.Fatalf("quote at %s: %v, %d offers", m.now(), err, len(res.Offers))
	}
	for _, o := range res.Offers {
		if m.offerByID(o.OfferID) != nil || o.State != string(offer.StateQuoted) || !o.ExpiresAt.After(m.now()) || o.ExpiresAt.After(m.now().Add(svcmOfferTTL)) {
			t.Fatalf("quote returned offer %s (state %s, expires %s at %s); want a fresh QUOTED offer inside the TTL", o.OfferID, o.State, o.ExpiresAt, m.now())
		}
		m.offers = append(m.offers, &svcmOffer{id: o.OfferID, state: string(offer.StateQuoted), expires: o.ExpiresAt})
		m.events = append(m.events, svcmEvent{"DeliveryOfferQuoted", "deliveryoffer", o.OfferID})
	}
	m.label = "quote"
}

// predictMake is what MakePromise must answer for offer o (nil = unknown id) with the right or the wrong lines.
func (m *serviceModel) predictMake(o *svcmOffer, rightLines bool) (replay *svcmPromise, want error) {
	switch {
	case o == nil:
		return nil, ports.ErrNotFound
	case o.state == string(offer.StateConsumed) && rightLines:
		return m.promiseOfOffer(o.id), nil
	case !rightLines:
		return nil, shared.ErrValidation
	case o.state != string(offer.StateQuoted) || !m.now().Before(o.expires):
		return nil, offer.ErrOfferNotQuotable
	}
	return nil, nil
}

func (m *serviceModel) makePromise(t *rapid.T, o *svcmOffer, id string, rightLines bool) {
	ls := lines()
	if !rightLines {
		ls[0].Quantity++
	}
	res, err := m.e.svc.MakePromise(ctx, usecases.MakePromiseCommand{OfferID: id, Lines: ls})
	replay, want := m.predictMake(o, rightLines)
	if !svcmExpect(t, "make "+id, err, want) {
		m.label = "make:refused"
		return
	}
	if replay != nil {
		if res.Created || res.Promise.PromiseID != replay.id || res.Promise.State != replay.state {
			t.Fatalf("a replayed make of %s answered %+v, want promise %s in %s and not created", id, res, replay.id, replay.state)
		}
		m.label = "make:replay"
		return
	}
	if !res.Created || m.promiseByID(res.Promise.PromiseID) != nil || res.Promise.OfferID != id || res.Promise.State != string(promise.StateProvisional) ||
		!res.Promise.HoldExpiresAt.Equal(m.now().Add(svcmHoldTTL)) {
		t.Fatalf("make %s answered %+v; want a fresh PROVISIONAL promise held until %s", id, res, m.now().Add(svcmHoldTTL))
	}
	stored, err := m.e.store.Promises().Get(ctx, promise.ID(res.Promise.PromiseID))
	if err != nil {
		t.Fatalf("the made promise %s is not stored: %v", res.Promise.PromiseID, err)
	}
	p := &svcmPromise{id: res.Promise.PromiseID, offer: id, state: string(promise.StateProvisional), book: stored.BookID(), hold: m.now().Add(svcmHoldTTL)}
	m.promises = append(m.promises, p)
	o.state = string(offer.StateConsumed)
	m.bookOf(p.book).prov++
	m.events = append(m.events, svcmEvent{"PromiseMade", "promise", p.id})
	m.label = "make:created"
}

func (m *serviceModel) bookOf(id string) *svcmBook {
	if m.books[id] == nil {
		m.books[id] = &svcmBook{}
	}
	return m.books[id]
}

func (m *serviceModel) drawOffer(t *rapid.T) (*svcmOffer, string) {
	ids := []string{svcmUnknownID}
	for _, o := range m.offers {
		ids = append(ids, o.id)
	}
	id := rapid.SampledFrom(ids).Draw(t, "offer")
	return m.offerByID(id), id
}

func (m *serviceModel) drawPromise(t *rapid.T) (*svcmPromise, string) {
	ids := []string{svcmUnknownID}
	for _, p := range m.promises {
		ids = append(ids, p.id)
	}
	id := rapid.SampledFrom(ids).Draw(t, "promise")
	return m.promiseByID(id), id
}

func (m *serviceModel) makeAny(t *rapid.T) {
	o, id := m.drawOffer(t)
	m.makePromise(t, o, id, rapid.IntRange(0, 7).Draw(t, "wrongLines") > 0)
}

// predictConfirm is what ConfirmPromise must answer for p (nil = unknown id).
func (m *serviceModel) predictConfirm(p *svcmPromise, order string, group int) (want error, replay bool) {
	switch {
	case p == nil:
		return ports.ErrNotFound, false
	case p.state == string(promise.StateConfirmed) && p.order == order && p.group == group:
		return nil, true
	case p.state == string(promise.StateConfirmed):
		return shared.ErrIllegalTransition, false
	case p.state != string(promise.StateProvisional):
		return promise.ErrPromiseClosed, false
	case !m.now().Before(p.hold):
		return promise.ErrPromiseHoldExpired, false
	}
	return nil, false
}

func (m *serviceModel) confirm(t *rapid.T, p *svcmPromise, id, order string, group int) {
	v, err := m.e.svc.ConfirmPromise(ctx, id, order, group)
	want, replay := m.predictConfirm(p, order, group)
	if !svcmExpect(t, "confirm "+id, err, want) {
		m.label = "confirm:refused"
		return
	}
	if v.PromiseID != id || v.State != string(promise.StateConfirmed) || v.OrderID != order || v.GroupNo != group {
		t.Fatalf("confirm %s for %s/%d answered %+v", id, order, group, v)
	}
	if replay {
		m.label = "confirm:replay"
		return
	}
	p.state, p.order, p.group = string(promise.StateConfirmed), order, group
	b := m.bookOf(p.book)
	b.prov, b.conf = b.prov-1, b.conf+1
	m.events = append(m.events, svcmEvent{"PromiseConfirmed", "promise", id})
	m.label = "confirm:confirmed"
}

func (m *serviceModel) confirmAny(t *rapid.T) {
	p, id := m.drawPromise(t)
	m.confirm(t, p, id, rapid.SampledFrom([]string{"ord-1", "ord-2"}).Draw(t, "order"), rapid.IntRange(1, 2).Draw(t, "group"))
}

func (m *serviceModel) cancel(t *rapid.T, p *svcmPromise, id string) {
	v, err := m.e.svc.CancelPromise(ctx, id)
	var want error
	switch {
	case p == nil:
		want = ports.ErrNotFound
	case p.state != string(promise.StateConfirmed) && p.state != string(promise.StateCancelled):
		want = shared.ErrIllegalTransition
	}
	if !svcmExpect(t, "cancel "+id, err, want) {
		m.label = "cancel:refused"
		return
	}
	if v.PromiseID != id || v.State != string(promise.StateCancelled) {
		t.Fatalf("cancel %s answered %+v", id, v)
	}
	if p.state == string(promise.StateCancelled) {
		m.label = "cancel:replay"
		return
	}
	p.state = string(promise.StateCancelled)
	m.bookOf(p.book).conf--
	m.events = append(m.events, svcmEvent{"PromiseCancelled", "promise", id})
	m.label = "cancel:cancelled"
}

func (m *serviceModel) cancelAny(t *rapid.T) {
	p, id := m.drawPromise(t)
	m.cancel(t, p, id)
}

func (m *serviceModel) tick(t *rapid.T) {
	d := time.Duration(rapid.IntRange(0, 6).Draw(t, "advanceMinutes")) * time.Minute
	if m.now().Add(d).Sub(m.start) > svcmClockBudget {
		return
	}
	m.e.clock.Advance(d)
	m.label = "tick"
}

// releaseHolds: every PROVISIONAL promise whose hold is due is RELEASED, oldest hold first (ties by id), its
// provisional unit goes back to the book and PromiseReleased is published for each.
func (m *serviceModel) releaseHolds(t *rapid.T) {
	var due []*svcmPromise
	for _, p := range m.promises {
		if p.state == string(promise.StateProvisional) && !p.hold.After(m.now()) {
			due = append(due, p)
		}
	}
	sort.Slice(due, func(i, j int) bool {
		if !due[i].hold.Equal(due[j].hold) {
			return due[i].hold.Before(due[j].hold)
		}
		return due[i].id < due[j].id
	})
	n, err := m.e.svc.ReleaseExpiredHolds(ctx, 100)
	if err != nil || n != len(due) {
		t.Fatalf("ReleaseExpiredHolds = %d, %v; want %d", n, err, len(due))
	}
	for _, p := range due {
		p.state = string(promise.StateReleased)
		m.bookOf(p.book).prov--
		m.events = append(m.events, svcmEvent{"PromiseReleased", "promise", p.id})
		m.label = "sweep:released"
	}
}

// expireOffers: every QUOTED offer past its expiry is EXPIRED; nothing is published.
func (m *serviceModel) expireOffers(t *rapid.T) {
	want := 0
	for _, o := range m.offers {
		if o.state == string(offer.StateQuoted) && !o.expires.After(m.now()) {
			o.state = string(offer.StateExpired)
			want++
			m.label = "sweep:expired"
		}
	}
	if n, err := m.e.svc.ExpireOffers(ctx, 100); err != nil || n != want {
		t.Fatalf("ExpireOffers = %d, %v; want %d", n, err, want)
	}
}

// advance runs the next legal command of the happy path on a random entity, so a sequence reaches the deep states:
// a QUOTED offer is made into a promise, a PROVISIONAL promise is confirmed, a CONFIRMED one is cancelled, and with
// nothing to move on a new quote is asked for. The postconditions are those of the commands themselves.
func (m *serviceModel) advance(t *rapid.T) {
	var moves []func()
	for _, o := range m.offers {
		if o.state == string(offer.StateQuoted) {
			moves = append(moves, func() { m.makePromise(t, o, o.id, true) })
		}
	}
	for _, p := range m.promises {
		switch p.state {
		case string(promise.StateProvisional):
			moves = append(moves, func() { m.confirm(t, p, p.id, "ord-1", 1) })
		case string(promise.StateConfirmed):
			moves = append(moves, func() { m.cancel(t, p, p.id) })
		}
	}
	if len(moves) == 0 {
		m.quote(t)
		return
	}
	moves[rapid.IntRange(0, len(moves)-1).Draw(t, "move")]()
}

// check: every offer and promise reads back in the model's state, every book carries the model's provisional and
// confirmed units, and the outbox holds exactly the model's events in order, each of which goes through the real
// encoder as a CloudEvents 1.0 event of the right type and subject.
func (m *serviceModel) check(t *rapid.T) {
	m.checkAggregates(t)
	for id, want := range m.books {
		b, err := m.e.store.Books().Get(ctx, book.ID(id))
		if err != nil || b.Provisional() != want.prov || b.Confirmed() != want.conf {
			t.Fatalf("book %s: %v, %d provisional %d confirmed; model %d/%d", id, err, b.Provisional(), b.Confirmed(), want.prov, want.conf)
		}
	}
	m.checkOutbox(t)
}

func (m *serviceModel) checkAggregates(t *rapid.T) {
	for _, o := range m.offers {
		if v, err := m.e.svc.GetOffer(ctx, o.id); err != nil || v.State != o.state {
			t.Fatalf("offer %s reads %q, %v; model %s", o.id, v.State, err, o.state)
		}
	}
	for _, p := range m.promises {
		v, err := m.e.svc.GetPromise(ctx, p.id)
		if err != nil || v.State != p.state || v.OrderID != p.order || v.GroupNo != p.group || v.OfferID != p.offer {
			t.Fatalf("promise %s reads %+v, %v; model %+v", p.id, v, err, *p)
		}
	}
}

func (m *serviceModel) checkOutbox(t *rapid.T) {
	got := m.e.store.Outbox().Events()
	if len(got) != len(m.events) {
		t.Fatalf("the outbox holds %d events, the model %d: %v", len(got), len(m.events), svcmNames(got))
	}
	en := outkafka.NewEncoderWithIDs(func() string { return fmt.Sprintf("ce-%d", m.checked) })
	for ; m.checked < len(got); m.checked++ {
		ev, want := got[m.checked], m.events[m.checked]
		msg, err := en.Encode(ev)
		if err != nil {
			t.Fatalf("event %d (%s) does not encode: %v", m.checked, ev.EventName(), err)
		}
		dec, err := cloudevents.Decode(msg.Value)
		wantType := "com.retailnetwork.commerce.delivery-promise." + want.entity + "." + want.name
		if err != nil || dec.SpecVersion() != "1.0" || dec.Type() != wantType || dec.Subject() != want.subject || dec.ID() != msg.EventID {
			t.Fatalf("event %d on the wire: %v, type %q subject %q; want %s about %s", m.checked, err, dec.Type(), dec.Subject(), wantType, want.subject)
		}
	}
}

func svcmNames(evs []shared.Event) string {
	names := make([]string, 0, len(evs))
	for _, e := range evs {
		names = append(names, e.EventName()+"/"+e.SubjectID())
	}
	return strings.Join(names, " ")
}

// svcmMenu weighs the commands: advance often, so the deep states are reached in every run at rapid's default 100
// checks (gremlins runs the tests without -rapid.checks).
var svcmMenu = []string{"quote", "make", "make", "confirm", "confirm", "cancel", "tick", "tick", "tick", "releaseHolds", "expireOffers", "advance", "advance", "advance", "advance"}

func runServiceModel(t *testing.T, seen map[string]int) {
	rapid.Check(t, func(rt *rapid.T) {
		e := newEnv(t)
		m := &serviceModel{e: e, start: e.clock.Now().UTC(), books: map[string]*svcmBook{}, seen: seen}
		actions := map[string]func(*rapid.T){
			"quote": m.quote, "make": m.makeAny, "confirm": m.confirmAny, "cancel": m.cancelAny, "tick": m.tick,
			"releaseHolds": m.releaseHolds, "expireOffers": m.expireOffers, "advance": m.advance,
		}
		// An explicit 5-80 step loop instead of t.Repeat: the weighted menu plus advance reaches CONFIRMED and
		// CANCELLED promises in almost every sequence, which a uniform t.Repeat over unknown ids does not.
		for i, n := 0, rapid.IntRange(5, 80).Draw(rt, "steps"); i < n; i++ {
			name := rapid.SampledFrom(svcmMenu).Draw(rt, "command")
			m.label = ""
			actions[name](rt)
			m.check(rt)
			if m.seen != nil {
				m.seen["action "+name]++
				m.seen[m.label]++
			}
		}
	})
}

// TestPromiseServiceModelProp drives the quote -> make -> confirm -> cancel use cases and the hold and offer sweeps
// over the in-memory adapters against a model of the offers, promises, books and outbox: every answer, refusal
// (errors.Is) and stored state is the model's; replaying MakePromise for a consumed offer returns the same promise
// and replaying ConfirmPromise or CancelPromise returns the same state, none of them publishing a second event; and
// every published event is a CloudEvents 1.0 event of the right type and subject through the real encoder.
func TestPromiseServiceModelProp(t *testing.T) { runServiceModel(t, nil) }

// TestPromiseServiceModelPropCoverage: across one run every command ran and every outcome worth testing happened,
// replays included.
func TestPromiseServiceModelPropCoverage(t *testing.T) {
	seen := map[string]int{}
	runServiceModel(t, seen)
	want := []string{
		"make:created", "make:replay", "make:refused", "confirm:confirmed", "confirm:replay", "confirm:refused",
		"cancel:cancelled", "cancel:replay", "cancel:refused", "sweep:released", "sweep:expired",
	}
	for name := range map[string]bool{"quote": true, "make": true, "confirm": true, "cancel": true, "tick": true, "releaseHolds": true, "expireOffers": true, "advance": true} {
		want = append(want, "action "+name)
	}
	var missing []string
	for _, w := range want {
		if seen[w] == 0 {
			missing = append(missing, w)
		}
	}
	slices.Sort(missing)
	if len(missing) > 0 {
		t.Fatalf("the generator never reached %v (seen %v)", missing, seen)
	}
}
