package promise

import (
	"fmt"
	"slices"
	"time"

	"github.com/claudioed/delivery-promise/internal/domain/shared"
)

// ReasonCustomerRequested is the revision reason of a reschedule the shopper
// asked for (ADR 0037).
const ReasonCustomerRequested = "CUSTOMER_REQUESTED"

// Reschedule moves the last leg of a CONFIRMED promise to a later window on
// the wave waveID (ADR 0037). Tier, shipBy, basis, departures and book stay, so
// no capacity moves. It appends a Revision with the reason CUSTOMER_REQUESTED
// and raises PromiseRevised. A window that does not end later than the current
// one is ErrRevisionMovesEarlier; a CONSOLIDATED promise and a path with no
// delivery wave (carrier, NOMINAL) cannot be rescheduled.
func (p *Promise) Reschedule(window shared.Window, waveID string, now time.Time) ([]shared.Event, error) {
	if err := p.closed(); err != nil {
		return nil, err
	}
	if p.state != StateConfirmed || p.terms.Tier == shared.TierConsolidated || p.witness.DeliveryWaveID == "" {
		return nil, p.illegal("Reschedule")
	}
	if !window.Latest.After(p.terms.Window.Latest) {
		return nil, fmt.Errorf("%w: %s is not after %s", ErrRevisionMovesEarlier, window.Latest.UTC().Format(time.RFC3339), p.terms.Window.Latest.Format(time.RFC3339))
	}
	terms, witness := p.terms, p.witness.Clone()
	terms.Window, witness.DeliveryWaveID = window, waveID
	return p.Revise(Revising{Terms: terms, Witness: witness, BookID: p.bookID, Reason: ReasonCustomerRequested}, now)
}

// Rescheduled reports whether the shopper ever moved the delivery.
func (p *Promise) Rescheduled() bool {
	return slices.ContainsFunc(p.revisions, func(r Revision) bool { return r.Reason == ReasonCustomerRequested })
}
