package usecases

import (
	"context"
	"slices"
	"time"

	"github.com/claudioed/delivery-promise/internal/application/readmodel"
	"github.com/claudioed/delivery-promise/internal/domain/policy"
	"github.com/claudioed/delivery-promise/internal/domain/promise"
	"github.com/claudioed/delivery-promise/internal/domain/search"
)

// ReasonDisruption flags a promise a declared disruption makes miss its window
// (ADR 0038).
const ReasonDisruption = promise.ReasonDisruption

// activeDisruptions are the declared disruptions still in effect at now, when
// the policy applies them.
func (s *Service) activeDisruptions(ctx context.Context, pol *policy.Policy, now time.Time) ([]search.Disruption, error) {
	if s.Disruptions == nil || !pol.AppliesDisruptions() {
		return nil, nil
	}
	rows, err := s.Disruptions.ListDisruptions(ctx, now)
	if err != nil {
		return nil, err
	}
	rows = slices.DeleteFunc(rows, func(d readmodel.Disruption) bool { return !d.EndedAt.IsZero() })
	return toSearchDisruptions(rows), nil
}

// toSearchDisruptions cuts each span at its ending.
func toSearchDisruptions(rows []readmodel.Disruption) []search.Disruption {
	out := make([]search.Disruption, 0, len(rows))
	for _, d := range rows {
		out = append(out, search.Disruption{
			NodeIDs: d.NodeIDs, LaneIDs: d.LaneIDs, RegionIDs: d.RegionIDs, StartsAt: d.StartsAt, EndsAt: d.EffectiveEnd(),
			Delay: time.Duration(d.DelayMinutes) * time.Minute,
		})
	}
	return out
}

// disruptionVerdict says what a disruption means for one promise now.
type disruptionVerdict int

const (
	// disruptionLost: the window passed, the path is gone or it is late for
	// another reason; the normal re-promise applies.
	disruptionLost disruptionVerdict = iota
	// disruptionMisses: an active disruption makes the path miss its window.
	disruptionMisses
	// disruptionClear: the window is reachable.
	disruptionClear
)

// disruptionSweep judges promises against the active disruptions for one pass.
type disruptionSweep struct {
	*pathView
	active []search.Disruption
}

func (s *Service) newDisruptionSweep(ctx context.Context) (*disruptionSweep, error) {
	v, err := s.newPathView(ctx)
	if err != nil {
		return nil, err
	}
	pol, err := s.currentPolicy(ctx)
	if err != nil {
		return nil, err
	}
	active, err := s.activeDisruptions(ctx, pol, v.now)
	if err != nil {
		return nil, err
	}
	return &disruptionSweep{pathView: v, active: active}, nil
}

func (v *disruptionSweep) verdict(ctx context.Context, p *promise.Promise) (disruptionVerdict, error) {
	if !v.now.Before(p.Terms().Window.Latest) {
		return disruptionLost, nil
	}
	intact, err := v.intact(ctx, p.Witness())
	if err != nil || !intact {
		return disruptionLost, err
	}
	misses, err := v.misses(ctx, p, v.active)
	if err != nil || misses {
		return disruptionMisses, err
	}
	reachable, err := v.reachable(ctx, p)
	if err != nil || !reachable {
		return disruptionLost, err
	}
	return disruptionClear, nil
}

// SweepDisruptions flags AT_RISK with the reason DISRUPTION the CONFIRMED (and
// PREDICTED_LATE) promises an active disruption makes miss their window, and
// clears the DISRUPTION risks whose window is reachable again: the disruption
// ended, was revised, ran out, or the policy stopped applying it (ADR 0038). It
// pages with limit and returns how many it flagged or cleared. A failure on one
// promise is logged and the pass goes on.
func (s *Service) SweepDisruptions(ctx context.Context, limit int) (int, error) {
	if s.Disruptions == nil || limit < 1 {
		return 0, nil
	}
	// No disruption was ever projected: no promise can carry the reason.
	if rows, err := s.Disruptions.ListDisruptions(ctx, time.Time{}); err != nil || len(rows) == 0 {
		return 0, err
	}
	v, err := s.newDisruptionSweep(ctx)
	if err != nil {
		return 0, err
	}
	changed, err := s.sweepAtRisk(ctx, v, limit)
	if err != nil || len(v.active) == 0 {
		return changed, err
	}
	var after promise.ID
	for ctx.Err() == nil {
		ids, err := s.Promises.ListConfirmed(ctx, after, limit)
		if err != nil {
			return changed, err
		}
		for _, id := range ids {
			changed += s.judgeDisrupted(ctx, v, id)
		}
		if len(ids) < limit {
			break
		}
		after = ids[len(ids)-1]
	}
	return changed, ctx.Err()
}

