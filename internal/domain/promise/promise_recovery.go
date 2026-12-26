package promise

import (
	"fmt"
	"time"

	"github.com/claudioed/delivery-promise/internal/domain/shared"
)

// Risk reasons the promise itself decides on.
const (
	// ReasonHoldLapsed flags a promise an order was placed on after its hold
	// lapsed: it holds no capacity until a revision books some (ADR 0033).
	ReasonHoldLapsed = "HOLD_LAPSED"
	// ReasonPredictedLate flags a promise whose locked path is running late
	// (ADR 0021); ClearRisk can clear it (ADR 0034).
	ReasonPredictedLate = "PREDICTED_LATE"
	// ReasonDisruption flags a promise a declared disruption makes miss its
	// window (ADR 0038); ClearRisk can clear it too.
	ReasonDisruption = "DISRUPTION"
)

// HoldsCapacity reports whether the promise carries a hold in its book. A
// promise adopted after its hold lapsed holds none until it is revised.
func (p *Promise) HoldsCapacity() bool { return p.releaseReason == "" }

// AdoptLapsed takes in an order placed on a promise whose hold lapsed: a
// RELEASED promise (reason HOLD_EXPIRED), or a PROVISIONAL one past
// holdExpiresAt that the release sweep has not reached yet (it is released
// first, raising PromiseReleased). The promise gets the order and group and
// moves to AT_RISK with the reason HOLD_LAPSED, raising PromiseAtRisk, so the
// at-risk revise loop books capacity again or answers PromiseUnkeepable. It
// holds no capacity until then (ADR 0033). A promise already adopted or
// confirmed for the same order and group is a no-op; for another order, or a
// PROVISIONAL promise still inside its hold, it is an illegal transition.
func (p *Promise) AdoptLapsed(orderID string, groupNo int, now time.Time) ([]shared.Event, error) {
	if !shared.ValidID(orderID) || groupNo < 1 || groupNo > shared.MaxLines {
		return nil, shared.Invalid("orderId and groupNo are required")
	}
	if p.state.Active() {
		if p.orderID == orderID && p.groupNo == groupNo {
			return nil, nil
		}
		return nil, p.illegal("AdoptLapsed for another order")
	}
	var events []shared.Event
	if p.state == StateProvisional {
		released, err := p.ReleaseExpiredHold(now)
		if err != nil {
			return nil, p.illegal("AdoptLapsed inside the hold")
		}
		events = released
	}
	if p.state != StateReleased || p.releaseReason != ReleaseHoldExpired {
		if err := p.closed(); err != nil {
			return nil, fmt.Errorf("AdoptLapsed: %w", err)
		}
		return nil, p.illegal("AdoptLapsed")
	}
	// confirmedAt is when the order was taken in, so the stock figures older
	// than it plus the reservation lag keep netting the order (ADR 0015).
	p.state, p.orderID, p.groupNo, p.atRiskReason, p.confirmedAt = StateAtRisk, orderID, groupNo, ReasonHoldLapsed, shared.UTC(now)
	p.version++
	return append(events, PromiseAtRisk{Header: p.header(now), PromiseID: p.id, OrderID: orderID, Reason: ReasonHoldLapsed, DetectedAt: shared.UTC(now)}), nil
}

// TakesRisk reports whether FlagAtRisk with reason applies: a CONFIRMED
// promise takes any risk, and an AT_RISK one flagged only PREDICTED_LATE takes
// any other reason, which replaces it (ADR 0034). One flagged DISRUPTION takes
// any reason but DISRUPTION and PREDICTED_LATE (ADR 0038). So a sweep, which
// clears only its own reason, can never clear a real risk away.
func (p *Promise) TakesRisk(reason string) bool {
	switch p.state {
	case StateConfirmed:
		return true
	case StateAtRisk:
		switch p.atRiskReason {
		case ReasonPredictedLate:
			return reason != ReasonPredictedLate
		case ReasonDisruption:
			return reason != ReasonDisruption && reason != ReasonPredictedLate
		}
	}
	return false
}

// ClearRisk moves an AT_RISK promise flagged with reason back to CONFIRMED
// and raises PromiseRiskCleared, when the risk no longer holds (ADR 0034).
// Only PREDICTED_LATE and DISRUPTION can be cleared, and never once PromiseUnkeepable was
// raised. A promise already CONFIRMED is a no-op; a promise at risk for
// another reason is an illegal transition.
func (p *Promise) ClearRisk(reason string, now time.Time) ([]shared.Event, error) {
	if reason != ReasonPredictedLate && reason != ReasonDisruption {
		return nil, shared.Invalid("only %s and %s can be cleared, not %q", ReasonPredictedLate, ReasonDisruption, reason)
	}
	if err := p.closed(); err != nil {
		return nil, err
	}
	if p.state == StateConfirmed {
		return nil, nil
	}
	if p.state != StateAtRisk || p.atRiskReason != reason || p.unkeepable {
		return nil, fmt.Errorf("%w: ClearRisk %s on promise %s in state %s (%s, unkeepable %t)", shared.ErrIllegalTransition, reason, p.id, p.state, p.atRiskReason, p.unkeepable)
	}
	p.state, p.atRiskReason = StateConfirmed, ""
	p.version++
	return []shared.Event{PromiseRiskCleared{Header: p.header(now), PromiseID: p.id, OrderID: p.orderID, GroupNo: p.groupNo, ClearedReason: reason, ClearedAt: shared.UTC(now)}}, nil
}
