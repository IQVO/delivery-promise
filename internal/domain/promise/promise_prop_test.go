package promise

import (
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/claudioed/delivery-promise/internal/domain/shared"
)

var propT0 = time.Date(2026, 10, 22, 19, 9, 0, 0, time.UTC)

// propTierPool is every tier, fastest first (the order of shared.KnownTiers).
var propTierPool = shared.KnownTiers()

// propTerms builds valid SCHEDULED terms of tier t whose window ends at latest.
func propTerms(t shared.Tier, latest time.Time) Terms {
	earliest := latest.Add(-10 * time.Hour)
	return Terms{
		Tier: t, ShipBy: earliest.Add(-5 * time.Hour), PolicyVersion: "v3", Basis: shared.BasisScheduled,
		Window: shared.Window{Earliest: earliest, Latest: latest, TimeZone: "America/Chicago"},
	}
}

func propWitness(node string) shared.Witness {
	return shared.Witness{NodeID: node, PickupDepartureID: "d1", Legs: []string{"d2"}, DeliveryWaveID: "w1"}
}

// propMade makes a PROVISIONAL promise of tier t whose latest delivery is at latest.
func propMade(t shared.Tier, latest time.Time) (*Promise, error) {
	p, _, err := Make(Making{
		ID: "prm-1", OfferID: "off-1", DestinationPrefix: "787", Lines: []shared.Line{{CatalogItemID: "ci-1", Quantity: 2}},
		Terms: propTerms(t, latest), Witness: propWitness("n1"), BookID: "n1:d1", HoldTTL: 15 * time.Minute,
		Stock: map[string][]shared.OwnerStock{"ci-1": {{OwnerRef: shared.OperatorOwned, Available: 5}}},
	}, propT0)
	return p, err
}

// promiseModel is the oracle: the transition table of the package documentation written out
// independently of promise.go (it knows no field of Promise, only the observable contract), and
// advanced by the same calls.
type promiseModel struct {
	p        *Promise
	now      time.Time
	state    State
	order    string
	group    int
	reason   string
	unk      bool
	holds    bool // false once the hold was released or lapsed (adopted late), until the next revision
	hold     time.Time
	latest   time.Time
	rank     int
	nRevised int
	version  int64
}

func (m *promiseModel) advance(t *rapid.T) time.Time {
	m.now = m.now.Add(time.Duration(rapid.IntRange(0, 9).Draw(t, "advanceMinutes")) * time.Minute)
	return m.now
}

// step checks one call against the oracle: the wanted error (nil = accepted), the events it must raise, and
// the version bump (one per event, except Rehome which bumps without an event). A refused call, and an
// idempotent no-op, change nothing at all (Snapshot is deeply equal before and after).
func (m *promiseModel) step(t *rapid.T, name string, evs []shared.Event, err, want error, names []string, bump int64, update func()) {
	t.Helper()
	before := m.p.Snapshot()
	if want != nil {
		m.refused(t, name, evs, err, want)
	} else {
		m.accepted(t, name, evs, err, names)
		m.version += bump
		if update != nil {
			update()
		}
	}
	if want != nil || bump == 0 {
		if after := m.p.Snapshot(); !reflect.DeepEqual(before, after) {
			t.Fatalf("%s from %s changed the promise although it was refused or a no-op:\n%+v\n%+v", name, m.state, before, after)
		}
	}
}

func (m *promiseModel) refused(t *rapid.T, name string, evs []shared.Event, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("%s from %s: got %v, want %v", name, m.state, err, want)
	}
	if len(evs) != 0 {
		t.Fatalf("%s from %s was refused but raised %d events", name, m.state, len(evs))
	}
}

// accepted checks the events of an accepted call: their names, the promise as subject, and consecutive versions.
func (m *promiseModel) accepted(t *rapid.T, name string, evs []shared.Event, err error, names []string) {
	t.Helper()
	if err != nil {
		t.Fatalf("%s from %s: %v", name, m.state, err)
	}
	if len(evs) != len(names) {
		t.Fatalf("%s from %s raised %d events, want %v", name, m.state, len(evs), names)
	}
	for i, e := range evs {
		if want := m.version + int64(i) + 1; e.EventName() != names[i] || e.SubjectID() != "prm-1" || e.AggregateVersion() != want {
			t.Fatalf("%s event %d = %s subject %s version %d, want %s at version %d", name, i, e.EventName(), e.SubjectID(), e.AggregateVersion(), names[i], want)
		}
	}
}

