package promise

import (
	"errors"
	"testing"
	"time"

	"github.com/claudioed/delivery-promise/internal/domain/shared"
)

func later(p *Promise, by time.Duration) shared.Window {
	w := p.Terms().Window
	w.Earliest, w.Latest = w.Earliest.Add(by), w.Latest.Add(by)
	return w
}

func confirmedPromise(t *testing.T) *Promise {
	t.Helper()
	p, _, err := Make(making(), t0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Confirm("ord-1", 1, t0); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestReschedule(t *testing.T) {
	p := confirmedPromise(t)
	before, book := p.Terms(), p.BookID()
	want := later(p, 24*time.Hour)
	events, err := p.Reschedule(want, "W-next", t0)
	if err != nil || len(events) != 1 {
		t.Fatalf("events = %v, err = %v", events, err)
	}
	if e, ok := events[0].(PromiseRevised); !ok || e.Reason != ReasonCustomerRequested {
		t.Fatalf("event = %+v", events[0])
	}
	got := p.Terms()
	if !got.Window.Latest.Equal(want.Latest) || got.Tier != before.Tier || !got.ShipBy.Equal(before.ShipBy) {
		t.Fatalf("terms = %+v", got)
	}
	if p.Witness().DeliveryWaveID != "W-next" || p.BookID() != book || p.State() != StateConfirmed || !p.Rescheduled() {
		t.Fatalf("wave = %s, state = %s", p.Witness().DeliveryWaveID, p.State())
	}
}

func TestRescheduleRefuses(t *testing.T) {
	p := confirmedPromise(t)
	if p.Rescheduled() {
		t.Fatal("a new promise was never moved")
	}
	try := func(by time.Duration, want error) {
		t.Helper()
		if _, err := p.Reschedule(later(p, by), "W-next", t0); !errors.Is(err, want) {
			t.Errorf("by %s: err = %v, want %v", by, err, want)
		}
	}
	try(0, ErrRevisionMovesEarlier)
	try(-time.Minute, ErrRevisionMovesEarlier)
	if _, err := p.FlagAtRisk("PACKAGE_EXCEPTION", t0); err != nil {
		t.Fatal(err)
	}
	try(24*time.Hour, shared.ErrIllegalTransition)
	if _, err := p.Cancel("x", t0); err != nil {
		t.Fatal(err)
	}
	try(24*time.Hour, ErrPromiseClosed)
}
