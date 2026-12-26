package memory

import (
	"context"

	"github.com/claudioed/node-topology/internal/application/ports"
	"github.com/claudioed/node-topology/internal/application/repository"
	"github.com/claudioed/node-topology/internal/domain/disruption"
)

// DisruptionRepository is the in-memory ports.DisruptionRepository.
type DisruptionRepository struct{ s *Store }

// Get returns the disruption, or ports.ErrNotFound.
func (r *DisruptionRepository) Get(ctx context.Context, id disruption.ID) (*disruption.Disruption, error) {
	defer r.s.enter(ctx)()
	snap, ok := r.s.disruptions[id]
	if !ok {
		return nil, ports.ErrNotFound
	}
	return disruption.Restore(snap)
}

// List returns the disruptions by id ascending.
func (r *DisruptionRepository) List(ctx context.Context, f repository.DisruptionFilter) ([]*disruption.Disruption, error) {
	defer r.s.enter(ctx)()
	out := []*disruption.Disruption{}
	for _, snap := range sortedValues(r.s.disruptions) {
		d, err := disruption.Restore(snap)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return repository.Apply(f.Window, out, func(d *disruption.Disruption) string { return string(d.ID()) }), nil
}

// Save stores the disruption.
func (r *DisruptionRepository) Save(ctx context.Context, d *disruption.Disruption) error {
	defer r.s.enter(ctx)()
	snap := d.Snapshot()
	stored, exists := r.s.disruptions[snap.ID]
	if err := checkVersion(stored.Version, exists, snap.Version); err != nil {
		return err
	}
	r.s.disruptions[snap.ID] = snap
	return nil
}
