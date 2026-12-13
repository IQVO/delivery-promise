package usecases

import (
	"context"
	"errors"

	"github.com/claudioed/delivery-promise/internal/application/ports"

	"github.com/claudioed/delivery-promise/internal/domain/promise"
	"github.com/claudioed/delivery-promise/internal/domain/shared"
)

// recovery returns the RecoveryMetrics of the LateRiskMetrics, or nil.
func (s *Service) recovery() ports.RecoveryMetrics {
	if m, ok := s.LateRisk.(ports.RecoveryMetrics); ok {
		return m
	}
	return nil
}

// placeOnPromise confirms p for the order group, or adopts it AT_RISK when its
// hold lapsed (ADR 0033). It returns true when p was adopted and so needs a
// revision. A promise that is closed for another reason is logged, as before.
func (s *Service) placeOnPromise(ctx context.Context, p *promise.Promise, orderID string, groupNo int) (bool, error) {
	err := s.confirm(ctx, p, orderID, groupNo)
	if !errors.Is(err, promise.ErrPromiseHoldExpired) && !errors.Is(err, promise.ErrPromiseClosed) {
		return false, err
	}
	if p.State() == promise.StateProvisional && !s.Clock.Now().Before(p.HoldExpiresAt()) {
		// The release sweep has not run: release the hold first, in this unit
		// of work (each save takes the next version only).
		if _, err := s.releaseOne(ctx, p.ID()); err != nil {
			return false, err
		}
		if p, err = s.Promises.Get(ctx, p.ID()); err != nil {
			return false, err
		}
	}
	events, adoptErr := p.AdoptLapsed(orderID, groupNo, s.Clock.Now())
	if errors.Is(adoptErr, promise.ErrPromiseClosed) || errors.Is(adoptErr, shared.ErrIllegalTransition) {
		s.Logger.WarnContext(ctx, "order placed on a dead promise", "orderId", sanitizeLog(orderID), "promiseId", sanitizeLog(string(p.ID())), "error", sanitizeErr(err))
		return false, nil
	}
	if adoptErr != nil || len(events) == 0 {
		return p.State() == promise.StateAtRisk, adoptErr
	}
	if err := s.saveAll(ctx, p, nil, events); err != nil {
		return false, err
	}
	if m := s.recovery(); m != nil {
		m.LapsedHoldAdopted(ctx)
	}
	s.Logger.InfoContext(ctx, "order placed on a lapsed hold: promise adopted at risk", "orderId", sanitizeLog(orderID), "promiseId", sanitizeLog(string(p.ID())))
	return true, nil
}

// clearRecoveredLate is the second half of the late-risk sweep (ADR 0034): it
// pages through the AT_RISK promises and moves back to CONFIRMED each one
// flagged PREDICTED_LATE, not unkeepable, whose witness path is intact and no
// longer late. It returns how many it cleared.
func (s *Service) clearRecoveredLate(ctx context.Context, v *pathView, limit int) (int, error) {
	cleared := 0
	for offset := 0; ctx.Err() == nil; {
		ids, err := s.Promises.ListAtRiskPage(ctx, offset, limit)
		if err != nil {
			return cleared, err
		}
		left := 0
		for _, id := range ids {
			ok, err := s.clearIfRecovered(ctx, v, id)
			if err != nil {
				s.Logger.WarnContext(ctx, "late-risk clear failed; the next sweep retries", "promiseId", sanitizeLog(string(id)), "error", sanitizeErr(err))
			}
			if ok {
				left++
			}
		}
		cleared += left
		if len(ids) < limit {
			break
		}
		// A cleared promise left the AT_RISK list, so the next page starts
		// that many rows earlier.
		offset += limit - left
	}
	return cleared, ctx.Err()
}

func (s *Service) clearIfRecovered(ctx context.Context, v *pathView, id promise.ID) (bool, error) {
	p, err := s.Promises.Get(ctx, id)
	if err != nil || !clearable(p) {
		return false, ignoreNotFound(err)
	}
	intact, err := v.intact(ctx, p.Witness())
	if err != nil || !intact {
		return false, err
	}
	risk, err := v.assess(ctx, p.Witness())
	if err != nil || risk.Late {
		return false, err
	}
	done := false
	err = s.tx(ctx, func(ctx context.Context) error {
		done = false
		cur, err := s.Promises.Get(ctx, id)
		if err != nil || !clearable(cur) {
			return ignoreNotFound(err)
		}
		events, err := cur.ClearRisk(ReasonPredictedLate, s.Clock.Now())
		if err != nil {
			return ignoreStale(err)
		}
		done = true
		return s.saveAll(ctx, cur, nil, events)
	})
	if done && err == nil {
		if m := s.recovery(); m != nil {
			m.PredictedLateCleared(ctx)
		}
		s.Logger.InfoContext(ctx, "predicted-late risk cleared", "promiseId", sanitizeLog(string(id)))
	}
	return done && err == nil, err
}

func clearable(p *promise.Promise) bool {
	return p.State() == promise.StateAtRisk && p.AtRiskReason() == ReasonPredictedLate && !p.Unkeepable() && p.Witness().CarrierID == ""
}

// intact says every departure the witness names is still scheduled and not
// cancelled: a path with a lost leg is left to the re-promise, never cleared.
func (v *pathView) intact(ctx context.Context, w shared.Witness) (bool, error) {
	for _, id := range append([]string{w.PickupDepartureID}, w.Legs...) {
		if id == "" {
			continue
		}
		d, err := v.departure(ctx, id)
		if err != nil || d == nil {
			return false, err
		}
	}
	return true, nil
}
