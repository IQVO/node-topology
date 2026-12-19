# ADR 0021: fast assortment volume on the operational profile (dm3, node-declared)

## Status

Accepted (2026-12-04). Implemented on `develop` (status updated 2026-12-18 from Proposed; see commit 8983b2f).

## Context

The network roadmap (feature F27, fast-node assortment advisory) lets
seller-inbound rank the items a fast fulfilment centre should hold forward.
The advisory needs one number from the topology: how much volume the node
reserves for that curated fast assortment. The profile has none. The only
volume figure is `inbound.monthlyVolumeDm3` (ADR 0019), which says what the
building RECEIVES per month; the forward storage of the fast tier is another
fact and must not be read from it.

## Decision

1. **A top-level optional field of the operational profile.**
   `fastAssortmentVolumeDm3`, an optional `*int` of cubic decimetres, next to
   `throughputCap`, not inside `inbound` (inbound limits describe goods
   received and are allowed on every INBOUND-capable type; this one describes
   forward storage of a fulfilment centre). Unit: dm3, the unit of
   `monthlyVolumeDm3` and of seller-inbound's `unitVolumeDm3`. Range 1 to
   2147483647 (`shared.Invalid` / 422 `validation-failed` outside it).
2. **Only a FULFILLMENT_CENTER declares it.** Any other type is refused with
   422 `validation-failed` (no new problem slug, so no new replay class under
   ADR 0020). The gate runs in `DeclareProfile` only; `Restore` keeps reading
   what is stored. Absent means the node holds no curated fast assortment.
3. **The wire.** `NodeOperationalProfileDeclared.data.fastAssortmentVolumeDm3`
   is optional and omitted when absent; the REST `declareNodeProfile` body and
   the node view carry the same optional key. Additive: a consumer that does
   not know the field ignores it (decode tolerance is inferred for Kafka
   consumers: no strict Kafka decoder was found; only seller-inbound needs it).
4. **Storage.** Migration 0010 adds the nullable first-class column
   `node_profile_revisions.fast_assortment_volume_dm3 INTEGER NULL CHECK
   (fast_assortment_volume_dm3 BETWEEN 1 AND 2147483647)`, as ADR 0019 did.
   Legacy rows keep NULL. Revisions stay append-only.
5. **Opt-in.** Nothing changes until a vendor or the planner declares the
   field: a declaration without it produces a byte-identical event and view
   (golden tests).

## Consequences

- seller-inbound (F27 follow-up) can decode the key into its node view and
  answer "not a fast node" when it is absent.
- The other profile consumers (delivery-promise, order-sourcing,
  linehaul-transportation, node-performance, vendor-connectivity) need no
  change; their pinned copies of the event go stale only in the optional field.
- Declared, not measured: this context does not check that the assortment
  fits the building.
