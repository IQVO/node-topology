---
id: index
title: Architecture decision records
sidebar_label: ADR index
slug: /
sidebar_position: 0
---

# Architecture decision records

The decisions of `node-topology`, in the order they were taken. The ADR bodies
are immutable; a changed decision gets a new ADR that supersedes the old one.
The *Status* column is copied from each ADR's own `## Status` section.

| ADR | Title | Status |
| --- | --- | --- |
| [0001](./0001-node-topology-bounded-context.md) | Node Topology is a bounded context of the retail network | Accepted (bootstrap) |
| [0002](./0002-aggregates-and-invariants.md) | the Node, Lane, ServiceArea and Region aggregates, their invariants and the assumptions the model left open | Accepted (2026-10-23) |
| [0003](./0003-no-consumed-contracts-and-ohs-reads.md) | no consumed contracts, Open Host Service reads, outbox publishing and versioned profile revisions | Accepted (2026-10-23) |
| [0004](./0004-cloudevents-envelope-and-type-catalogue.md) | CloudEvents envelope and type catalogue | Accepted (2026-10-23) |
| [0005](./0005-outbox-relay-and-attempt-cap.md) | the outbox relay, its attempt cap and the CloudEvents encoders | Accepted (2026-10-23) |
| [0006](./0006-http-adapter-idempotency-and-readiness.md) | the HTTP adapter, Idempotency-Key, problem types and readiness | Accepted (2026-10-23) |
| [0007](./0007-inbound-limits-on-the-operational-profile.md) | inbound limits on the operational profile | Accepted (2026-10-24) |
| [0008](./0008-mcp-server-adoption.md) | a read-only MCP server | Accepted (2026-10-24) |
| [0009](./0009-console-remote.md) | a web console remote (node_topology_mfe) | Accepted (2026-10-24) |
| [0010](./0010-fleet-observability-standard.md) | Adopt the fleet observability standard (logs, metrics, traces) | Accepted (2026-10-26) |
| [0011](./0011-a2a-inbound-adapter.md) | A2A inbound adapter | Accepted (2026-10-29) |
| [0012](./0012-adopt-the-fleet-rest-api-guideline.md) | Adopt the fleet REST API guideline | Accepted (2026-11-01) |
| [0013](./0013-agent-authority-levels-and-complete-mcp-surface.md) | Agent authority levels and complete MCP surface | Accepted (2026-11-02) |
| [0014](./0014-lane-cost-declaration.md) | lane cost declaration (cents, planner-declared) | Accepted (2026-11-05) |
| [0015](./0015-fulfillment-centres-receive-inbound.md) | Fulfillment centres receive inbound | Accepted (2026-11-08) |
| [0016](./0016-service-area-delivery-mode.md) | Service-area delivery mode and declared carrier options | Accepted (2026-11-13) |
| [0017](./0017-pickup-points.md) | Pickup points and their serving delivery station | Accepted (2026-11-13) |
| [0018](./0018-lane-emission-declaration.md) | lane emission declaration (gCo2e, planner-declared) | Accepted (2026-11-14) |
| [0019](./0019-inbound-monthly-volume.md) | inbound monthly volume limit (dm3, node-declared) | Accepted (2026-11-14) |
| [0020](./0020-every-problem-type-has-a-replay-class.md) | every problem type has a replay class; a retryable refusal is not stored under its Idempotency-Key | Accepted (2026-11-19) |
| [0021](./0021-fast-assortment-volume.md) | fast assortment volume on the operational profile (dm3, node-declared) | Accepted (2026-12-04) |
| [0022](./0022-reserve-fulfilment-centres.md) | reserve fulfilment centres: the RESERVE subtype and its transfer lane | Accepted (2026-12-04) |
| [0023](./0023-fleet-observability-standard-v2.md) | Adopt fleet observability standard v2 | Accepted (2026-12-25) |
| [0024](./0024-disruption-declarations.md) | disruptions are declared facts with a scope and a span | Accepted (2026-12-25) |
