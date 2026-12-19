package book

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/claudioed/delivery-promise/internal/domain/shared"
)

var propT0 = time.Date(2026, 10, 22, 12, 0, 0, 0, time.UTC)

// bookModel is the oracle: a ledger of two counters against the share, an OPEN/CLOSED flag and the model's own
// clock, written out independently of book.go.
type bookModel struct {
	b            *Book
	now          time.Time
	share        int
	prov, conf   int
	closed       bool
	closedAt     time.Time
	cutoff, hold time.Time
	version      int64
}

func (m *bookModel) tick(t *rapid.T) time.Time {
	m.now = m.now.Add(time.Duration(rapid.IntRange(0, 40).Draw(t, "advanceMinutes")) * time.Minute)
	return m.now
}

// expect checks one call against the model: a predicted refusal names its error (errors.Is) and changes nothing,
// an accepted call returns no error and the model applies the update.
func (m *bookModel) expect(t *rapid.T, name string, before Snapshot, err, want error, apply func()) {
	t.Helper()
	switch {
	case want != nil && !errors.Is(err, want):
		t.Fatalf("%s: got %v, want %v (provisional %d confirmed %d share %d closed %t)", name, err, want, m.prov, m.conf, m.share, m.closed)
	case want != nil:
		if after := m.b.Snapshot(); !reflect.DeepEqual(before, after) {
			t.Fatalf("%s was refused but changed the book:\n%+v\n%+v", name, before, after)
		}
	case err != nil:
		t.Fatalf("%s: %v", name, err)
	default:
		m.version++
		apply()
	}
}

// predictHold is the refusal the model expects for a hold at at (nil = accepted).
func (m *bookModel) predictHold(at time.Time) error {
	switch {
	case m.closed || !at.Before(m.hold):
		return ErrBookClosed
	case m.prov+m.conf >= m.share:
		return ErrPromiseCapacityExhausted
	}
	return nil
}

func (m *bookModel) holdOne(t *rapid.T) {
	at, before := m.tick(t), m.b.Snapshot()
	evs, err := m.b.Hold(at)
	want := m.predictHold(at)
	if want != nil && len(evs) != 0 {
		t.Fatalf("a refused hold raised %d events", len(evs))
	}
	m.expect(t, "hold", before, err, want, func() { m.prov++ })
	if want != nil {
		return
	}
	var wantEvs []shared.Event
	if m.prov+m.conf == m.share {
		wantEvs = []shared.Event{PromiseBookExhausted{
			Header: shared.Header{Version: m.version, At: at}, BookID: "n1:d1", NodeID: "n1", PickupDepartureID: "d1", Share: m.share,
		}}
	}
	if !reflect.DeepEqual(evs, wantEvs) {
		t.Fatalf("hold (%d+%d of %d) raised %+v, want %+v", m.prov, m.conf, m.share, evs, wantEvs)
	}
}

func (m *bookModel) confirmHold(t *rapid.T) {
	before := m.b.Snapshot()
	var want error
	if m.prov < 1 {
		want = ErrCapacityUnderflow
	}
	m.expect(t, "confirmHold", before, m.b.ConfirmHold(), want, func() { m.prov, m.conf = m.prov-1, m.conf+1 })
}

func (m *bookModel) releaseProvisional(t *rapid.T) {
	before := m.b.Snapshot()
	var want error
	if m.prov < 1 {
		want = ErrCapacityUnderflow
	}
	m.expect(t, "releaseProvisional", before, m.b.ReleaseProvisional(), want, func() { m.prov-- })
}

func (m *bookModel) releaseConfirmed(t *rapid.T) {
	before := m.b.Snapshot()
	var want error
	if m.conf < 1 {
		want = ErrCapacityUnderflow
	}
	m.expect(t, "releaseConfirmed", before, m.b.ReleaseConfirmed(), want, func() { m.conf-- })
}

func (m *bookModel) closeBook(t *rapid.T) {
	at, before := m.tick(t), m.b.Snapshot()
	var want error
	if m.closed || at.Before(m.cutoff) {
		want = shared.ErrIllegalTransition
	}
	m.expect(t, "close", before, m.b.Close(at), want, func() { m.closed, m.closedAt = true, at })
}

// bookView is everything observable about a book through its getters.
type bookView struct {
	ID                                  ID
	Node, Pickup                        string
	Cutoff, Hold, ClosedAt              time.Time
	Share, Provisional, Confirmed, Room int
	State                               State
	Version                             int64
}

