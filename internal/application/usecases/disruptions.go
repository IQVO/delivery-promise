package usecases

import (
	"context"
	"time"

	"github.com/claudioed/delivery-promise/internal/application/readmodel"
	"github.com/claudioed/delivery-promise/internal/domain/shared"
)

// maxDisruptionDelayMinutes is node-topology's bound on expectedDelayMinutes.
const maxDisruptionDelayMinutes = 20160

// DisruptionForecast is node-topology DisruptionDeclared and DisruptionRevised:
// both carry the whole forecast (tolerant local copy, ADR 0038).
type DisruptionForecast struct {
	DisruptionID         string    `json:"disruptionId"`
	Revision             int       `json:"revision"`
	NodeIDs              []string  `json:"nodeIds"`
	LaneIDs              []string  `json:"laneIds"`
	RegionIDs            []string  `json:"regionIds"`
	StartsAt             time.Time `json:"startsAt"`
	EndsAt               time.Time `json:"endsAt"`
	ExpectedDelayMinutes int       `json:"expectedDelayMinutes"`
}

// DisruptionEnded is node-topology DisruptionEnded.
type DisruptionEnded struct {
	DisruptionID string    `json:"disruptionId"`
	Revision     int       `json:"revision"`
	EndedAt      time.Time `json:"endedAt"`
}

// OnDisruptionForecast projects DisruptionDeclared and DisruptionRevised: the
// newer revision wins and an ended disruption stays ended. It only projects;
// the promises are judged by SweepDisruptions.
func (s *Service) OnDisruptionForecast(ctx context.Context, m Meta, e DisruptionForecast) error {
	if e.Revision < 1 || e.StartsAt.IsZero() || !e.StartsAt.Before(e.EndsAt) ||
		e.ExpectedDelayMinutes < 1 || e.ExpectedDelayMinutes > maxDisruptionDelayMinutes {
		return shared.Invalid("disruption %q needs a revision, a span and a delay of 1..%d minutes", e.DisruptionID, maxDisruptionDelayMinutes)
	}
	return s.projectDisruption(ctx, m, e.DisruptionID, func(cur readmodel.Disruption) (readmodel.Disruption, bool) {
		return readmodel.Disruption{
			ID: e.DisruptionID, Revision: e.Revision, NodeIDs: e.NodeIDs, LaneIDs: e.LaneIDs, RegionIDs: e.RegionIDs,
			StartsAt: e.StartsAt.UTC(), EndsAt: e.EndsAt.UTC(), DelayMinutes: e.ExpectedDelayMinutes,
		}, e.Revision > cur.Revision
	})
}

// OnDisruptionEnded projects DisruptionEnded, which is terminal whatever its
// revision; the scope and span are kept for the calibration exclusion.
func (s *Service) OnDisruptionEnded(ctx context.Context, m Meta, e DisruptionEnded) error {
	if e.EndedAt.IsZero() {
		return shared.Invalid("disruption %q: endedAt is required", e.DisruptionID)
	}
	return s.projectDisruption(ctx, m, e.DisruptionID, func(cur readmodel.Disruption) (readmodel.Disruption, bool) {
		cur.ID, cur.Revision, cur.EndedAt = e.DisruptionID, max(cur.Revision, e.Revision), e.EndedAt.UTC()
		return cur, true
	})
}

// projectDisruption applies next to the stored row unless that one is ended.
func (s *Service) projectDisruption(ctx context.Context, m Meta, id string, next func(readmodel.Disruption) (readmodel.Disruption, bool)) error {
	if s.Disruptions == nil {
		return nil
	}
	return s.project(ctx, m, func(ctx context.Context) error {
		cur, err := s.Disruptions.GetDisruption(ctx, id)
		if err != nil && !notFound(err) {
			return err
		}
		if !cur.EndedAt.IsZero() {
			return nil
		}
		row, apply := next(cur)
		if !apply {
			return nil
		}
		return s.Disruptions.PutDisruption(ctx, row)
	})
}
