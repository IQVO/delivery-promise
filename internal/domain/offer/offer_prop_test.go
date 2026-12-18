package offer

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/claudioed/delivery-promise/internal/domain/shared"
)

var propNow = time.Date(2026, 10, 22, 19, 5, 0, 0, time.UTC)

// offerModel is the oracle of the offer lifecycle: QUOTED until consumed (before expiresAt) or expired (from
// expiresAt on); both are final.
type offerModel struct {
	o       *Offer
	now     time.Time
	expires time.Time
	state   State
	version int64
}

func (m *offerModel) tick(t *rapid.T) time.Time {
	m.now = m.now.Add(time.Duration(rapid.IntRange(0, 6).Draw(t, "advanceMinutes")) * time.Minute)
	return m.now
}

func (m *offerModel) refused(t *rapid.T, name string, before Snapshot, err, want error) {
	if !errors.Is(err, want) {
		t.Fatalf("%s from %s: got %v, want %v", name, m.state, err, want)
	}
	if after := m.o.Snapshot(); !reflect.DeepEqual(before, after) {
		t.Fatalf("%s was refused but changed the offer:\n%+v\n%+v", name, before, after)
	}
}

func (m *offerModel) consume(t *rapid.T) {
	at, before := m.tick(t), m.o.Snapshot()
	err := m.o.Consume(at)
	if m.state != StateQuoted || !at.Before(m.expires) {
		m.refused(t, "consume", before, err, ErrOfferNotQuotable)
		return
	}
	if err != nil {
		t.Fatalf("consume: %v", err)
	}
	m.state, m.version = StateConsumed, m.version+1
}

func (m *offerModel) expire(t *rapid.T) {
	at, before := m.tick(t), m.o.Snapshot()
	err := m.o.Expire(at)
	if m.state != StateQuoted || at.Before(m.expires) {
		m.refused(t, "expire", before, err, shared.ErrIllegalTransition)
		return
	}
	if err != nil {
		t.Fatalf("expire: %v", err)
	}
	m.state, m.version = StateExpired, m.version+1
}

func (m *offerModel) check(t *rapid.T) {
	o := m.o
	if o.State() != m.state || o.Version() != m.version {
		t.Fatalf("offer %s v%d, model %s v%d", o.State(), o.Version(), m.state, m.version)
	}
	if want := m.state == StateQuoted && m.now.Before(m.expires); o.Quotable(m.now) != want {
		t.Fatalf("Quotable(%s) = %t in %s (expires %s)", m.now, o.Quotable(m.now), m.state, m.expires)
	}
	if (m.state == StateQuoted) != o.ClosedAt().IsZero() {
		t.Fatalf("closedAt %s in state %s", o.ClosedAt(), m.state)
	}
	snap := o.Snapshot()
	back, err := Restore(snap)
	if err != nil || !reflect.DeepEqual(back.Snapshot(), snap) {
		t.Fatalf("offer does not survive snapshot -> restore: %v\n%+v", err, snap)
	}
}

// TestOfferLifecycleModelProp: a QUOTED offer is consumed only before it expires, expired only from expiresAt on, never
// both and never again; a refused call changes nothing and the persisted form always restores.
func TestOfferLifecycleModelProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		ttl := time.Duration(rapid.IntRange(1, 20).Draw(t, "ttlMinutes")) * time.Minute
		o, _, err := New(Quote{
			ID: "off-1", GroupNo: 1, DestinationPrefix: "787", Tier: shared.TierNextDay,
			Lines:   []shared.Line{{CatalogItemID: "ci-1", Quantity: 1}},
			Window:  shared.Window{Earliest: propNow.Add(18 * time.Hour), Latest: propNow.Add(30 * time.Hour), TimeZone: "America/Chicago"},
			Witness: shared.Witness{NodeID: "n1", PickupDepartureID: "d1", DeliveryWaveID: "w1"},
			Basis:   shared.BasisScheduled, PolicyVersion: "v1", TTL: ttl, ExpiresAt: propNow.Add(ttl),
			LatestMeetableAt: propNow.Add(time.Hour), PickupCutoffAt: propNow.Add(2 * time.Hour),
		}, propNow)
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		m := &offerModel{o: o, now: propNow, expires: propNow.Add(ttl), state: StateQuoted, version: 1}
		t.Repeat(map[string]func(*rapid.T){"consume": m.consume, "expire": m.expire, "": m.check})
	})
}
