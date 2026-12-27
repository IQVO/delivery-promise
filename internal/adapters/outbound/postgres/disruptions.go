package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/claudioed/delivery-promise/internal/application/ports"
	"github.com/claudioed/delivery-promise/internal/application/readmodel"
)

// Disruptions is the Postgres ports.Disruptions over rm_disruptions (ADR 0038).
type Disruptions struct{ db }

var _ ports.Disruptions = (*Disruptions)(nil)

// NewDisruptions constructs Disruptions over pool.
func NewDisruptions(pool *pgxpool.Pool) *Disruptions { return &Disruptions{db{pool}} }

const disruptionCols = `disruption_id, revision, node_ids, lane_ids, region_ids, starts_at, ends_at, delay_minutes, ended_at`

func scanDisruption(row pgx.Row) (readmodel.Disruption, error) {
	var d readmodel.Disruption
	var starts, ends, ended *time.Time
	if err := row.Scan(&d.ID, &d.Revision, &d.NodeIDs, &d.LaneIDs, &d.RegionIDs, &starts, &ends, &d.DelayMinutes, &ended); err != nil {
		return readmodel.Disruption{}, err
	}
	d.StartsAt, d.EndsAt, d.EndedAt = utcOf(starts), utcOf(ends), utcOf(ended)
	return d, nil
}

func utcOf(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	return t.UTC()
}

// GetDisruption returns the row or ports.ErrNotFound.
func (r *Disruptions) GetDisruption(ctx context.Context, id string) (readmodel.Disruption, error) {
	d, err := scanDisruption(r.q(ctx).QueryRow(ctx, `SELECT `+disruptionCols+` FROM rm_disruptions WHERE disruption_id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return readmodel.Disruption{}, ports.ErrNotFound
	}
	return d, err
}

// PutDisruption upserts the row.
func (r *Disruptions) PutDisruption(ctx context.Context, d readmodel.Disruption) error {
	_, err := r.q(ctx).Exec(ctx,
		`INSERT INTO rm_disruptions (`+disruptionCols+`, effective_end)
		VALUES ($1, $2, coalesce($3, '{}'::text[]), coalesce($4, '{}'::text[]), coalesce($5, '{}'::text[]), $6, $7, $8, $9, $10)
		ON CONFLICT (disruption_id) DO UPDATE SET revision = EXCLUDED.revision, node_ids = EXCLUDED.node_ids,
		lane_ids = EXCLUDED.lane_ids, region_ids = EXCLUDED.region_ids, starts_at = EXCLUDED.starts_at, ends_at = EXCLUDED.ends_at,
		delay_minutes = EXCLUDED.delay_minutes, ended_at = EXCLUDED.ended_at, effective_end = EXCLUDED.effective_end`,
		d.ID, d.Revision, d.NodeIDs, d.LaneIDs, d.RegionIDs, nullTime(d.StartsAt), nullTime(d.EndsAt), d.DelayMinutes, nullTime(d.EndedAt), d.EffectiveEnd().UTC())
	return err
}

// ListDisruptions returns the rows still in effect after endingAfter, by id.
func (r *Disruptions) ListDisruptions(ctx context.Context, endingAfter time.Time) ([]readmodel.Disruption, error) {
	rows, err := r.q(ctx).Query(ctx,
		`SELECT `+disruptionCols+` FROM rm_disruptions WHERE $1::timestamptz IS NULL OR effective_end > $1 ORDER BY disruption_id COLLATE "C"`,
		nullTime(endingAfter))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []readmodel.Disruption
	for rows.Next() {
		d, err := scanDisruption(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}