func (m *promiseModel) confirm(t *rapid.T) {
	order := rapid.SampledFrom([]string{"ord-1", "ord-2"}).Draw(t, "order")
	group := rapid.IntRange(1, 2).Draw(t, "group")
	at := m.advance(t)
	evs, err := m.p.Confirm(order, group, at)
	switch {
	case m.state.Terminal():
		m.step(t, "confirm", evs, err, ErrPromiseClosed, nil, 0, nil)
	case m.state.Active() && m.order == order && m.group == group:
		m.step(t, "confirm", evs, err, nil, nil, 0, nil)
	case m.state.Active():
		m.step(t, "confirm", evs, err, shared.ErrIllegalTransition, nil, 0, nil)
	case !at.Before(m.hold):
		m.step(t, "confirm", evs, err, ErrPromiseHoldExpired, nil, 0, nil)
	default:
		m.step(t, "confirm", evs, err, nil, []string{"PromiseConfirmed"}, 1, func() { m.state, m.order, m.group = StateConfirmed, order, group })
	}
}

func (m *promiseModel) flagAtRisk(t *rapid.T) {
	reason := rapid.SampledFrom([]string{ReasonPredictedLate, "DEPARTURE_CANCELLED", "NODE_SUSPENDED"}).Draw(t, "reason")
	evs, err := m.p.FlagAtRisk(reason, m.advance(t))
	takes := m.state == StateConfirmed || (m.state == StateAtRisk && m.reason == ReasonPredictedLate && reason != ReasonPredictedLate)
	switch {
	case m.state.Terminal():
		m.step(t, "flagAtRisk", evs, err, ErrPromiseClosed, nil, 0, nil)
	case !takes:
		m.step(t, "flagAtRisk", evs, err, shared.ErrIllegalTransition, nil, 0, nil)
	default:
		m.step(t, "flagAtRisk", evs, err, nil, []string{"PromiseAtRisk"}, 1, func() { m.state, m.reason = StateAtRisk, reason })
	}
}

func (m *promiseModel) clearRisk(t *rapid.T) {
	reason := rapid.SampledFrom([]string{ReasonPredictedLate, ReasonPredictedLate, "DEPARTURE_CANCELLED"}).Draw(t, "reason")
	evs, err := m.p.ClearRisk(reason, m.advance(t))
	switch {
	case reason != ReasonPredictedLate:
		m.step(t, "clearRisk", evs, err, shared.ErrValidation, nil, 0, nil)
	case m.state.Terminal():
		m.step(t, "clearRisk", evs, err, ErrPromiseClosed, nil, 0, nil)
	case m.state == StateConfirmed:
		m.step(t, "clearRisk", evs, err, nil, nil, 0, nil)
	case m.state != StateAtRisk || m.reason != ReasonPredictedLate || m.unk:
		m.step(t, "clearRisk", evs, err, shared.ErrIllegalTransition, nil, 0, nil)
	default:
		m.step(t, "clearRisk", evs, err, nil, []string{"PromiseRiskCleared"}, 1, func() { m.state, m.reason = StateConfirmed, "" })
	}
}

func (m *promiseModel) markUnkeepable(t *rapid.T) {
	evs, err := m.p.MarkUnkeepable(m.advance(t))
	switch {
	case m.state.Terminal():
		m.step(t, "markUnkeepable", evs, err, ErrPromiseClosed, nil, 0, nil)
	case m.state != StateAtRisk:
		m.step(t, "markUnkeepable", evs, err, shared.ErrIllegalTransition, nil, 0, nil)
	case m.unk:
		m.step(t, "markUnkeepable", evs, err, nil, nil, 0, nil)
	default:
		m.step(t, "markUnkeepable", evs, err, nil, []string{"PromiseUnkeepable"}, 1, func() { m.unk = true })
	}
}

