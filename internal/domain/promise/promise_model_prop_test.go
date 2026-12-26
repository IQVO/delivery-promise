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
// advanced by the same calls. Every accepted call is checked against the exact events the model
// builds; every refused call against its documented error and an unchanged promise.
type promiseModel struct {
	p           *Promise
	now         time.Time
	state       State
	order       string
	group       int
	reason      string
	cancel      string
	unk         bool
	holds       bool // false once the hold was released or lapsed (adopted late), until the next revision
	hold        time.Time
	latest      time.Time
	rank        int
	node        string
	book        string
	nRevised    int
	confirmedAt time.Time
	judged      *Judgement
	version     int64
}

func (m *promiseModel) advance(t *rapid.T) time.Time {
	m.now = m.now.Add(time.Duration(rapid.IntRange(0, 4).Draw(t, "advanceMinutes")) * time.Minute)
	return m.now
}

// hdr is the header the model expects on the i-th event of the current call.
func (m *promiseModel) hdr(i int) shared.Header {
	return shared.Header{Version: m.version + int64(i) + 1, At: m.now}
}

// propInvalid is drawn rarely: a call whose input the API rejects whatever the state.
func propInvalid(t *rapid.T) bool { return rapid.IntRange(0, 7).Draw(t, "invalidInput") == 0 }

