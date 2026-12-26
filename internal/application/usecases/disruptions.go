package usecases

import (
	"context"
	"fmt"
	"time"

	"github.com/claudioed/node-topology/internal/application/ports"
	"github.com/claudioed/node-topology/internal/application/repository"
	"github.com/claudioed/node-topology/internal/application/views"
	"github.com/claudioed/node-topology/internal/domain/disruption"
	"github.com/claudioed/node-topology/internal/domain/region"
	"github.com/claudioed/node-topology/internal/domain/shared"
)

// DeclareDisruptionCommand is the input of DeclareDisruption.
type DeclareDisruptionCommand struct {
	Kind     disruption.Kind
	Forecast disruption.Forecast
	Note     string
}

// DeclareDisruption declares a disruption over known nodes, lanes and regions.
type DeclareDisruption struct{ writer }

// NewDeclareDisruption builds the use case.
func NewDeclareDisruption(d Deps) *DeclareDisruption { return &DeclareDisruption{writer{d}} }

// Execute mints the id, declares the disruption, checks that its whole scope
// exists and saves it with DisruptionDeclared.
func (uc *DeclareDisruption) Execute(ctx context.Context, cmd DeclareDisruptionCommand) (views.Disruption, error) {
	return transact(ctx, uc.UoW, func(ctx context.Context) (views.Disruption, error) {
		d, events, err := disruption.Declare(disruption.NewDisruption{
			ID: uc.IDs.NewDisruptionID(), Kind: cmd.Kind, Forecast: cmd.Forecast, Note: cmd.Note,
		}, uc.now())
		if err != nil {
			return views.Disruption{}, err
		}
		if err := uc.checkScopeKnown(ctx, d.Snapshot().Forecast.Scope); err != nil {
			return views.Disruption{}, err
		}
		return uc.saveDisruption(ctx, d, events)
	})
}

// ReviseDisruptionCommand is the input of ReviseDisruption.
type ReviseDisruptionCommand struct {
	DisruptionID disruption.ID
	Revision     int
	Forecast     disruption.Forecast
}

// ReviseDisruption replaces the scope, span and delay of a disruption.
type ReviseDisruption struct{ writer }

// NewReviseDisruption builds the use case.
func NewReviseDisruption(d Deps) *ReviseDisruption { return &ReviseDisruption{writer{d}} }

// Execute revises the disruption, checks that its new scope exists and saves
// it with DisruptionRevised.
func (uc *ReviseDisruption) Execute(ctx context.Context, cmd ReviseDisruptionCommand) (views.Disruption, error) {
	return uc.mutateDisruption(ctx, cmd.DisruptionID, func(ctx context.Context, d *disruption.Disruption, now time.Time) ([]shared.Event, error) {
		events, err := d.Revise(cmd.Revision, cmd.Forecast, now)
		if err != nil {
			return nil, err
		}
		return events, uc.checkScopeKnown(ctx, d.Snapshot().Forecast.Scope)
	})
}

// EndDisruption ends a disruption.
type EndDisruption struct{ writer }

// NewEndDisruption builds the use case.
func NewEndDisruption(d Deps) *EndDisruption { return &EndDisruption{writer{d}} }

// Execute ends the disruption and saves it with DisruptionEnded.
func (uc *EndDisruption) Execute(ctx context.Context, id disruption.ID) (views.Disruption, error) {
	return uc.mutateDisruption(ctx, id, func(_ context.Context, d *disruption.Disruption, now time.Time) ([]shared.Event, error) {
		return d.End(now)
	})
}

// mutateDisruption is mutateNode for a disruption.
func (w writer) mutateDisruption(
	ctx context.Context, id disruption.ID,
	apply func(ctx context.Context, d *disruption.Disruption, now time.Time) ([]shared.Event, error),
) (views.Disruption, error) {
	return transact(ctx, w.UoW, func(ctx context.Context) (views.Disruption, error) {
		d, err := w.Disruptions.Get(ctx, id)
		if err != nil {
			return views.Disruption{}, err
		}
		events, err := apply(ctx, d, w.now())
		if err != nil {
			return views.Disruption{}, err
		}
		return w.saveDisruption(ctx, d, events)
	})
}

func (w writer) saveDisruption(ctx context.Context, d *disruption.Disruption, events []shared.Event) (views.Disruption, error) {
	if err := w.Disruptions.Save(ctx, d); err != nil {
		return views.Disruption{}, err
	}
	if err := w.publish(ctx, events); err != nil {
		return views.Disruption{}, err
	}
	return views.DisruptionFrom(d), nil
}

// checkScopeKnown refuses a scope that names a node, lane or region that does
// not exist. Any status counts as existing: a suspended node or a closed lane
// can still be disrupted. The scope is already bounded by the domain.
func (w writer) checkScopeKnown(ctx context.Context, scope disruption.Scope) error {
	for _, id := range scope.NodeIDs {
		_, err := w.Nodes.Get(ctx, id)
		if err := known(err, disruption.ErrUnknownScopeNode, string(id)); err != nil {
			return err
		}
	}
	for _, id := range scope.LaneIDs {
		_, err := w.Lanes.Get(ctx, id)
		if err := known(err, disruption.ErrUnknownScopeLane, string(id)); err != nil {
			return err
		}
	}
	for _, id := range scope.RegionIDs {
		_, err := w.Regions.Get(ctx, id)
		if err := known(err, region.ErrUnknownRegion, string(id)); err != nil {
			return err
		}
	}
	return nil
}

// known turns a lookup miss into unknown, naming the id.
func known(lookup, unknown error, id string) error {
	ok, err := found(lookup)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%w: %s", unknown, id)
	}
	return nil
}

// GetDisruption reads one disruption.
type GetDisruption struct{ disruptions ports.DisruptionRepository }

// NewGetDisruption builds the query.
func NewGetDisruption(r ports.DisruptionRepository) *GetDisruption { return &GetDisruption{r} }

// Execute returns the disruption, or ports.ErrNotFound.
func (q *GetDisruption) Execute(ctx context.Context, id disruption.ID) (views.Disruption, error) {
	d, err := q.disruptions.Get(ctx, id)
	if err != nil {
		return views.Disruption{}, err
	}
	return views.DisruptionFrom(d), nil
}

// ListDisruptionsQuery windows ListDisruptions (keyset by id); Limit 0 = every
// row.
type ListDisruptionsQuery struct {
	AfterID string
	Limit   int
}

// ListDisruptions lists disruptions.
type ListDisruptions struct{ disruptions ports.DisruptionRepository }

// NewListDisruptions builds the query.
func NewListDisruptions(r ports.DisruptionRepository) *ListDisruptions { return &ListDisruptions{r} }

// Execute returns the disruptions, DECLARED and ENDED, by id ascending.
func (q *ListDisruptions) Execute(ctx context.Context, query ListDisruptionsQuery) ([]views.Disruption, error) {
	ds, err := q.disruptions.List(ctx, repository.DisruptionFilter{Window: repository.Window{AfterID: query.AfterID, Limit: query.Limit}})
	if err != nil {
		return nil, err
	}
	out := make([]views.Disruption, len(ds))
	for i, d := range ds {
		out[i] = views.DisruptionFrom(d)
	}
	return out, nil
}
