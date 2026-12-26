package mcp

import (
	"context"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/claudioed/node-topology/internal/application/usecases"
	"github.com/claudioed/node-topology/internal/application/views"
	"github.com/claudioed/node-topology/internal/domain/disruption"
)

type disruptionIDInput struct {
	DisruptionID string `json:"disruptionId" jsonschema:"the disruption id, e.g. disruption-5b20"`
}

// disruptionView is the REST body with its instants as RFC 3339 strings.
type disruptionView struct {
	DisruptionID         string                `json:"disruptionId"`
	Kind                 string                `json:"kind"`
	Scope                views.DisruptionScope `json:"scope"`
	StartsAt             string                `json:"startsAt"`
	EndsAt               string                `json:"endsAt"`
	ExpectedDelayMinutes int                   `json:"expectedDelayMinutes"`
	Note                 string                `json:"note,omitempty"`
	State                string                `json:"state"`
	Revision             int                   `json:"revision"`
	DeclaredAt           string                `json:"declaredAt"`
	EndedAt              string                `json:"endedAt,omitempty"`
}

type disruptionsListView struct {
	Disruptions []disruptionView `json:"disruptions"`
}

func toDisruption(d views.Disruption) disruptionView {
	out := disruptionView{
		DisruptionID: d.DisruptionID, Kind: d.Kind, Scope: d.Scope,
		StartsAt: d.StartsAt.Format(time.RFC3339Nano), EndsAt: d.EndsAt.Format(time.RFC3339Nano),
		ExpectedDelayMinutes: d.ExpectedDelayMinutes, Note: d.Note, State: d.State, Revision: d.Revision,
		DeclaredAt: d.DeclaredAt.Format(time.RFC3339Nano),
	}
	if d.EndedAt != nil {
		out.EndedAt = d.EndedAt.Format(time.RFC3339Nano)
	}
	return out
}

func (d Deps) getDisruption(ctx context.Context, in disruptionIDInput) (disruptionView, error) {
	v, err := d.GetDisruption.Execute(ctx, disruption.ID(in.DisruptionID))
	if err != nil {
		return disruptionView{}, mapError(ctx, err)
	}
	return toDisruption(v), nil
}

func (d Deps) listDisruptions(ctx context.Context, _ struct{}) (disruptionsListView, error) {
	all, err := d.ListDisruptions.Execute(ctx, usecases.ListDisruptionsQuery{})
	if err != nil {
		return disruptionsListView{}, mapError(ctx, err)
	}
	out := make([]disruptionView, 0, len(all))
	for _, v := range all {
		out = append(out, toDisruption(v))
	}
	return disruptionsListView{Disruptions: out}, nil
}

// registerDisruptionTools adds the two disruption reads (ADR 0024). Declaring,
// revising and ending stay on REST.
func (d Deps) registerDisruptionTools(server *mcp.Server) {
	closedWorld := false

	addTool(server, &mcp.Tool{
		Name: "get_disruption",
		Description: "Read one declared disruption by its id: kind (WEATHER, STRIKE, CLOSURE or OTHER), the scope (node, lane and region " +
			"ids), startsAt, endsAt, expectedDelayMinutes, state (DECLARED or ENDED) and revision. A DECLARED disruption whose endsAt " +
			"has passed no longer has effect. Read-only; an unknown id fails with not-found.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: &closedWorld},
		Meta:        authorityMeta(authorityL1),
	}, d.getDisruption)

	addTool(server, &mcp.Tool{
		Name: "list_disruptions",
		Description: "List every declared disruption by id ascending, DECLARED and ENDED, with its scope, span and expected delay. " +
			"A DECLARED disruption whose endsAt has passed no longer has effect. None declared is an empty list. Read-only.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: &closedWorld},
		Meta:        authorityMeta(authorityL1),
	}, d.listDisruptions)
}