// step checks one call against the oracle: the wanted error (nil = accepted), the exact events it must
// raise, and the version bump (one per event, except Rehome which bumps without an event). A refused
// call, and an idempotent no-op, change nothing at all (Snapshot is deeply equal before and after).
func (m *promiseModel) step(t *rapid.T, name string, before Snapshot, evs []shared.Event, err, want error, wantEvs []shared.Event, bump int64, update func()) {
	t.Helper()
	if want != nil {
		m.refused(t, name, evs, err, want)
	} else {
		m.accepted(t, name, evs, err, wantEvs)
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

// refused: the call names the documented error and raises nothing.
func (m *promiseModel) refused(t *rapid.T, name string, evs []shared.Event, err, want error) {
	t.Helper()
	if !errors.Is(err, want) || len(evs) != 0 {
		t.Fatalf("%s from %s: got %v and %d events, want %v and none", name, m.state, err, len(evs), want)
	}
}

// accepted: the call succeeds and raises exactly the events the model built (none for a no-op).
func (m *promiseModel) accepted(t *rapid.T, name string, evs []shared.Event, err error, want []shared.Event) {
	t.Helper()
	if err != nil {
		t.Fatalf("%s from %s: %v", name, m.state, err)
	}
	if (len(evs) != 0 || len(want) != 0) && !reflect.DeepEqual(evs, want) {
		t.Fatalf("%s from %s raised\n%+v\nwant\n%+v", name, m.state, evs, want)
	}
}

func (m *promiseModel) drawOrder(t *rapid.T) (string, int) {
	order := rapid.SampledFrom([]string{"ord-1", "ord-2"}).Draw(t, "order")
	if propInvalid(t) {
		order = ""
	}
	// Mostly groups 1 and 2; now and then the bounds of groupNo (MaxLines is legal, 0 and MaxLines+1 are not).
	return order, rapid.SampledFrom([]int{1, 2, 1, 2, 1, 2, 0, shared.MaxLines, shared.MaxLines + 1}).Draw(t, "group")
}

// propBadOrder: the order reference the API refuses whatever the state.
func propBadOrder(order string, group int) bool {
	return order == "" || group < 1 || group > shared.MaxLines
}

func (m *promiseModel) confirm(t *rapid.T) {
	order, group := m.drawOrder(t)
	at, before := m.advance(t), m.p.Snapshot()
	evs, err := m.p.Confirm(order, group, at)
	switch {
	case propBadOrder(order, group):
		m.step(t, "confirm", before, evs, err, shared.ErrValidation, nil, 0, nil)
	case m.state.Terminal():
		m.step(t, "confirm", before, evs, err, ErrPromiseClosed, nil, 0, nil)
	case m.state.Active() && m.order == order && m.group == group:
		m.step(t, "confirm", before, evs, err, nil, nil, 0, nil)
	case m.state.Active():
		m.step(t, "confirm", before, evs, err, shared.ErrIllegalTransition, nil, 0, nil)
	case !at.Before(m.hold):
		m.step(t, "confirm", before, evs, err, ErrPromiseHoldExpired, nil, 0, nil)
	default:
		want := []shared.Event{PromiseConfirmed{Header: m.hdr(0), PromiseID: "prm-1", OrderID: order, GroupNo: group}}
		m.step(t, "confirm", before, evs, err, nil, want, 1, func() { m.state, m.order, m.group, m.confirmedAt = StateConfirmed, order, group, at })
	}
}

func (m *promiseModel) flagAtRisk(t *rapid.T) {
	reason := rapid.SampledFrom([]string{ReasonPredictedLate, ReasonDisruption, "DEPARTURE_CANCELLED", "NODE_SUSPENDED"}).Draw(t, "reason")
	if propInvalid(t) {
		reason = " "
	}
	at, before := m.advance(t), m.p.Snapshot()
	evs, err := m.p.FlagAtRisk(reason, at)
	takes := m.state == StateConfirmed || (m.state == StateAtRisk && m.reason == ReasonPredictedLate && reason != ReasonPredictedLate) ||
		(m.state == StateAtRisk && m.reason == ReasonDisruption && reason != ReasonDisruption && reason != ReasonPredictedLate)
	switch {
	case reason == " ":
		m.step(t, "flagAtRisk", before, evs, err, shared.ErrValidation, nil, 0, nil)
	case m.state.Terminal():
		m.step(t, "flagAtRisk", before, evs, err, ErrPromiseClosed, nil, 0, nil)
	case !takes:
		m.step(t, "flagAtRisk", before, evs, err, shared.ErrIllegalTransition, nil, 0, nil)
	default:
		want := []shared.Event{PromiseAtRisk{Header: m.hdr(0), PromiseID: "prm-1", OrderID: m.order, Reason: reason, DetectedAt: at}}
		m.step(t, "flagAtRisk", before, evs, err, nil, want, 1, func() { m.state, m.reason = StateAtRisk, reason })
	}
}

func (m *promiseModel) clearRisk(t *rapid.T) {
	reason := rapid.SampledFrom([]string{ReasonPredictedLate, ReasonDisruption, "DEPARTURE_CANCELLED"}).Draw(t, "reason")
	at, before := m.advance(t), m.p.Snapshot()
	evs, err := m.p.ClearRisk(reason, at)
	switch {
	case reason != ReasonPredictedLate && reason != ReasonDisruption:
		m.step(t, "clearRisk", before, evs, err, shared.ErrValidation, nil, 0, nil)
	case m.state.Terminal():
		m.step(t, "clearRisk", before, evs, err, ErrPromiseClosed, nil, 0, nil)
	case m.state == StateConfirmed:
		m.step(t, "clearRisk", before, evs, err, nil, nil, 0, nil)
	case m.state != StateAtRisk || m.reason != reason || m.unk:
		m.step(t, "clearRisk", before, evs, err, shared.ErrIllegalTransition, nil, 0, nil)
	default:
		want := []shared.Event{PromiseRiskCleared{Header: m.hdr(0), PromiseID: "prm-1", OrderID: m.order, GroupNo: m.group, ClearedReason: reason, ClearedAt: at}}
		m.step(t, "clearRisk", before, evs, err, nil, want, 1, func() { m.state, m.reason = StateConfirmed, "" })
	}
}

func (m *promiseModel) markUnkeepable(t *rapid.T) {
	at, before := m.advance(t), m.p.Snapshot()
	evs, err := m.p.MarkUnkeepable(at)
	switch {
	case m.state.Terminal():
		m.step(t, "markUnkeepable", before, evs, err, ErrPromiseClosed, nil, 0, nil)
	case m.state != StateAtRisk:
		m.step(t, "markUnkeepable", before, evs, err, shared.ErrIllegalTransition, nil, 0, nil)
	case m.unk:
		m.step(t, "markUnkeepable", before, evs, err, nil, nil, 0, nil)
	default:
		want := []shared.Event{PromiseUnkeepable{Header: m.hdr(0), PromiseID: "prm-1", OrderID: m.order, GroupNo: m.group, Reason: m.reason}}
		m.step(t, "markUnkeepable", before, evs, err, nil, want, 1, func() { m.unk = true })
	}
}

// predictRevise is the refusal the model expects for a revision to tier rank and latest delivery.
func (m *promiseModel) predictRevise(reason string, rank int, latest time.Time) error {
	switch {
	case reason == "":
		return shared.ErrValidation
	case m.state.Terminal():
		return ErrPromiseClosed
	case !m.state.Active():
		return shared.ErrIllegalTransition
	case rank < m.rank:
		return ErrInvalidPromiseTerms
	case latest.Before(m.latest):
		return ErrRevisionMovesEarlier
	}
	return nil
}

func (m *promiseModel) revise(t *rapid.T) {
	tier := rapid.SampledFrom(propTierPool).Draw(t, "tier")
	latest := m.latest.Add(time.Duration(rapid.IntRange(-120, 600).Draw(t, "latestDeltaMinutes")) * time.Minute)
	node := rapid.SampledFrom([]string{"n1", "n2"}).Draw(t, "node")
	reason := "NODE_RECOVERED"
	if propInvalid(t) {
		reason = ""
	}
	in := Revising{Terms: propTerms(tier, latest), Witness: propWitness(node), BookID: node + ":d1", Reason: reason}
	at, before := m.advance(t), m.p.Snapshot()
	evs, err := m.p.Revise(in, at)
	if want := m.predictRevise(reason, tier.Rank(), latest); want != nil {
		m.step(t, "revise", before, evs, err, want, nil, 0, nil)
		return
	}
	ev := PromiseRevised{
		Header: m.hdr(0), PromiseID: "prm-1", OrderID: m.order, RevisionNo: m.nRevised + 1, PreviousDeliverByLatest: m.latest,
		Terms: in.Terms, NodeID: node, Reason: reason,
	}
	m.step(t, "revise", before, evs, err, nil, []shared.Event{ev}, 1, func() {
		m.state, m.reason, m.unk, m.holds, m.latest, m.rank, m.node, m.book = StateConfirmed, "", false, true, latest, tier.Rank(), node, in.BookID
		m.nRevised++
	})
	if r := m.p.Revisions(); len(r) != m.nRevised || r[len(r)-1].No != m.nRevised || !r[len(r)-1].PreviousTerms.Window.Latest.Equal(ev.PreviousDeliverByLatest) || !r[len(r)-1].RevisedAt.Equal(at) {
		t.Fatalf("revision %d recorded as %+v", m.nRevised, r)
	}
}

// propCeilMinutes is the rounded-up whole minutes of d, written as a division.
func propCeilMinutes(d time.Duration) int { return int((d + time.Minute - 1) / time.Minute) }

// drawVerdict draws a delivery or a loss/return relative to the model's deliverByLatest and returns
// the judgement the model expects (nil when the verdict itself is malformed).
func (m *promiseModel) drawVerdict(t *rapid.T) (Verdict, *Judgement) {
	// On time (0 = exactly at deliverByLatest, kept) or late (1s = one minute late), three to one: KEPT is the
	// state a sequence reaches last, so the coverage test needs it often.
	offset := -time.Duration(rapid.IntRange(0, 3600).Draw(t, "earlySeconds")) * time.Second
	if rapid.IntRange(0, 3).Draw(t, "late") == 0 {
		offset = time.Duration(rapid.IntRange(1, 7200).Draw(t, "lateSeconds")) * time.Second
	}
	when := m.latest.Add(offset)
	switch rapid.IntRange(0, 6).Draw(t, "kind") {
	case 0, 1, 2, 3:
		if offset > 0 {
			return Verdict{DeliveredAt: when}, &Judgement{Outcome: OutcomeBroken, DeliveredAt: when, LateByMinutes: propCeilMinutes(offset), Cause: CauseLate}
		}
		return Verdict{DeliveredAt: when}, &Judgement{Outcome: OutcomeKept, DeliveredAt: when}
	case 4, 5:
		cause := []Cause{CauseLost, CauseReturned}[rapid.IntRange(0, 1).Draw(t, "cause")]
		return Verdict{Cause: cause, At: when}, &Judgement{Outcome: OutcomeBroken, LateByMinutes: propCeilMinutes(max(0, offset)), Cause: cause}
	default:
		return rapid.SampledFrom([]Verdict{{}, {Cause: CauseLost}, {Cause: CauseLate, At: when}, {Cause: "STOLEN", At: when}}).Draw(t, "malformed"), nil
	}
}

func (m *promiseModel) judge(t *rapid.T) {
	v, j := m.drawVerdict(t)
	at, before := m.advance(t), m.p.Snapshot()
	evs, err := m.p.Judge(v, at)
	switch {
	case m.state.Terminal():
		m.step(t, "judge", before, evs, err, ErrPromiseClosed, nil, 0, nil)
	case !m.state.Active():
		m.step(t, "judge", before, evs, err, shared.ErrIllegalTransition, nil, 0, nil)
	case j == nil:
		m.step(t, "judge", before, evs, err, shared.ErrValidation, nil, 0, nil)
	default:
		j.JudgedAt = at
		var ev shared.Event = PromiseKept{Header: m.hdr(0), PromiseID: "prm-1", OrderID: m.order, NodeID: m.node, DeliveredAt: j.DeliveredAt, DeliverByLatest: m.latest}
		next := StateKept
		if j.Outcome == OutcomeBroken {
			next = StateBroken
			ev = PromiseBroken{Header: m.hdr(0), PromiseID: "prm-1", OrderID: m.order, NodeID: m.node, DeliveredAt: j.DeliveredAt, DeliverByLatest: m.latest, LateByMinutes: j.LateByMinutes, Cause: j.Cause}
		}
		m.step(t, "judge", before, evs, err, nil, []shared.Event{ev}, 1, func() { m.state, m.judged = next, j })
	}
}

func (m *promiseModel) cancelPromise(t *rapid.T) {
	reason := "CUSTOMER_REQUEST"
	if propInvalid(t) {
		reason = ""
	}
	at, before := m.advance(t), m.p.Snapshot()
	evs, err := m.p.Cancel(reason, at)
	switch {
	case reason == "":
		m.step(t, "cancel", before, evs, err, shared.ErrValidation, nil, 0, nil)
	case m.state.Terminal():
		m.step(t, "cancel", before, evs, err, ErrPromiseClosed, nil, 0, nil)
	case !m.state.Active():
		m.step(t, "cancel", before, evs, err, shared.ErrIllegalTransition, nil, 0, nil)
	default:
		want := []shared.Event{PromiseCancelled{Header: m.hdr(0), PromiseID: "prm-1", OrderID: m.order, Reason: reason}}
		m.step(t, "cancel", before, evs, err, nil, want, 1, func() { m.state, m.cancel = StateCancelled, reason })
	}
}

func (m *promiseModel) releaseExpired(t *rapid.T) {
	at, before := m.advance(t), m.p.Snapshot()
	evs, err := m.p.ReleaseExpiredHold(at)
	switch {
	case m.state.Terminal():
		m.step(t, "releaseExpired", before, evs, err, ErrPromiseClosed, nil, 0, nil)
	case m.state != StateProvisional || at.Before(m.hold):
		m.step(t, "releaseExpired", before, evs, err, shared.ErrIllegalTransition, nil, 0, nil)
	default:
		want := []shared.Event{PromiseReleased{Header: m.hdr(0), PromiseID: "prm-1", Reason: ReleaseHoldExpired}}
		m.step(t, "releaseExpired", before, evs, err, nil, want, 1, func() { m.state, m.holds = StateReleased, false })
	}
}

// adoptLapsed: a RELEASED promise (hold expired) or a PROVISIONAL one past its hold takes the order and is AT_RISK
// with HOLD_LAPSED, holding no capacity; a provisional promise is released first (two events).
func (m *promiseModel) adoptLapsed(t *rapid.T) {
	order, group := m.drawOrder(t)
	at, before := m.advance(t), m.p.Snapshot()
	evs, err := m.p.AdoptLapsed(order, group, at)
	adopt := func(released bool) {
		var want []shared.Event
		if released {
			want = append(want, PromiseReleased{Header: m.hdr(0), PromiseID: "prm-1", Reason: ReleaseHoldExpired})
		}
		want = append(want, PromiseAtRisk{Header: m.hdr(len(want)), PromiseID: "prm-1", OrderID: order, Reason: ReasonHoldLapsed, DetectedAt: at})
		m.step(t, "adoptLapsed", before, evs, err, nil, want, int64(len(want)), func() {
			m.state, m.order, m.group, m.reason, m.holds, m.confirmedAt = StateAtRisk, order, group, ReasonHoldLapsed, false, at
		})
	}
	switch {
	case propBadOrder(order, group):
		m.step(t, "adoptLapsed", before, evs, err, shared.ErrValidation, nil, 0, nil)
	case m.state.Active() && m.order == order && m.group == group:
		m.step(t, "adoptLapsed", before, evs, err, nil, nil, 0, nil)
	case m.state.Active():
		m.step(t, "adoptLapsed", before, evs, err, shared.ErrIllegalTransition, nil, 0, nil)
	case m.state == StateProvisional && at.Before(m.hold):
		m.step(t, "adoptLapsed", before, evs, err, shared.ErrIllegalTransition, nil, 0, nil)
	case m.state == StateProvisional:
		adopt(true)
	case m.state == StateReleased:
		adopt(false)
	default:
		m.step(t, "adoptLapsed", before, evs, err, ErrPromiseClosed, nil, 0, nil)
	}
}

// rehome points an active promise at another node and book without an event; the terms and state stay.
func (m *promiseModel) rehome(t *rapid.T) {
	node := rapid.SampledFrom([]string{"n1", "n2", "n3"}).Draw(t, "node")
	w, book := propWitness(node), node+":d1"
	switch rapid.IntRange(0, 5).Draw(t, "broken") {
	case 0:
		w.NodeID = "bad id"
	case 1:
		book = ""
	}
	before := m.p.Snapshot()
	err := m.p.Rehome(w, book, nil)
	switch {
	case book == "":
		m.step(t, "rehome", before, nil, err, shared.ErrValidation, nil, 0, nil)
	case m.state.Terminal():
		m.step(t, "rehome", before, nil, err, ErrPromiseClosed, nil, 0, nil)
	case !m.state.Active():
		m.step(t, "rehome", before, nil, err, shared.ErrIllegalTransition, nil, 0, nil)
	case w.NodeID != node:
		m.step(t, "rehome", before, nil, err, shared.ErrValidation, nil, 0, nil)
	default:
		m.step(t, "rehome", before, nil, err, nil, nil, 1, func() { m.node, m.book = node, book })
	}
}

// promiseView is everything observable about a promise through its getters.
type promiseView struct {
	State                            State
	Version                          int64
	Order                            string
	Group                            int
	AtRisk, Cancel, Release          string
	Unkeepable, Holds                bool
	Revisions, Rank                  int
	Latest, HoldExpires, ConfirmedAt time.Time
	Node, Book                       string
	Judgement                        *Judgement
}

func (m *promiseModel) want() promiseView {
	release := ""
	if !m.holds {
		release = ReleaseHoldExpired
	}
	return promiseView{
		State: m.state, Version: m.version, Order: m.order, Group: m.group, AtRisk: m.reason, Cancel: m.cancel, Release: release,
		Unkeepable: m.unk, Holds: m.holds, Revisions: m.nRevised, Rank: m.rank, Latest: m.latest, HoldExpires: m.hold,
		ConfirmedAt: m.confirmedAt, Node: m.node, Book: m.book, Judgement: m.judged,
	}
}

func viewOf(p *Promise) promiseView {
	return promiseView{
		State: p.State(), Version: p.Version(), Order: p.OrderID(), Group: p.GroupNo(), AtRisk: p.AtRiskReason(), Cancel: p.CancelReason(),
		Release: p.ReleaseReason(), Unkeepable: p.Unkeepable(), Holds: p.HoldsCapacity(), Revisions: len(p.Revisions()), Rank: p.Terms().Tier.Rank(),
		Latest: p.Terms().Window.Latest, HoldExpires: p.HoldExpiresAt(), ConfirmedAt: p.ConfirmedAt(), Node: p.Witness().NodeID, Book: p.BookID(),
		Judgement: p.Judgement(),
	}
}

// check holds after every action: the observable state is the model's (so a terminal state stays final and the
// version only grows by what the calls reported), and the persisted form always restores to the same promise.
func (m *promiseModel) check(t *rapid.T) {
	if got, want := viewOf(m.p), m.want(); !reflect.DeepEqual(got, want) {
		t.Fatalf("promise drifted from the model:\n got %+v\nwant %+v", got, want)
	}
	snap := m.p.Snapshot()
	back, err := Restore(snap)
	if err != nil {
		t.Fatalf("the persisted form of a %s promise does not restore: %v\n%+v", m.state, err, snap)
	}
	if got := back.Snapshot(); !reflect.DeepEqual(got, snap) {
		t.Fatalf("snapshot -> restore -> snapshot changed the promise:\n%+v\n%+v", snap, got)
	}
}

func runPromiseModel(t *testing.T, cov *modelCoverage) {
	rapid.Check(t, func(t *rapid.T) {
		tier := rapid.SampledFrom(propTierPool).Draw(t, "tier")
		p, err := propMade(tier, propT0.Add(30*time.Hour))
		if err != nil {
			t.Fatalf("make: %v", err)
		}
		m := &promiseModel{
			p: p, now: propT0, state: StateProvisional, holds: true, hold: propT0.Add(15 * time.Minute),
			latest: propT0.Add(30 * time.Hour), rank: tier.Rank(), node: "n1", book: "n1:d1", version: 1,
		}
		cov.repeat(t, map[string]func(*rapid.T){
			"confirm": m.confirm, "flagAtRisk": m.flagAtRisk, "clearRisk": m.clearRisk, "markUnkeepable": m.markUnkeepable,
			"revise": m.revise, "judge": m.judge, "cancel": m.cancelPromise, "releaseExpired": m.releaseExpired,
			"adoptLapsed": m.adoptLapsed, "rehome": m.rehome,
		}, m.check, func() string { return string(m.state) })
	})
}

// TestPromiseLifecycleModelProp drives a promise through arbitrary sequences of every command (with malformed
// inputs among them) and a clock that only moves forward, against the transition table written out as an oracle:
// every accepted call raises exactly the events the model builds, every refused one names its error and changes
// nothing, and every state restores from its persisted form.
func TestPromiseLifecycleModelProp(t *testing.T) { runPromiseModel(t, nil) }

// TestPromiseLifecycleModelPropCoverage: across one run of the model every command ran and every state after
// PROVISIONAL was reached, so the model above is not passing on shallow sequences.
func TestPromiseLifecycleModelPropCoverage(t *testing.T) {
	cov := newModelCoverage()
	runPromiseModel(t, cov)
	cov.require(t, string(StateConfirmed), string(StateAtRisk), string(StateKept), string(StateBroken), string(StateReleased), string(StateCancelled))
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
