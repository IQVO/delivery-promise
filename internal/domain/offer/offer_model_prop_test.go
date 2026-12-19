package offer

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/claudioed/delivery-promise/internal/domain/shared"
)

var propNow = time.Date(2026, 10, 22, 19, 5, 0, 0, time.UTC)

// propQuote is a valid NEXT_DAY quote whose TTL is ttl and whose expiry the search computed as propNow + ttl.
func propQuote(ttl time.Duration) Quote {
	return Quote{
		ID: "off-1", GroupNo: 1, DestinationPrefix: "787", Tier: shared.TierNextDay,
		Lines:   []shared.Line{{CatalogItemID: "ci-1", Quantity: 1}},
		Window:  shared.Window{Earliest: propNow.Add(18 * time.Hour), Latest: propNow.Add(30 * time.Hour), TimeZone: "America/Chicago"},
		Witness: shared.Witness{NodeID: "n1", PickupDepartureID: "d1", DeliveryWaveID: "w1"},
		Basis:   shared.BasisScheduled, PolicyVersion: "v1", TTL: ttl, ExpiresAt: propNow.Add(ttl),
		LatestMeetableAt: propNow.Add(time.Hour), PickupCutoffAt: propNow.Add(2 * time.Hour), CapacityBand: shared.BandTight,
	}
}

// propQuotedEvent is the DeliveryOfferQuoted the model expects for q quoted at propNow.
func propQuotedEvent(q Quote) DeliveryOfferQuoted {
	return DeliveryOfferQuoted{
		Header: shared.Header{Version: 1, At: propNow}, OfferID: q.ID, Tier: q.Tier, DestinationPrefix: q.DestinationPrefix,
		NodeID: q.Witness.NodeID, Window: q.Window, Basis: q.Basis, Confidence: q.Confidence, PolicyVersion: q.PolicyVersion,
		ExpiresAt: q.ExpiresAt, CapacityBand: q.CapacityBand, ConsolidationEligible: q.ConsolidationEligible,
	}
}

// offerModel is the oracle of the offer lifecycle: QUOTED until consumed (before expiresAt) or expired (from
// expiresAt on); both are final and record the instant they happened.
type offerModel struct {
	o        *Offer
	now      time.Time
	expires  time.Time
	state    State
	closedAt time.Time
	version  int64
}

func (m *offerModel) tick(t *rapid.T) time.Time {
	m.now = m.now.Add(time.Duration(rapid.IntRange(0, 6).Draw(t, "advanceMinutes")) * time.Minute)
	return m.now
}

// expect checks a call against the model: a predicted refusal names its error and changes nothing; an accepted
// call moves the offer to next at the current instant and bumps the version.
func (m *offerModel) expect(t *rapid.T, name string, before Snapshot, err, want error, next State) {
	t.Helper()
	switch {
	case want != nil && !errors.Is(err, want):
		t.Fatalf("%s from %s: got %v, want %v", name, m.state, err, want)
	case want != nil:
		if after := m.o.Snapshot(); !reflect.DeepEqual(before, after) {
			t.Fatalf("%s was refused but changed the offer:\n%+v\n%+v", name, before, after)
		}
	case err != nil:
		t.Fatalf("%s from %s: %v", name, m.state, err)
	default:
		m.state, m.closedAt, m.version = next, m.now, m.version+1
	}
}

func (m *offerModel) consume(t *rapid.T) {
	at, before := m.tick(t), m.o.Snapshot()
	var want error
	if m.state != StateQuoted || !at.Before(m.expires) {
		want = ErrOfferNotQuotable
	}
	m.expect(t, "consume", before, m.o.Consume(at), want, StateConsumed)
}

func (m *offerModel) expire(t *rapid.T) {
	at, before := m.tick(t), m.o.Snapshot()
	var want error
	if m.state != StateQuoted || at.Before(m.expires) {
		want = shared.ErrIllegalTransition
	}
	m.expect(t, "expire", before, m.o.Expire(at), want, StateExpired)
}

// observe asks Quotable at an instant around the expiry (exactly at it included) without moving the clock.
func (m *offerModel) observe(t *rapid.T) {
	at := m.expires.Add(time.Duration(rapid.IntRange(-2, 1).Draw(t, "observeMinutesFromExpiry")) * time.Minute)
	if want := m.state == StateQuoted && at.Before(m.expires); m.o.Quotable(at) != want {
		t.Fatalf("Quotable(%s) = %t in %s (expires %s)", at, m.o.Quotable(at), m.state, m.expires)
	}
}