func (m *promiseModel) revise(t *rapid.T) {
	tier := rapid.SampledFrom(propTierPool).Draw(t, "tier")
	latest := m.latest.Add(time.Duration(rapid.IntRange(-120, 600).Draw(t, "latestDeltaMinutes")) * time.Minute)
	node := rapid.SampledFrom([]string{"n1", "n2"}).Draw(t, "node")
	in := Revising{Terms: propTerms(tier, latest), Witness: propWitness(node), BookID: node + ":d1", Reason: "NODE_RECOVERED"}
	evs, err := m.p.Revise(in, m.advance(t))
	slower, notEarlier := tier.Rank() >= m.rank, !latest.Before(m.latest)
	switch {
	case m.state.Terminal():
		m.step(t, "revise", evs, err, ErrPromiseClosed, nil, 0, nil)
	case !m.state.Active():
		m.step(t, "revise", evs, err, shared.ErrIllegalTransition, nil, 0, nil)
	case !slower:
		m.step(t, "revise", evs, err, ErrInvalidPromiseTerms, nil, 0, nil)
	case !notEarlier:
		m.step(t, "revise", evs, err, ErrRevisionMovesEarlier, nil, 0, nil)
	default:
		m.step(t, "revise", evs, err, nil, []string{"PromiseRevised"}, 1, func() {
			m.state, m.reason, m.unk, m.holds, m.latest, m.rank = StateConfirmed, "", false, true, latest, tier.Rank()
			m.nRevised++
		})
	}
}

func (m *promiseModel) judge(t *rapid.T) {
	var v Verdict
	var wantLate int
	var wantState State
	offset := time.Duration(rapid.IntRange(-3600, 36000).Draw(t, "offsetSeconds")) * time.Second
	switch rapid.IntRange(0, 2).Draw(t, "kind") {
	case 0:
		v = Verdict{DeliveredAt: m.latest.Add(offset)}
		wantState = StateKept
		if offset > 0 {
			wantState, wantLate = StateBroken, int((offset+time.Minute-1)/time.Minute)
		}
	default:
		cause := []Cause{CauseLost, CauseReturned}[rapid.IntRange(0, 1).Draw(t, "cause")]
		v = Verdict{Cause: cause, At: m.latest.Add(offset)}
		wantState = StateBroken
		if offset > 0 {
			wantLate = int((offset + time.Minute - 1) / time.Minute)
		}
	}
	evs, err := m.p.Judge(v, m.advance(t))
	switch {
	case m.state.Terminal():
		m.step(t, "judge", evs, err, ErrPromiseClosed, nil, 0, nil)
	case !m.state.Active():
		m.step(t, "judge", evs, err, shared.ErrIllegalTransition, nil, 0, nil)
	default:
		name := map[State]string{StateKept: "PromiseKept", StateBroken: "PromiseBroken"}[wantState]
		m.step(t, "judge", evs, err, nil, []string{name}, 1, func() { m.state = wantState })
		if j := m.p.Judgement(); j == nil || string(j.Outcome) != string(wantState) || j.LateByMinutes != wantLate {
			t.Fatalf("judge %+v: judgement = %+v, want %s late by %d", v, j, wantState, wantLate)
		}
	}
}

func (m *promiseModel) cancel(t *rapid.T) {
	evs, err := m.p.Cancel("CUSTOMER_REQUEST", m.advance(t))
	switch {
	case m.state.Terminal():
		m.step(t, "cancel", evs, err, ErrPromiseClosed, nil, 0, nil)
	case !m.state.Active():
		m.step(t, "cancel", evs, err, shared.ErrIllegalTransition, nil, 0, nil)
	default:
		m.step(t, "cancel", evs, err, nil, []string{"PromiseCancelled"}, 1, func() { m.state = StateCancelled })
	}
}

func (m *promiseModel) releaseExpired(t *rapid.T) {
	at := m.advance(t)
	evs, err := m.p.ReleaseExpiredHold(at)
	switch {
	case m.state.Terminal():
		m.step(t, "releaseExpired", evs, err, ErrPromiseClosed, nil, 0, nil)
	case m.state != StateProvisional || at.Before(m.hold):
		m.step(t, "releaseExpired", evs, err, shared.ErrIllegalTransition, nil, 0, nil)
	default:
		m.step(t, "releaseExpired", evs, err, nil, []string{"PromiseReleased"}, 1, func() { m.state, m.holds = StateReleased, false })
	}
}

