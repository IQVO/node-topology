# ADR 0023: Adopt fleet observability standard v2

## Status

Accepted (2026-12-25). Extends [ADR 0010](./0010-fleet-observability-standard.md).

## Context

ADR 0010 gave the three binaries OTLP traces and metrics, trace ids on log
lines and `traceparent` on published events. It left gaps: `/readyz` was
traced, no database query or published message had a span, MCP calls had no
span, an A2A span could be named by client text, and a stored-document decode
error could quote the document in a log line.

## Decision

1. One HTTP chain, `httpobs.UseObservability`, serves REST, MCP and A2A;
   `/healthz` and `/readyz` are left out of spans, RED metrics and logs. A
   panic on MCP or A2A is logged with its type only.
2. Every pgxpool has the `otelpgx` tracer (statement text, never argument
   values) and reports its pool statistics.
3. The outbox relay opens one producer span per published message, a child of
   the trace stored with the row, and sends that span's `traceparent`. Failure
   log lines carry the failed row's `trace_id`.
4. MCP tool calls and resource reads get one span each. A2A skills get one
   span each, including requests refused before a skill runs. Client-chosen
   names are reported as `unknown`; a span status never quotes the request.
5. Errors from decoding stored JSON name the position or field, never the
   content.

The service makes no outbound HTTP call and consumes no topic, so the client
transport and consumer span parts of the standard do not apply. The business
counter stays `topology.nodes.registered`. The web remote is static files and
has no browser telemetry.

## Consequences

- A published event's `traceparent` keeps the request's trace id but now names
  the producer span. Event bodies and CloudEvents attributes are unchanged.
- A new route chain, pool or JSON log handler goes through these helpers; a
  fitness test fails on an unwrapped handler or an untraced pool.