func (m *offerModel) check(t *rapid.T) {
	o := m.o
	if o.State() != m.state || o.Version() != m.version || !o.ClosedAt().Equal(m.closedAt) || !o.ExpiresAt().Equal(m.expires) {
		t.Fatalf("offer %s v%d closed %s expires %s, model %s v%d closed %s expires %s", o.State(), o.Version(), o.ClosedAt(), o.ExpiresAt(), m.state, m.version, m.closedAt, m.expires)
	}
	if want := m.state == StateQuoted && m.now.Before(m.expires); o.Quotable(m.now) != want {
		t.Fatalf("Quotable(%s) = %t in %s (expires %s)", m.now, o.Quotable(m.now), m.state, m.expires)
	}
	snap := o.Snapshot()
	back, err := Restore(snap)
	if err != nil || !reflect.DeepEqual(back.Snapshot(), snap) {
		t.Fatalf("offer does not survive snapshot -> restore: %v\n%+v", err, snap)
	}
}

func runOfferModel(t *testing.T, cov *modelCoverage) {
	rapid.Check(t, func(t *rapid.T) {
		ttl := time.Duration(rapid.IntRange(1, 20).Draw(t, "ttlMinutes")) * time.Minute
		q := propQuote(ttl)
		o, evs, err := New(q, propNow)
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		if want := []shared.Event{propQuotedEvent(q)}; !reflect.DeepEqual(evs, want) {
			t.Fatalf("New raised %+v, want %+v", evs, want)
		}
		if o.State() != StateQuoted || !o.QuotedAt().Equal(propNow) || !o.OrderByAt().Equal(q.LatestMeetableAt) || o.CapacityBand() != q.CapacityBand {
			t.Fatalf("new offer %+v", o.Snapshot())
		}
		m := &offerModel{o: o, now: propNow, expires: propNow.Add(ttl), state: StateQuoted, version: 1}
		cov.repeat(t, map[string]func(*rapid.T){"consume": m.consume, "expire": m.expire, "observe": m.observe}, m.check,
			func() string { return string(m.state) })
	})
}

// TestOfferLifecycleModelProp: a QUOTED offer is consumed only before it expires, expired only from expiresAt on, never
// both and never again; a refused call changes nothing, the closing instant is recorded, and the persisted form always
// restores. New raises exactly one DeliveryOfferQuoted that carries the quote.
func TestOfferLifecycleModelProp(t *testing.T) { runOfferModel(t, nil) }

// TestOfferLifecycleModelPropCoverage: every command ran, and both final states were reached.
func TestOfferLifecycleModelPropCoverage(t *testing.T) {
	cov := newModelCoverage()
	runOfferModel(t, cov)
	cov.require(t, string(StateConsumed), string(StateExpired))
}

// propPredictNew is the refusal the documented bounds predict for q (expiry minutes after propNow), nil if none.
func propPredictNew(q Quote, expiry int) error {
	switch {
	case len(q.PolicyVersion) < 1 || len(q.PolicyVersion) > shared.MaxID || q.GroupNo < 1 || q.GroupNo > shared.MaxLines:
		return shared.ErrValidation
	case expiry < 1 || q.ExpiresAt.After(propNow.Add(q.TTL)) || q.ExpiresAt.After(q.LatestMeetableAt):
		return ErrOfferExpiryTooLate
	}
	return nil
}

// TestNewAcceptsExactlyTheBoundedQuotesProp: New accepts a quote exactly when its policy version is 1..MaxID
// characters, its group number is 1..MaxLines and its expiry is after now and no later than now + TTL or the latest
// meetable instant (both bounds inclusive); a refused quote builds no offer and raises nothing, with the documented
// error.
func TestNewAcceptsExactlyTheBoundedQuotesProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		q := propQuote(10 * time.Minute)
		policyLen := rapid.SampledFrom([]int{0, 1, shared.MaxID, shared.MaxID + 1}).Draw(t, "policyVersionLength")
		q.PolicyVersion = strings.Repeat("v", policyLen)
		q.GroupNo = rapid.SampledFrom([]int{0, 1, shared.MaxLines, shared.MaxLines + 1}).Draw(t, "groupNo")
		q.LatestMeetableAt = propNow.Add(time.Duration(rapid.IntRange(1, 20).Draw(t, "meetableMinutes")) * time.Minute)
		expiry := rapid.IntRange(-1, 21).Draw(t, "expiryMinutes")
		q.ExpiresAt = propNow.Add(time.Duration(expiry) * time.Minute)

		o, evs, err := New(q, propNow)
		if want := propPredictNew(q, expiry); want != nil {
			if !errors.Is(err, want) || o != nil || len(evs) != 0 {
				t.Fatalf("New(policy %d chars, group %d, expiry %+dmin, meetable %s) = %v, %d events, %v; want %v", policyLen, q.GroupNo, expiry, q.LatestMeetableAt, o, len(evs), err, want)
			}
			return
		}
		if err != nil {
			t.Fatalf("New(policy %d chars, group %d, expiry %+dmin): %v", policyLen, q.GroupNo, expiry, err)
		}
		if wantEvs := []shared.Event{propQuotedEvent(q)}; !reflect.DeepEqual(evs, wantEvs) || o.GroupNo() != q.GroupNo || o.PolicyVersion() != q.PolicyVersion {
			t.Fatalf("New raised %+v, want %+v", evs, wantEvs)
		}
	})
}
