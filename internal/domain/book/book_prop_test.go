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

// bookModel is the oracle: a ledger of two counters against the share, written out independently of book.go.
type bookModel struct {
	b            *Book
	now          time.Time
	share        int
	prov, conf   int
	closed       bool
	cutoff, hold time.Time
	version      int64
}

func (m *bookModel) tick(t *rapid.T) time.Time {
	m.now = m.now.Add(time.Duration(rapid.IntRange(0, 40).Draw(t, "advanceMinutes")) * time.Minute)
	return m.now
}

// refused checks that a refused call names the right error and changes nothing.
func (m *bookModel) refused(t *rapid.T, name string, before Snapshot, err, want error) {
	if !errors.Is(err, want) {
		t.Fatalf("%s: got %v, want %v (provisional %d confirmed %d share %d closed %t)", name, err, want, m.prov, m.conf, m.share, m.closed)
	}
	if after := m.b.Snapshot(); !reflect.DeepEqual(before, after) {
		t.Fatalf("%s was refused but changed the book:\n%+v\n%+v", name, before, after)
	}
}

func (m *bookModel) holdOne(t *rapid.T) {
	at, before := m.tick(t), m.b.Snapshot()
	evs, err := m.b.Hold(at)
	switch {
	case m.closed || !at.Before(m.hold):
		m.refused(t, "hold", before, err, ErrBookClosed)
	case m.prov+m.conf >= m.share:
		m.refused(t, "hold", before, err, ErrPromiseCapacityExhausted)
	default:
		if err != nil {
			t.Fatalf("hold: %v", err)
		}
		m.prov++
		m.version++
		if exhausted := m.prov+m.conf == m.share; exhausted != (len(evs) == 1) {
			t.Fatalf("hold filling the book = %t but raised %d events", exhausted, len(evs))
		}
	}
}

func (m *bookModel) confirmHold(t *rapid.T) {
	before := m.b.Snapshot()
	err := m.b.ConfirmHold()
	if m.prov < 1 {
		m.refused(t, "confirmHold", before, err, ErrCapacityUnderflow)
		return
	}
	if err != nil {
		t.Fatalf("confirmHold: %v", err)
	}
	m.prov, m.conf, m.version = m.prov-1, m.conf+1, m.version+1
}

func (m *bookModel) releaseProvisional(t *rapid.T) {
	before := m.b.Snapshot()
	err := m.b.ReleaseProvisional()
	if m.prov < 1 {
		m.refused(t, "releaseProvisional", before, err, ErrCapacityUnderflow)
		return
	}
	if err != nil {
		t.Fatalf("releaseProvisional: %v", err)
	}
	m.prov, m.version = m.prov-1, m.version+1
}

func (m *bookModel) releaseConfirmed(t *rapid.T) {
	before := m.b.Snapshot()
	err := m.b.ReleaseConfirmed()
	if m.conf < 1 {
		m.refused(t, "releaseConfirmed", before, err, ErrCapacityUnderflow)
		return
	}
	if err != nil {
		t.Fatalf("releaseConfirmed: %v", err)
	}
	m.conf, m.version = m.conf-1, m.version+1
}

func (m *bookModel) closeBook(t *rapid.T) {
	at, before := m.tick(t), m.b.Snapshot()
	err := m.b.Close(at)
	if m.closed || at.Before(m.cutoff) {
		m.refused(t, "close", before, err, shared.ErrIllegalTransition)
		return
	}
	if err != nil {
		t.Fatalf("close: %v", err)
	}
	m.closed, m.version = true, m.version+1
}

// check: the counters are the model's and never leave 0 <= provisional + confirmed <= share (even on a CLOSED book,
// where confirming and releasing stay legal), room is the difference, and the persisted form always restores.
func (m *bookModel) check(t *rapid.T) {
	b := m.b
	if b.Provisional() != m.prov || b.Confirmed() != m.conf || b.Version() != m.version || (b.State() == StateClosed) != m.closed || b.Room() != m.share-m.prov-m.conf {
		t.Fatalf("book %d/%d v%d room %d, model %d/%d v%d", b.Provisional(), b.Confirmed(), b.Version(), b.Room(), m.prov, m.conf, m.version)
	}
	if b.Provisional() < 0 || b.Confirmed() < 0 || b.Room() < 0 {
		t.Fatalf("capacity left its bounds: %d provisional, %d confirmed, share %d", b.Provisional(), b.Confirmed(), b.Share())
	}
	snap := b.Snapshot()
	back, err := Restore(snap)
	if err != nil || !reflect.DeepEqual(back.Snapshot(), snap) {
		t.Fatalf("book does not survive snapshot -> restore: %v\n%+v", err, snap)
	}
}

// TestBookCapacityLedgerProp drives a book through arbitrary holds, confirmations, releases and closes.
func TestBookCapacityLedgerProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		share := rapid.IntRange(1, 6).Draw(t, "share")
		cutoff := propT0.Add(time.Duration(rapid.IntRange(1, 240).Draw(t, "cutoffMinutes")) * time.Minute)
		hold := cutoff.Add(-time.Duration(rapid.IntRange(0, 60).Draw(t, "handlingMinutes")) * time.Minute)
		b, err := Open(Opening{NodeID: "n1", PickupDepartureID: "d1", CutoffAt: cutoff, HoldDeadlineAt: hold, Share: share})
		if err != nil {
			t.Fatalf("open: %v", err)
		}
		m := &bookModel{b: b, now: propT0, share: share, cutoff: cutoff, hold: hold, version: 1}
		t.Repeat(map[string]func(*rapid.T){
			"hold": m.holdOne, "confirm": m.confirmHold, "releaseProvisional": m.releaseProvisional,
			"releaseConfirmed": m.releaseConfirmed, "close": m.closeBook, "": m.check,
		})
	})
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
