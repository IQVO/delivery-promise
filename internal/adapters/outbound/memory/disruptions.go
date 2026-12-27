package memory

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/claudioed/delivery-promise/internal/application/ports"
	"github.com/claudioed/delivery-promise/internal/application/readmodel"
)

// Disruptions is the in-memory ports.Disruptions (ADR 0038).
type Disruptions struct{ s *Store }

var _ ports.Disruptions = (*Disruptions)(nil)

// Disruptions returns the Disruptions double.
func (s *Store) Disruptions() *Disruptions { return &Disruptions{s} }

func cloneDisruption(d readmodel.Disruption) readmodel.Disruption {
	d.NodeIDs, d.LaneIDs, d.RegionIDs = slices.Clone(d.NodeIDs), slices.Clone(d.LaneIDs), slices.Clone(d.RegionIDs)
	return d
}

// GetDisruption returns the row or ports.ErrNotFound.
func (r *Disruptions) GetDisruption(ctx context.Context, id string) (readmodel.Disruption, error) {
	defer r.s.enter(ctx)()
	d, ok := r.s.st.disruptions[id]
	if !ok {
		return readmodel.Disruption{}, ports.ErrNotFound
	}
	return cloneDisruption(d), nil
}

// PutDisruption stores the row.
func (r *Disruptions) PutDisruption(ctx context.Context, d readmodel.Disruption) error {
	defer r.s.enter(ctx)()
	r.s.st.disruptions[d.ID] = cloneDisruption(d)
	return nil
}

// ListDisruptions returns the rows still in effect after endingAfter, by id.
func (r *Disruptions) ListDisruptions(ctx context.Context, endingAfter time.Time) ([]readmodel.Disruption, error) {
	defer r.s.enter(ctx)()
	var out []readmodel.Disruption
	for _, id := range slices.Sorted(maps.Keys(r.s.st.disruptions)) {
		if d := r.s.st.disruptions[id]; endingAfter.IsZero() || d.EffectiveEnd().After(endingAfter) {
			out = append(out, cloneDisruption(d))
		}
	}
	return out, nil
}
