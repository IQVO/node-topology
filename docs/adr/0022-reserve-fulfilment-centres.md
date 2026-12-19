# ADR 0022: reserve fulfilment centres

## Status

Accepted (2026-12-04). Implemented on `develop` (status updated 2026-12-18 from Proposed; see commit 8983b2f).

## Context

The network has no bulk or reserve echelon: every fulfilment centre is a
promise source. Feature F29 lets a promise be made against stock that sits in
a reserve building and is moved to a forward centre. F29 ships in steps; this
ADR is step F29a for node-topology only: the role and the transfer lane.
Seller-inbound's exclusion of a reserve centre as a placement target,
delivery-promise, order-sourcing and vendor-connectivity are follow-ups in
their own repos.

A role that decides which promises may use a building must not change between
profile revisions, so it is not a profile field.

## Decision

1. **A subtype.** `RESERVE` joins the FULFILLMENT_CENTER subtypes (SORTABLE,
   NON_SORTABLE, XL, SOFT_LINES, SUB_SAME_DAY, FRESH, MICRO). It is fixed at
   registration (`NodeRegistered.subtype`), like every subtype, and never
   changes. No new node type: a reserve building is vendor-operated, with the
   FC capabilities (Q1). `subtype` is free text in Postgres (no CHECK in
   migration 0001), so there is no migration for it.
2. **The transfer lane.** The type pair table is untouched (FC to FC is not
   in it). A lane FULFILLMENT_CENTER to FULFILLMENT_CENTER may open only when
   the origin subtype is RESERVE and the destination subtype is not RESERVE;
   otherwise 422 `lane-type-pair-not-allowed` (`ErrLaneTypePairNotAllowed`,
   FINAL replay class, as ADR 0020 lists: the subtypes never change). Both
   ends ACTIVE and one OPEN lane per (origin, destination, mode) still apply.
   `lane.ReserveLaneAllowed(origin, destination Subtype)` is the rule;
   `lane.Open` applies it after the pair table. A RESERVE origin keeps every
   legacy pair (to sortation, delivery station, air hub).
3. **No new event.** `NodeRegistered` carries the subtype, `LaneOpened` the
   two node ids. The asyncapi and openapi `NodeSubtype` enums gain `RESERVE`
   (additive). Whether linehaul-transportation schedules departures on an
   FC to FC lane is not verified here; the promise design does not rely on
   it.
4. **Opt-in by absence.** No node has the subtype today; nothing changes
   until one registers as RESERVE. The lane table for every existing pair is
   unchanged (test).

## Consequences

- Consumers that enumerate the subtype (delivery-promise, order-sourcing,
  seller-inbound) see a new value on the existing field; those that treat it
  as an opaque string are unaffected, those that validate it against a closed
  list must add it before the first RESERVE node registers.
- Until seller-inbound excludes the subtype, a RESERVE centre is a placement
  candidate there; do not register one before that follow-up merges.
- The model's `lane_rules` in warehouse-docs gains the subtype rule beside
  the pair table (follow-up; this repo pins its own copy in tests).