// adoptLapsed: a RELEASED promise (hold expired) or a PROVISIONAL one past its hold takes the order and is AT_RISK
// with HOLD_LAPSED, holding no capacity; a provisional promise is released first (two events).
func (m *promiseModel) adoptLapsed(t *rapid.T) {
	order := rapid.SampledFrom([]string{"ord-1", "ord-2"}).Draw(t, "order")
	group := rapid.IntRange(1, 2).Draw(t, "group")
	at := m.advance(t)
	evs, err := m.p.AdoptLapsed(order, group, at)
	adopt := func(names []string) {
		m.step(t, "adoptLapsed", evs, err, nil, names, int64(len(names)), func() {
			m.state, m.order, m.group, m.reason, m.holds = StateAtRisk, order, group, ReasonHoldLapsed, false
		})
	}
	switch {
	case m.state.Active() && m.order == order && m.group == group:
		m.step(t, "adoptLapsed", evs, err, nil, nil, 0, nil)
	case m.state.Active():
		m.step(t, "adoptLapsed", evs, err, shared.ErrIllegalTransition, nil, 0, nil)
	case m.state == StateProvisional && at.Before(m.hold):
		m.step(t, "adoptLapsed", evs, err, shared.ErrIllegalTransition, nil, 0, nil)
	case m.state == StateProvisional:
		adopt([]string{"PromiseReleased", "PromiseAtRisk"})
	case m.state == StateReleased:
		adopt([]string{"PromiseAtRisk"})
	default:
		m.step(t, "adoptLapsed", evs, err, ErrPromiseClosed, nil, 0, nil)
	}
}

// rehome points an active promise at another node and book without an event; the terms and state stay.
func (m *promiseModel) rehome(t *rapid.T) {
	node := rapid.SampledFrom([]string{"n1", "n2", "n3"}).Draw(t, "node")
	w, book := propWitness(node), node+":d1"
	if rapid.IntRange(0, 4).Draw(t, "broken") == 0 {
		w.NodeID = "bad id"
	}
	err := m.p.Rehome(w, book, nil)
	switch {
	case m.state.Terminal():
		m.step(t, "rehome", nil, err, ErrPromiseClosed, nil, 0, nil)
	case !m.state.Active():
		m.step(t, "rehome", nil, err, shared.ErrIllegalTransition, nil, 0, nil)
	case w.NodeID != node:
		m.step(t, "rehome", nil, err, shared.ErrValidation, nil, 0, nil)
	default:
		m.step(t, "rehome", nil, err, nil, nil, 1, func() {})
		if m.p.Witness().NodeID != node || m.p.BookID() != book {
			t.Fatalf("rehome to %s left witness %s on book %s", node, m.p.Witness().NodeID, m.p.BookID())
		}
	}
}

// check holds after every action: the observable state is the model's, the version only grows by what the
// calls reported, a terminal state is final, and the persisted form always restores to the same promise.
func (m *promiseModel) check(t *rapid.T) {
	p := m.p
	if p.State() != m.state || p.Version() != m.version || p.OrderID() != m.order || p.GroupNo() != m.group ||
		p.AtRiskReason() != m.reason || p.Unkeepable() != m.unk || p.HoldsCapacity() != m.holds || len(p.Revisions()) != m.nRevised ||
		!p.Terms().Window.Latest.Equal(m.latest) {
		t.Fatalf("promise drifted from the model: %s v%d order %q/%d reason %q unkeepable %t holds %t revisions %d latest %s; model %s v%d %q/%d %q %t %t %d %s",
			p.State(), p.Version(), p.OrderID(), p.GroupNo(), p.AtRiskReason(), p.Unkeepable(), p.HoldsCapacity(), len(p.Revisions()), p.Terms().Window.Latest,
			m.state, m.version, m.order, m.group, m.reason, m.unk, m.holds, m.nRevised, m.latest)
	}
	snap := p.Snapshot()
	back, err := Restore(snap)
	if err != nil {
		t.Fatalf("the persisted form of a %s promise does not restore: %v\n%+v", m.state, err, snap)
	}
	if got := back.Snapshot(); !reflect.DeepEqual(got, snap) {
		t.Fatalf("snapshot -> restore -> snapshot changed the promise:\n%+v\n%+v", snap, got)
	}
	if (p.Judgement() != nil) != (m.state == StateKept || m.state == StateBroken) {
		t.Fatalf("judgement %+v in state %s", p.Judgement(), m.state)
	}
}

