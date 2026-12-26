package ports

import (
	"context"
	"time"

	"github.com/claudioed/delivery-promise/internal/application/readmodel"
)

// Disruptions stores the disruption read model (ADR 0038), fed by
// node-topology's disruption events. Every call joins the unit of work carried
// by ctx when there is one.
type Disruptions interface {
	// GetDisruption returns the row, or ErrNotFound.
	GetDisruption(ctx context.Context, id string) (readmodel.Disruption, error)
	// PutDisruption stores the row, replacing the one with its ID. The caller
	// decides which fact wins.
	PutDisruption(ctx context.Context, d readmodel.Disruption) error
	// ListDisruptions returns the rows whose EffectiveEnd is after endingAfter,
	// ordered by id; a zero endingAfter returns every row.
	ListDisruptions(ctx context.Context, endingAfter time.Time) ([]readmodel.Disruption, error)
}