func (m *bookModel) want() bookView {
	state := StateOpen
	if m.closed {
		state = StateClosed
	}
	return bookView{
		ID: "n1:d1", Node: "n1", Pickup: "d1", Cutoff: m.cutoff, Hold: m.hold, ClosedAt: m.closedAt, Share: m.share,
		Provisional: m.prov, Confirmed: m.conf, Room: m.share - m.prov - m.conf, State: state, Version: m.version,
	}
}

func bookViewOf(b *Book) bookView {
	return bookView{
		ID: b.ID(), Node: b.NodeID(), Pickup: b.PickupDepartureID(), Cutoff: b.CutoffAt(), Hold: b.HoldDeadlineAt(), ClosedAt: b.ClosedAt(),
		Share: b.Share(), Provisional: b.Provisional(), Confirmed: b.Confirmed(), Room: b.Room(), State: b.State(), Version: b.Version(),
	}
}

// check: the book is the model's (counters, room, state, closedAt, version) and never leaves
// 0 <= provisional + confirmed <= share (even on a CLOSED book, where confirming and releasing stay legal), and
// the persisted form always restores to the same book.
func (m *bookModel) check(t *rapid.T) {
	if got, want := bookViewOf(m.b), m.want(); !reflect.DeepEqual(got, want) {
		t.Fatalf("book drifted from the model:\n got %+v\nwant %+v", got, want)
	}
	if m.b.Provisional() < 0 || m.b.Confirmed() < 0 || m.b.Room() < 0 {
		t.Fatalf("capacity left its bounds: %d provisional, %d confirmed, share %d", m.b.Provisional(), m.b.Confirmed(), m.b.Share())
	}
	snap := m.b.Snapshot()
	back, err := Restore(snap)
	if err != nil || !reflect.DeepEqual(back.Snapshot(), snap) {
		t.Fatalf("book does not survive snapshot -> restore: %v\n%+v", err, snap)
	}
}

func (m *bookModel) label() string {
	switch {
	case m.closed:
		return string(StateClosed)
	case m.prov+m.conf == m.share:
		return "OPEN_FULL"
	}
	return string(StateOpen)
}

func runBookModel(t *testing.T, cov *modelCoverage) {
	rapid.Check(t, func(t *rapid.T) {
		share := rapid.IntRange(1, 6).Draw(t, "share")
		cutoff := propT0.Add(time.Duration(rapid.IntRange(1, 240).Draw(t, "cutoffMinutes")) * time.Minute)
		hold := cutoff.Add(-time.Duration(rapid.IntRange(0, 60).Draw(t, "handlingMinutes")) * time.Minute)
		b, err := Open(Opening{NodeID: "n1", PickupDepartureID: "d1", CutoffAt: cutoff, HoldDeadlineAt: hold, Share: share})
		if err != nil {
			t.Fatalf("open: %v", err)
		}
		m := &bookModel{b: b, now: propT0, share: share, cutoff: cutoff, hold: hold, version: 1}
		cov.repeat(t, map[string]func(*rapid.T){
			"hold": m.holdOne, "confirm": m.confirmHold, "releaseProvisional": m.releaseProvisional,
			"releaseConfirmed": m.releaseConfirmed, "close": m.closeBook,
		}, m.check, m.label)
	})
}

// TestBookCapacityLedgerProp drives a book through arbitrary holds, confirmations, releases and closes against a
// two-counter ledger: every accepted call moves the counters and the version as the model says (the hold that fills
// the book raises exactly one PromiseBookExhausted), every refused one names its error and changes nothing.
func TestBookCapacityLedgerProp(t *testing.T) { runBookModel(t, nil) }

// TestBookCapacityLedgerPropCoverage: every command ran, and a book was both filled while OPEN and CLOSED.
func TestBookCapacityLedgerPropCoverage(t *testing.T) {
	cov := newModelCoverage()
	runBookModel(t, cov)
	cov.require(t, "OPEN_FULL", string(StateClosed))
}

