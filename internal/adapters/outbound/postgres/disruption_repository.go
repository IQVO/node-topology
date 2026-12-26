package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/claudioed/node-topology/internal/application/ports"
	"github.com/claudioed/node-topology/internal/application/repository"
	"github.com/claudioed/node-topology/internal/domain/disruption"
	"github.com/claudioed/node-topology/internal/domain/lane"
	"github.com/claudioed/node-topology/internal/domain/node"
	"github.com/claudioed/node-topology/internal/domain/region"
)

// DisruptionRepo is the pgx-backed ports.DisruptionRepository. Inside a
// UnitOfWork it joins the transaction carried in ctx.
type DisruptionRepo struct {
	pool *pgxpool.Pool
}

var _ ports.DisruptionRepository = (*DisruptionRepo)(nil)

// NewDisruptionRepo constructs a DisruptionRepo over pool.
func NewDisruptionRepo(pool *pgxpool.Pool) *DisruptionRepo { return &DisruptionRepo{pool: pool} }

const disruptionColumns = `id, kind, node_ids, lane_ids, region_ids, starts_at, ends_at,
	expected_delay_minutes, note, state, revision, declared_at, ended_at, version`

// disruptionRow is one row as scanned, before the domain validates it.
type disruptionRow struct {
	id, kind, state              string
	nodes, lanes, regions        []string
	startsAt, endsAt, declaredAt time.Time
	delay, revision              int
	note                         *string
	endedAt                      *time.Time
	version                      int64
}

func scanDisruption(row pgx.Row) (*disruption.Disruption, error) {
	var r disruptionRow
	if err := row.Scan(&r.id, &r.kind, &r.nodes, &r.lanes, &r.regions, &r.startsAt, &r.endsAt,
		&r.delay, &r.note, &r.state, &r.revision, &r.declaredAt, &r.endedAt, &r.version); err != nil {
		return nil, err
	}
	return disruption.Restore(r.snapshot())
}

func (r disruptionRow) snapshot() disruption.Snapshot {
	return disruption.Snapshot{
		ID: disruption.ID(r.id), Kind: disruption.Kind(r.kind), State: disruption.State(r.state),
		Forecast: disruption.Forecast{
			Scope: disruption.Scope{
				NodeIDs: typedIDs[node.ID](r.nodes), LaneIDs: typedIDs[lane.ID](r.lanes), RegionIDs: typedIDs[region.ID](r.regions),
			},
			StartsAt: r.startsAt.UTC(), EndsAt: r.endsAt.UTC(), ExpectedDelayMinutes: r.delay,
		},
		Note: stringOrEmpty(r.note), Revision: r.revision, DeclaredAt: r.declaredAt.UTC(),
		EndedAt: timeOrZero(r.endedAt), Version: r.version,
	}
}

func typedIDs[T ~string](in []string) []T {
	out := make([]T, len(in))
	for i, v := range in {
		out[i] = T(v)
	}
	return out
}

func textArray[T ~string](in []T) []string {
	out := make([]string, len(in))
	for i, v := range in {
		out[i] = string(v)
	}
	return out
}

// Get implements ports.DisruptionRepository.
func (r *DisruptionRepo) Get(ctx context.Context, id disruption.ID) (*disruption.Disruption, error) {
	d, err := scanDisruption(queryFor(ctx, r.pool).QueryRow(ctx,
		`SELECT `+disruptionColumns+` FROM disruptions WHERE id = $1`, string(id)))
	switch {
	case err == nil:
		return d, nil
	case isNoRows(err):
		return nil, ports.ErrNotFound
	default:
		return nil, fmt.Errorf("read disruption: %w", err)
	}
}

// List implements ports.DisruptionRepository.
func (r *DisruptionRepo) List(ctx context.Context, f repository.DisruptionFilter) ([]*disruption.Disruption, error) {
	rows, err := queryFor(ctx, r.pool).Query(ctx, `SELECT `+disruptionColumns+` FROM disruptions
		WHERE ($1::text = '' OR id COLLATE "C" > $1 COLLATE "C")
		ORDER BY id COLLATE "C" LIMIT NULLIF($2::int, 0)`, f.AfterID, f.Limit)
	if err != nil {
		return nil, fmt.Errorf("list disruptions: %w", err)
	}
	defer rows.Close()
	out := []*disruption.Disruption{}
	for rows.Next() {
		d, err := scanDisruption(rows)
		if err != nil {
			return nil, fmt.Errorf("read disruption: %w", err)
		}
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list disruptions: %w", err)
	}
	return out, nil
}

const (
	insertDisruption = `INSERT INTO disruptions (id, kind, node_ids, lane_ids, region_ids, starts_at, ends_at,
		expected_delay_minutes, note, state, revision, declared_at, ended_at, version)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)`
	updateDisruption = `UPDATE disruptions SET kind = $2, node_ids = $3, lane_ids = $4, region_ids = $5, starts_at = $6,
		ends_at = $7, expected_delay_minutes = $8, note = $9, state = $10, revision = $11, declared_at = $12,
		ended_at = $13, version = $14 WHERE id = $1 AND version = $14::bigint - 1`
)

// Save implements ports.DisruptionRepository.
func (r *DisruptionRepo) Save(ctx context.Context, d *disruption.Disruption) error {
	s := d.Snapshot()
	what := "disruption " + string(s.ID)
	err := atomically(ctx, r.pool, func(tx pgx.Tx) error {
		return upsertByVersion(ctx, tx, s.Version, what, insertDisruption, updateDisruption,
			string(s.ID), string(s.Kind), textArray(s.Forecast.Scope.NodeIDs), textArray(s.Forecast.Scope.LaneIDs),
			textArray(s.Forecast.Scope.RegionIDs), s.Forecast.StartsAt, s.Forecast.EndsAt,
			s.Forecast.ExpectedDelayMinutes, nullString(s.Note), string(s.State), s.Revision, s.DeclaredAt,
			nullTime(s.EndedAt), s.Version)
	})
	return translateWrite(err, "save "+what, nil)
}