// TestPromiseLifecycleModelProp drives a promise through arbitrary sequences of every command with a clock that
// only moves forward, against the transition table written out as an oracle.
func TestPromiseLifecycleModelProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		tier := rapid.SampledFrom(propTierPool).Draw(t, "tier")
		p, err := propMade(tier, propT0.Add(30*time.Hour))
		if err != nil {
			t.Fatalf("make: %v", err)
		}
		m := &promiseModel{
			p: p, now: propT0, state: StateProvisional, holds: true, hold: propT0.Add(15 * time.Minute),
			latest: propT0.Add(30 * time.Hour), rank: tier.Rank(), version: 1,
		}
		t.Repeat(map[string]func(*rapid.T){
			"confirm": m.confirm, "flagAtRisk": m.flagAtRisk, "clearRisk": m.clearRisk, "markUnkeepable": m.markUnkeepable,
			"revise": m.revise, "judge": m.judge, "cancel": m.cancel, "releaseExpired": m.releaseExpired,
			"adoptLapsed": m.adoptLapsed, "rehome": m.rehome, "": m.check,
		})
	})
}

// TestMakeTermsProp: Make accepts exactly the terms the invariants allow (valid tier and basis, NOMINAL only for
// STANDARD and CONSOLIDATED, shipBy before deliverByEarliest, deliverByEarliest <= deliverByLatest, a hold that
// is positive) and an accepted promise is PROVISIONAL at version 1 whose hold ends holdTTL after now.
func TestMakeTermsProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		tier := rapid.SampledFrom(append(propTierPool, shared.Tier("TELEPORT"))).Draw(t, "tier")
		basis := rapid.SampledFrom([]shared.Basis{shared.BasisScheduled, shared.BasisNominal, shared.BasisMeasured}).Draw(t, "basis")
		shipOffset := rapid.IntRange(-600, 600).Draw(t, "shipByMinutesFromEarliest")
		spanMinutes := rapid.IntRange(-60, 600).Draw(t, "windowMinutes")
		ttl := time.Duration(rapid.IntRange(-5, 60).Draw(t, "holdTTLMinutes")) * time.Minute

		earliest := propT0.Add(24 * time.Hour)
		terms := Terms{
			Tier: tier, Basis: basis, PolicyVersion: "v1", ShipBy: earliest.Add(time.Duration(shipOffset) * time.Minute),
			Window: shared.Window{Earliest: earliest, Latest: earliest.Add(time.Duration(spanMinutes) * time.Minute), TimeZone: "UTC"},
		}
		w := propWitness("n1")
		if basis == shared.BasisNominal {
			w = shared.Witness{NodeID: "n1"}
		}
		p, evs, err := Make(Making{
			ID: "prm-1", OfferID: "off-1", DestinationPrefix: "787", Lines: []shared.Line{{CatalogItemID: "ci-1", Quantity: 1}},
			Terms: terms, Witness: w, BookID: "n1:d1", HoldTTL: ttl,
			Stock: map[string][]shared.OwnerStock{"ci-1": {{Available: 1}}},
		}, propT0)
		valid := tier.Valid() && (basis != shared.BasisNominal || tier.AllowsNominal()) && shipOffset < 0 && spanMinutes >= 0 && ttl > 0
		if !valid {
			if err == nil {
				t.Fatalf("Make accepted tier %s basis %s shipBy %+dmin window %dmin ttl %s", tier, basis, shipOffset, spanMinutes, ttl)
			}
			return
		}
		if err != nil {
			t.Fatalf("Make refused valid terms (tier %s basis %s shipBy %+dmin window %dmin ttl %s): %v", tier, basis, shipOffset, spanMinutes, ttl, err)
		}
		if p.State() != StateProvisional || p.Version() != 1 || len(evs) != 1 || !p.HoldExpiresAt().Equal(propT0.Add(ttl)) {
			t.Fatalf("made promise: state %s version %d events %d holdExpiresAt %s", p.State(), p.Version(), len(evs), p.HoldExpiresAt())
		}
		if _, err := Restore(p.Snapshot()); err != nil {
			t.Fatalf("a made promise does not restore: %v", err)
		}
	})
}