// TestOpenAcceptsExactlyTheDocumentedOpeningsProp: Open accepts an opening exactly when both ids are valid, the hold
// deadline is set and not after the cutoff, and the share is 1..MaxShare; an accepted book is OPEN at version 1 with
// nothing held and restores from its persisted form.
func TestOpenAcceptsExactlyTheDocumentedOpeningsProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		node := rapid.SampledFrom([]string{"n1", "", "bad id", "N-AUS3"}).Draw(t, "node")
		pickup := rapid.SampledFrom([]string{"d1", "", "dep-AUS3-1800"}).Draw(t, "pickup")
		share := rapid.SampledFrom([]int{-1, 0, 1, 2, MaxShare, MaxShare + 1}).Draw(t, "share")
		cutoff := propT0.Add(time.Hour)
		holdDelta := rapid.IntRange(-2, 2).Draw(t, "holdDeltaMinutes")
		hold := cutoff.Add(time.Duration(holdDelta) * time.Minute)
		if rapid.IntRange(0, 9).Draw(t, "zeroHold") == 0 {
			hold = time.Time{}
		}
		b, err := Open(Opening{NodeID: node, PickupDepartureID: pickup, CutoffAt: cutoff, HoldDeadlineAt: hold, Share: share})
		if !propOpeningValid(node, pickup, hold, holdDelta, share) {
			if !errors.Is(err, shared.ErrValidation) || b != nil {
				t.Fatalf("Open(%q, %q, hold %+d, share %d) = %v, %v; want a validation error", node, pickup, holdDelta, share, b, err)
			}
			return
		}
		if err != nil {
			t.Fatalf("Open(%q, %q, hold %+d, share %d): %v", node, pickup, holdDelta, share, err)
		}
		propCheckOpened(t, b, MakeID(node, pickup), share)
	})
}

// propOpeningValid is the documented rule of Open: valid ids, a hold deadline that is set and not after the cutoff
// (holdDelta minutes from it), and a share of 1..MaxShare.
func propOpeningValid(node, pickup string, hold time.Time, holdDelta, share int) bool {
	return shared.ValidID(node) && shared.ValidID(pickup) && !hold.IsZero() && holdDelta <= 0 && share >= 1 && share <= MaxShare
}

// propCheckOpened: an opened book is OPEN at version 1 with its whole share as room, and restores.
func propCheckOpened(t *rapid.T, b *Book, id ID, share int) {
	t.Helper()
	if b.ID() != id || b.State() != StateOpen || b.Version() != 1 || b.Room() != share || !b.ClosedAt().IsZero() {
		t.Fatalf("opened book %+v", b.Snapshot())
	}
	if _, err := Restore(b.Snapshot()); err != nil {
		t.Fatalf("an opened book does not restore: %v", err)
	}
}

// TestShareProp: the share is the tighter of the two bounds scaled by the percentage and rounded up, at least 1, at most
// MaxShare, and never shrinks when the percentage grows.
func TestShareProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		maxOrders := rapid.IntRange(0, 5000).Draw(t, "maxOrders")
		throughput := rapid.IntRange(0, 5000).Draw(t, "throughput")
		pct := rapid.IntRange(1, 100).Draw(t, "percent")
		got := Share(maxOrders, throughput, pct)
		base := throughput
		if maxOrders > 0 {
			base = maxOrders
			if throughput > 0 {
				base = min(maxOrders, throughput)
			}
		}
		want := max(1, (base*pct+99)/100)
		if got != want || got < 1 || got > MaxShare {
			t.Fatalf("Share(%d, %d, %d) = %d, want %d", maxOrders, throughput, pct, got, want)
		}
		if pct < 100 && Share(maxOrders, throughput, pct+1) < got {
			t.Fatalf("a bigger percentage shrank the share at %d/%d/%d", maxOrders, throughput, pct)
		}
	})
}

// TestThroughputOrdersProp: a cap carries nothing without a value or a window, at least one order otherwise, never
// shrinks when the window grows, and a DAY cap never carries more than its own value.
func TestThroughputOrdersProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		c := Throughput{Value: rapid.IntRange(0, 500).Draw(t, "value"), PerHour: rapid.Bool().Draw(t, "perHour")}
		window, day := rapid.IntRange(0, 1440).Draw(t, "window"), rapid.IntRange(0, 1440).Draw(t, "day")
		got := ThroughputOrders(c, window, day)
		if c.Value < 1 || window < 1 {
			if got != 0 {
				t.Fatalf("%+v over %d minutes gave %d orders", c, window, got)
			}
			return
		}
		if got < 1 || (!c.PerHour && got > c.Value) || ThroughputOrders(c, window+1, day) < got {
			t.Fatalf("%+v over %d minutes (day %d) gave %d orders", c, window, day, got)
		}
	})
}