func (s *Service) sweepAtRisk(ctx context.Context, v *disruptionSweep, limit int) (int, error) {
	changed := 0
	// Collected first: clearing a promise takes it off the list being paged.
	var ids []promise.ID
	for offset := 0; ; offset += limit {
		page, err := s.Promises.ListAtRiskPage(ctx, offset, limit)
		if err != nil {
			return 0, err
		}
		ids = append(ids, page...)
		if len(page) < limit {
			break
		}
	}
	for _, id := range ids {
		changed += s.judgeDisrupted(ctx, v, id)
	}
	return changed, ctx.Err()
}

// judgeDisrupted flags or clears one promise and returns 1 when it did. The
// verdict is read outside the unit of work (as the late-risk sweep does); the
// write re-reads the promise, so one that moved on meanwhile is left alone.
func (s *Service) judgeDisrupted(ctx context.Context, v *disruptionSweep, id promise.ID) int {
	changed, err := s.applyDisruption(ctx, v, id)
	if err != nil {
		s.Logger.WarnContext(ctx, "disruption check failed; the next sweep retries", "promiseId", sanitizeLog(string(id)), "error", sanitizeErr(err))
	}
	if changed && err == nil {
		return 1
	}
	return 0
}

func (s *Service) applyDisruption(ctx context.Context, v *disruptionSweep, id promise.ID) (bool, error) {
	p, err := s.Promises.Get(ctx, id)
	if err != nil {
		return false, ignoreNotFound(err)
	}
	held := heldByDisruption(p)
	if !held && !p.TakesRisk(ReasonDisruption) {
		return false, nil
	}
	verdict, err := v.verdict(ctx, p)
	if err != nil {
		return false, err
	}
	flag, clearing := !held && verdict == disruptionMisses, held && verdict == disruptionClear
	if !flag && !clearing {
		return false, nil
	}
	changed := false
	err = s.tx(ctx, func(ctx context.Context) error {
		changed = false
		cur, err := s.Promises.Get(ctx, id)
		if err != nil || cur.Version() != p.Version() {
			return ignoreNotFound(err)
		}
		changed = true
		if flag {
			_, err = s.flagAtRisk(ctx, []promise.ID{id}, ReasonDisruption)
			return err
		}
		events, err := cur.ClearRisk(ReasonDisruption, s.Clock.Now())
		if err != nil {
			changed = false
			return ignoreStale(err)
		}
		return s.saveAll(ctx, cur, nil, events)
	})
	return changed, err
}

func heldByDisruption(p *promise.Promise) bool {
	return p.State() == promise.StateAtRisk && p.AtRiskReason() == ReasonDisruption
}

// holdsDisruption says RepriceAtRisk must leave an AT_RISK promise alone: it
// was flagged DISRUPTION and is still missing inside its window, or is about to
// be cleared (ADR 0038).
func (s *Service) holdsDisruption(ctx context.Context, view func() (*disruptionSweep, error), id promise.ID) bool {
	p, err := s.Promises.Get(ctx, id)
	if err != nil || !heldByDisruption(p) {
		return false
	}
	v, err := view()
	var verdict disruptionVerdict
	if err == nil {
		verdict, err = v.verdict(ctx, p)
	}
	if err != nil {
		s.Logger.WarnContext(ctx, "disruption check failed; the promise is held", "promiseId", sanitizeLog(string(id)), "error", sanitizeErr(err))
		return s.Clock.Now().Before(p.Terms().Window.Latest)
	}
	return verdict != disruptionLost
}

// lazyDisruptionSweep builds the sweep view on first use.
func (s *Service) lazyDisruptionSweep(ctx context.Context) func() (*disruptionSweep, error) {
	var v *disruptionSweep
	var err error
	return func() (*disruptionSweep, error) {
		if v == nil && err == nil {
			v, err = s.newDisruptionSweep(ctx)
		}
		return v, err
	}
}

// disrupted says a declared disruption touched the promise's path since it was
// made: such a judgement is not calibration evidence (ADR 0038).
func (s *Service) disrupted(ctx context.Context, p *promise.Promise) (bool, error) {
	if s.Disruptions == nil {
		return false, nil
	}
	pol, err := s.currentPolicy(ctx)
	if err != nil || !pol.AppliesDisruptions() {
		return false, err
	}
	since := p.MadeAt()
	rows, err := s.Disruptions.ListDisruptions(ctx, since)
	if err != nil || len(rows) == 0 {
		return false, err
	}
	v, err := s.newPathView(ctx)
	if err != nil {
		return false, err
	}
	// Judged as of the making of the promise, every departure still ahead.
	v.now, v.s = since, s.withoutArrivals()
	a, err := v.arrivalOf(ctx, p)
	if err != nil {
		return false, err
	}
	return search.DisruptionDelay(toSearchDisruptions(rows), a.uses) > 0, nil
}

func (s *Service) withoutArrivals() *Service {
	c := *s
	c.DepartureArrivals = nil
	return &c
}