// propExpectedOwner is the OwnerChoice rule of ADR 0017 as a counting oracle: the operator when it covers, else the
// covering seller with the most stock, ties to the lowest ref.
func propExpectedOwner(stock []shared.OwnerStock, qty int) (owner string, found bool) {
	best := shared.OwnerStock{}
	for _, s := range stock {
		if s.Available < qty {
			continue
		}
		if s.OwnerRef == "" {
			return "", true
		}
		if !found || s.Available > best.Available || s.Available == best.Available && s.OwnerRef < best.OwnerRef {
			best, found = s, true
		}
	}
	return best.OwnerRef, found
}

// TestChooseOwnersProp: every line is covered by ONE owner that holds enough stock of its item (never a sum across
// owners); the operator wins when it covers; otherwise the covering seller with the most stock (ties: lowest ref); the
// order of the stock entries does not matter; a line nobody covers is ErrGroupSpansNodes.
func TestChooseOwnersProp(t *testing.T) {
	owners := []string{"", "s1", "s2", "s3"}
	rapid.Check(t, func(t *rapid.T) {
		qty := rapid.IntRange(1, 20).Draw(t, "quantity")
		n := rapid.IntRange(0, 6).Draw(t, "entries")
		stock := make([]shared.OwnerStock, n)
		for i := range stock {
			stock[i] = shared.OwnerStock{OwnerRef: owners[rapid.IntRange(0, 3).Draw(t, fmt.Sprintf("owner%d", i))], Available: rapid.IntRange(0, 25).Draw(t, fmt.Sprintf("available%d", i))}
		}
		want, found := propExpectedOwner(stock, qty)
		line := []shared.Line{{CatalogItemID: "ci-1", Quantity: qty}}
		got, err := ChooseOwners(line, map[string][]shared.OwnerStock{"ci-1": stock})
		if !found {
			if !errors.Is(err, ErrGroupSpansNodes) {
				t.Fatalf("no owner covers %d of %+v but got %v, %+v", qty, stock, err, got)
			}
			return
		}
		if err != nil || len(got) != 1 || got[0].OwnerRef != want || got[0].Quantity != qty {
			t.Fatalf("stock %+v for %d: got %+v, %v; want owner %q", stock, qty, got, err, want)
		}
		again, err := ChooseOwners(line, map[string][]shared.OwnerStock{"ci-1": rapid.Permutation(stock).Draw(t, "permutation")})
		if err != nil || again[0].OwnerRef != want {
			t.Fatalf("the order of the stock entries changed the owner: %+v vs %+v", again, got)
		}
	})
}

// TestAnUnkeepablePredictedLateRiskIsNeverClearedExample is the one path of ClearRisk the model reaches rarely: a promise
// at risk for PREDICTED_LATE that was then found unkeepable stays at risk (ADR 0034), and the refusal changes nothing.
func TestAnUnkeepablePredictedLateRiskIsNeverClearedExample(t *testing.T) {
	p, err := propMade(shared.TierNextDay, propT0.Add(30*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	at := propT0.Add(time.Minute)
	for _, step := range []func() error{
		func() error { _, err := p.Confirm("ord-1", 1, at); return err },
		func() error { _, err := p.FlagAtRisk(ReasonPredictedLate, at); return err },
		func() error { _, err := p.MarkUnkeepable(at); return err },
	} {
		if err := step(); err != nil {
			t.Fatal(err)
		}
	}
	before := p.Snapshot()
	if evs, err := p.ClearRisk(ReasonPredictedLate, at); !errors.Is(err, shared.ErrIllegalTransition) || len(evs) != 0 || !reflect.DeepEqual(before, p.Snapshot()) {
		t.Fatalf("ClearRisk on an unkeepable promise: %v, %d events", err, len(evs))
	}
}
