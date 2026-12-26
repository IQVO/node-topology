# ADR 0024: disruptions are declared facts with a scope and a span

## Status

Accepted (2026-12-25). Raises the MCP tool budget of ADR 0008 from six to eight.

## Context

The only way to say that part of the network will not perform was `SuspendNode` or `CloseLane`: a hard stop of one
element, undone by hand. Weather and strikes are temporary, partial (the element still works, later) and often cover a
region. Alternatives: a status on nodes and lanes (rejected: it would mix a forecast with the lifecycle, cannot express a
delay or a span and needs a sweep to undo), or let each consumer keep its own list (rejected: the scope names nodes,
lanes and regions, which only this context can validate).

## Decision

1. **Aggregate `Disruption`** (`internal/domain/disruption`): `disruptionId`, `kind` WEATHER, STRIKE, CLOSURE or OTHER,
   `scope {nodeIds, laneIds, regionIds}`, `startsAt`, `endsAt`, `expectedDelayMinutes`, an optional one-line `note`,
   `state` DECLARED or ENDED and `revision`.
2. **Rules.** The scope holds 1 to 200 ids in total, each named once, and every one must exist, in any status
   (`ErrUnknownScopeNode`, `ErrUnknownScopeLane`, `region.ErrUnknownRegion`). `startsAt < endsAt`, both kept to the
   microsecond in UTC; a span already past is accepted. The delay is 1 to 20160 minutes. A revision replaces scope, span
   and delay (kind and note stay) under a number strictly higher than the current one (`ErrStaleDisruptionRevision`),
   chosen by the caller as for profile revisions. Ending takes the next number, sets `endedAt` and is terminal
   (`ErrDisruptionEnded`).
3. **No effect on the lifecycle.** No node or lane changes status, CLOSURE included: hard stops remain `NodeSuspended`
   and `LaneClosed`. Passing `endsAt` ends the effect with no event and no sweep, so consumers honour the span
   themselves. Consumers decide what a disruption does.
4. **REST.** `POST /disruptions`, `POST /disruptions/{disruptionId}/revisions`, `POST /disruptions/{disruptionId}/endings`,
   `GET /disruptions`, `GET /disruptions/{disruptionId}`. Planners and agents declare through REST; a hazard-feed adapter
   can come later behind a port.
5. **MCP** stays read-only (ADR 0008): `get_disruption` and `list_disruptions`, both L1. An agent write tool would need
   an authority ADR (L3). No A2A skill.
6. **Events** (ADR 0004): `DisruptionDeclared`, `DisruptionRevised` (both carry the whole forecast) and
   `DisruptionEnded`, subject and key = `disruptionId`, on `retailnetwork.node-topology.events`. The `note` is never
   published.
7. **Storage.** Table `disruptions` (migration 0011), the scope as three `text[]` columns.

## Consequences

- Additive: a new table, routes and event types. Consumers ignore unknown types until they handle these.
- A scope is checked when it is declared or revised, not afterwards: a lane closed later stays in the scope, harmlessly.
- `GET /disruptions` has no filter and ended rows are kept, so the list only grows. Add a state filter when it matters.
- A declaration reads each scope id (at most 200) inside its transaction.
- `IQVO/warehouse-docs` `network/model/model.yaml` does not describe this aggregate yet: a model gap to close there.
