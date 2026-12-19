# Property-based and fuzz tests

> Fleet rule: `.claude/rules/fleet/property-and-fuzz-testing.md`. Run: `make prop` (rapid, 1000 checks), `make fuzz-smoke` (every `Fuzz*`, 10s each).

## Fuzz targets (Go native fuzzing)

| Target | Package | Contract |
|---|---|---|
| `FuzzDecodeStrictAcceptsOnlyOneJSONValue` | `internal/adapters/inbound/a2a` | FuzzDecodeStrictAcceptsOnlyOneJSONValue: any bytes either decode or are rejected; an accepted document is one JSON value (trailing data, including a stray closing bracket, is never accepted), or empty (documented: an absent docume |
| `FuzzParseSkillRequestText` | `internal/adapters/inbound/a2a` | FuzzParseSkillRequestText: a text part holding any string never panics the request parser; an accepted request names a skill and came from valid JSON; a rejected one is a 400 malformed-skill-request problem and a zero request. |
| `FuzzSkillArguments` | `internal/adapters/inbound/a2a` | FuzzSkillArguments: arbitrary argument bytes to either skill never panic and never end in an internal error: they come back as a result or as a 400 (unusable arguments) / 404 (unassigned prefix) / 422 (a filter that is not an enum |
| `FuzzAnswerTextPart` | `internal/adapters/inbound/a2a` | FuzzAnswerTextPart: a whole delegation (any text in the first part) is always answered, never raised: the reply is one agent message with a data part and a text summary, whose envelope carries exactly one of a result and a problem |
| `FuzzFindNodesFilters` | `internal/adapters/inbound/a2a` | FuzzFindNodesFilters: a type or status that is not an enumeration value is a 422 problem; any other combination answers with a count that matches its list, and every node listed matches every filter that is set (the filters combin |
| `FuzzParseServiceAreaURI` | `internal/adapters/inbound/mcp` | FuzzParseServiceAreaURI: an accepted URI names a non-empty postal prefix without a slash and rebuilds to the same URI, so what a client sends is exactly what was parsed; everything else is an error that returns no prefix. |
| `FuzzToolCallRawArguments` | `internal/adapters/inbound/mcp` | FuzzToolCallRawArguments: any JSON arguments to any tool name never panic the server and never poison the session: a well-formed call afterwards still answers from the seeded world. |
| `FuzzListNodesFilters` | `internal/adapters/inbound/mcp` | FuzzListNodesFilters: a type or status that is not an enumeration value is refused as validation-failed (a tool error, never a transport error) and any other combination answers; every node an answer carries matches every set filt |
| `FuzzResolveServiceAreaPrefix` | `internal/adapters/inbound/mcp` | FuzzResolveServiceAreaPrefix: a postal prefix is matched exactly: only the assigned one resolves, every other string is a not-found tool error, and the answer to the assigned one names the delivery station of the seeded world. |
| `FuzzNodeIDLookup` | `internal/adapters/inbound/mcp` | FuzzNodeIDLookup: a node id is matched exactly: only an id the registry holds is found, every other string is a not-found tool error, never a transport error. |
| `FuzzDecodeJSONAcceptsOnlyOneJSONValue` | `internal/adapters/inbound/http` | FuzzDecodeJSONAcceptsOnlyOneJSONValue: any request body either decodes or is rejected; an accepted body is exactly one JSON value (trailing data, including a stray closing bracket, is never accepted). |
| `FuzzContainsNULAgreesWithJSONStrings` | `internal/adapters/inbound/http` | FuzzContainsNULAgreesWithJSONStrings: containsNUL never panics on any bytes, and for a JSON string it agrees with the string itself (raw NUL byte or the \u0000 escape found; an escaped backslash followed by "u0000" is not a NUL). |
| `FuzzWriteRequestBodies` | `internal/adapters/inbound/http` | FuzzWriteRequestBodies: any body sent to any state-changing route answers with a 2xx or a 4xx problem and never a 5xx: a 4xx is application/problem+json with a non-empty slug, a 2xx is JSON, and a refused write leaves the world by |
| `FuzzDecodeCursor` | `internal/adapters/inbound/http/page` | FuzzDecodeCursor: any string is either rejected with ErrInvalidCursor or decodes to a position with a non-empty id that re-encodes to a cursor decoding to the same position. |
| `FuzzLimitAndCursorQuery` | `internal/adapters/inbound/http/page` | FuzzLimitAndCursorQuery: any raw query string never panics the query readers, and Limit only ever returns a value inside 1..MaxLimit. |
| `FuzzRestoreSnapshotJSON` | `internal/domain/lane` | FuzzRestoreSnapshotJSON: a persisted lane, however corrupt, never panics Restore; a refusal is an invalid-snapshot error; an accepted row has distinct endpoints, a transit in range, declared values inside their ceilings and a clos |
| `FuzzPostalPrefixShape` | `internal/domain/servicearea` | FuzzPostalPrefixShape: Valid never panics on any string and agrees with the documented shape. |
| `FuzzRestoreSnapshotJSON` | `internal/domain/servicearea` | FuzzRestoreSnapshotJSON: a persisted service area, however corrupt, never panics Restore; an accepted row snapshots back to itself and restores again, and has a known delivery mode with a carrier list that fits it. |
| `FuzzRestoreSnapshotJSON` | `internal/domain/region` | FuzzRestoreSnapshotJSON: a persisted region, however corrupt, never panics Restore; a refusal is an invalid-snapshot error; an accepted row snapshots back to itself. |
| `FuzzNewOperationalProfileJSON` | `internal/domain/node` | FuzzNewOperationalProfileJSON: any declaration, however malformed, either is refused or yields a profile whose invariants hold (strictly ascending ISO holidays, every cutoff inside the hours of each day it applies to, valid HH:mm  |
| `FuzzRestoreSnapshotJSON` | `internal/domain/node` | FuzzRestoreSnapshotJSON: a persisted row, however corrupt, never panics Restore; a row it accepts snapshots back to itself and restores again (a corrupt row can never become a live aggregate, a live one can always be saved). |
| `FuzzTimeOfDayAndTimezoneShapes` | `internal/domain/node` | FuzzTimeOfDayAndTimezoneShapes: the HH:mm and timezone validators never panic on any string and agree with their documented shapes; Minutes of a valid HH:mm is inside the day. |

## Properties (pgregory.net/rapid)

| Test | Package | Property |
|---|---|---|
| `TestCursorRoundTripProp` | `internal/adapters/inbound/http/page` | TestCursorRoundTripProp: Decode(Encode(p)) == p for every position with a non-empty id. |
| `TestPagesConcatenateToTheFullListProp` | `internal/adapters/inbound/http/page` | TestPagesConcatenateToTheFullListProp: walking a keyset-ordered collection page by page returns every row once, in order, never more than `limit` per page, and ends on a page without a cursor. |
| `TestLimitProp` | `internal/adapters/inbound/http/page` | TestLimitProp: Limit accepts exactly the integers 1..MaxLimit and rejects everything else. |
| `TestOpenAcceptsExactlyTheAllowedLanesProp` | `internal/domain/lane` | TestOpenAcceptsExactlyTheAllowedLanesProp: Open succeeds exactly when the id, mode and transit are valid, the two endpoints differ, the (origin type, destination type) pair is in the model's lane rules (or is a RESERVE fulfilment  |
| `TestLaneLifecycleProp` | `internal/domain/lane` | TestLaneLifecycleProp drives an OPEN lane through random declare-cost / declare-emission / close commands, in and out of range: declarations only on an OPEN lane, CLOSED is terminal and keeps the declared values, a refused command |
| `TestServiceAreaAssignmentProp` | `internal/domain/servicearea` | TestServiceAreaAssignmentProp drives one postal prefix through random assignments and reassignments (stations that are or are not ACTIVE delivery stations, regions that do or do not match, carrier lists lawful or not, versions sta |
| `TestPostalPrefixShapeProp` | `internal/domain/servicearea` | TestPostalPrefixShapeProp: a postal prefix is valid exactly when it is 1 to 16 characters of A-Z 0-9 and hyphen, matched as written (lowercase and padded forms are not normalised into validity). |
| `TestDefineAcceptsExactlyValidRegionsProp` | `internal/domain/region` | TestDefineAcceptsExactlyValidRegionsProp: Define succeeds exactly when the id, the code (1 to 16 of A-Z 0-9 _ -) and the name (trimmed, non-blank, at most 120 characters, no control characters) are valid; a success is version 1 wi |
| `TestNodeLifecycleProp` | `internal/domain/node` | TestNodeLifecycleProp drives a node through random activate / suspend / retire / declare-profile commands, valid and invalid, and checks every outcome against the transition table and the profile rules: refused commands change not |
| `TestRestoreRefusesCorruptRowsProp` | `internal/domain/node` | TestRestoreRefusesCorruptRowsProp: a snapshot a node produced always restores; the same row with exactly one invariant broken never does, and the refusal is ErrInvalidSnapshot (a corrupt row cannot become a live aggregate). |
| `TestProfileAcceptedIsNormalisedAndIsolatedProp` | `internal/domain/node` | TestProfileAcceptedIsNormalisedAndIsolatedProp: a valid declaration is accepted; the profile holds sorted unique holidays, reports Complete exactly when it has a cutoff and a handling time, re-validates to itself, and shares no me |
| `TestProfileCopiesAreIsolatedProp` | `internal/domain/node` | TestProfileCopiesAreIsolatedProp: Profile() hands out a deep copy: scribbling on it never reaches the node. |
| `TestRegisterAcceptedIsRestorableProp` | `internal/domain/node` | TestRegisterAcceptedIsRestorableProp: any valid registration is accepted as PROPOSED at version 1 with the capabilities of its type, and its snapshot restores unchanged (a registered node can always be loaded back). |
| `TestRegisterRefusesEachBrokenRuleProp` | `internal/domain/node` | TestRegisterRefusesEachBrokenRuleProp: a valid registration with exactly one rule broken is refused with that rule's sentinel, returns no node and no events. |
| `TestValueParsersAgreeWithTheirShapesProp` | `internal/domain/node` | TestValueParsersAgreeWithTheirShapesProp: the hand-written character loops of ID, HH:mm and timezone validation accept exactly the strings their documented shape (as a regular expression) names, for arbitrary input. |
| `TestTimeOfDayMinutesRoundTripProp` | `internal/domain/node` | TestTimeOfDayMinutesRoundTripProp: every minute of the day renders as a valid HH:mm that reads back to the same minute, and times are ordered by their minutes. |
| `TestValidTextNProp` | `internal/domain/node` | TestValidTextNProp: free text is accepted exactly when it is non-blank, trimmed, control-free and within the character limit (counted in characters, not bytes). |
| `TestNodeLifecyclePropCoverage` | `internal/domain/node` | Generator check of `TestNodeLifecycleProp` at the default 100 checks (two pooled runs): every command, state and accepted/refused outcome reached. |
| `TestLaneLifecyclePropCoverage` | `internal/domain/lane` | Generator check of `TestLaneLifecycleProp`. |
| `TestServiceAreaAssignmentPropCoverage` | `internal/domain/servicearea` | Generator check of `TestServiceAreaAssignmentProp`. |
| `TestValidIDProp` | `internal/domain/shared` | An id is valid exactly when it matches `^[A-Za-z0-9][A-Za-z0-9._:-]{0,63}$` (regular-expression oracle, length boundaries drawn explicitly). |
| `TestValidTextNProp` | `internal/domain/shared` | `ValidTextN`/`ValidText` agree with the written-out rule (non-blank, trimmed, at most `limit` characters, no C0 control, no DEL), limits drawn at length-1/length/length+1. |
| `TestUTCProp` | `internal/domain/shared` | `UTC` keeps the zero time zero, turns any instant into the same instant in UTC, and is idempotent. |
| `TestApplyWindowProp` | `internal/application/repository` | `Apply` cuts an id-ordered list to its keyset window exactly as a naive reference (filter after `AfterID`, then the first `Limit`). |
| `TestServiceModelProp` | `internal/application/usecases` | Model-based test of the command use cases over the in-memory adapters (see "Model-based coverage"). |
| `TestServiceModelPropCoverage` | `internal/application/usecases` | Generator check of `TestServiceModelProp` (two pooled runs, ~40 required outcomes). |

## Model-based coverage

Classes follow the fleet standard (A stateful aggregate -> model-based test; B pure policy / value -> Hughes
properties; C projection -> replay; D decoder -> fuzz; E nothing to test).

| Package | Class | Model / property test | Notes |
|---|---|---|---|
| `internal/domain/node` | A | `TestNodeLifecycleProp` + `TestNodeLifecyclePropCoverage` (upgraded) | Register, Activate, Suspend, Retire, DeclareProfile; explicit 5-80 step weighted loop with an `advance` action (see below). |
| `internal/domain/lane` | A | `TestLaneLifecycleProp` + `TestLaneLifecyclePropCoverage` (upgraded); `TestOpenAcceptsExactlyTheAllowedLanesProp` for the factory | Close, DeclareCost, DeclareEmission. |
| `internal/domain/servicearea` | A | `TestServiceAreaAssignmentProp` + `TestServiceAreaAssignmentPropCoverage` (upgraded) | Assign (factory, now inside the model) and Reassign. |
| `internal/domain/region` | B | `TestDefineAcceptsExactlyValidRegionsProp`, `FuzzRestoreSnapshotJSON` (wave 1, kept) | One state, DEFINED, and no command method (no rename, no removal): Define is a validated factory, so the factory property and the Restore fuzz cover it. |
| `internal/domain/shared` | B | `TestValidIDProp`, `TestValidTextNProp`, `TestUTCProp` (new) | Reference oracles for the id and text rules, an algebraic law for `UTC`. |
| `internal/application/usecases` | A (service) | `TestServiceModelProp` + `TestServiceModelPropCoverage` (new) | Every command use case over `memory.Store`. |
| `internal/application/repository` | B | `TestApplyWindowProp` (new) | The keyset window shared by every List. |
| `internal/application/views` | B | none new | Field-by-field copies of an aggregate into a DTO: pinned by `views_test.go` and checked again by the service model (returned views against the model). |
| `internal/application/ports`, `internal/application/outbox` | E | none | Interfaces, sentinels and plain message types: no behaviour. |

What the wave-2 upgrade added to the three wave-1 domain models (each was missing all of it):

- The exact refusal: wave 1 accepted any sentinel of any rule the command broke; the models now name the FIRST
  rule in the order the aggregate checks them (node: RETIRED, stale revision, the declaration's own rule, the
  completeness of an ACTIVE fulfilment centre, then the late sort dwell rule; lane: value range before state; service
  area: version range, station, stale version, region, carrier shape, handoff nodes). A refused command still has
  to leave the snapshot and the pending events unchanged.
- Event postconditions: every accepted command must raise exactly the one event the model builds (every payload
  field, version+1, the instant in UTC). Wave 1 checked the event name and version only.
- A non-UTC caller clock (`propZone`) and a re-zoned Restore: the aggregate must store and publish UTC, and a row
  whose instants come back in another zone must restore to the UTC row.
- Aliasing: scribbling on the snapshot a node or area was restored from, on the caller's carrier list or on the
  event's carrier list must not reach the aggregate.
- A full getter view compared with the model after every step (lifecycle instants, suspension, current profile in
  its normal form, AcceptsDemand) instead of status/version only.
- Generator coverage twins (`...PropCoverage`): every action ran and every state and outcome was reached, stable at
  rapid's default 100 checks (0 misses in 200-600 repetitions each, `go test -run PropCoverage -count=N`).
- Node: an explicit weighted loop (5-80 steps) instead of `t.Repeat`, because with four uniform commands the
  absorbing RETIRED state ended most runs before a fulfilment centre could reach "SUSPENDED with an incomplete
  revision" (the only way to see Activate refuse a SUSPENDED node). An `advance` action runs the next legal
  happy-path command through the same checked helpers; fulfilment centres are drawn in 8 of 20 runs.

The service model (`internal/application/usecases/service_model_prop_test.go`) drives DefineRegion, RegisterNode,
DeclareOperationalProfile, Activate/Suspend/RetireNode, OpenLane, CloseLane, DeclareLaneCost and AssignServiceArea
over one atomic `memory.Store` (its unit of work rolls a refused command back, so "refused changes nothing" is real)
against a model of regions, nodes, lanes and areas. After every command: the error is the sentinel of the first rule
broken (unknown id first, then the domain's rules, then the uniqueness checks: vendor code, region code, duplicate
lane); a refusal publishes nothing; an acceptance publishes exactly one event, encoded through the real
`kafka.Encoder` and decoded with `cloudevents.Decode`, whose CloudEvents 1.0 type (literal strings), subject, Kafka key
and time match the model; minted ids are fresh; the returned view agrees; and the store holds exactly the modelled
aggregates (`memory.Counts`: rows, profile revisions, outbox length, sum of versions). A `retry` action re-sends the
last command exactly as it was sent. An `advance` action builds the network the deep commands need (an ACTIVE
sortation centre and delivery station, the lane between them, an ACTIVE fulfilment centre).

Idempotency keys: the Idempotency-Key guard is the HTTP middleware `RequireIdempotencyKey(pool *pgxpool.Pool, ...)`,
backed by the `idempotency_keys` table only (no in-memory store), so it cannot run over the in-memory adapters; it
stays covered by `idempotency_*_integration_test.go` (testcontainers). The use cases themselves take no key: the
service model therefore pins what a re-send does at the use-case level (see Observations).

## Not covered, and why

- Kafka consumers: node-topology consumes no topic, so there is no consumer fuzz target (the outbox/relay side is covered by the existing integration tests).
- MCP/A2A `rejectNUL` and the REST NUL guards beyond `containsNUL`: against the in-memory store a NUL prefix is simply "not found", so no property distinguishes the guard (it protects Postgres); covered by the example and integration tests.
- Postgres repositories, idempotency-key replay middleware and the outbox relay: need a database, covered by the testcontainers integration tests.
- `inbound` limits (carton dims, monthly volume) are generated but not modelled field by field; they are checked through the profile round trip and the capability gate.
- Region has no transition, so it gets a Define/Restore property rather than a state-machine test; the richest aggregate (Node) has the model-based test, Lane and ServiceArea have their own.

## Findings

- Wave 2 (model-based tests): no defect found in the domain or the use cases. Each new or upgraded property was proven
  able to fail: 27 hand mutations (state not cleared on Activate, event payload and instant zone, rule order swapped
  in DeclareProfile / DeclareCost / Open / Reassign, Restore without UTC or aliasing the snapshot, unsorted holidays,
  carrier lists aliased, id/text/UTC rules loosened, the keyset window off by one, a use case publishing nothing or
  twice, a skewed clock, a region miss turned into not-found, an assignment never saved or always new) all fail the
  named property with a shrunk counterexample.
- Fixed (pure bug fix, kit): `decodeStrict` (a2a skills) and `decodeJSON` (REST) used `dec.More()` to reject trailing data, which is false before `}`/`]`, so a body like `{}}` was accepted. The second token must now be EOF (2 sites). Guarded by the kit's two decoder fuzz targets, whose seeds include `{}}` and `{}]`.

## Observations

- Observation (docs, not changed): the `list_nodes` MCP tool, the `find_nodes` A2A skill and the MCP server instructions enumerate six node types (up to AIR_HUB); the seventh, PICKUP_POINT (ADR 0017, in openapi.yaml), is accepted as a filter by every surface. The list-filter fuzz targets pin the accepted behaviour (any of the seven types answers, anything else is validation-failed); the descriptions are the part that is behind.
- Observation (pinned, not changed): a profile cutoff exactly at the closing minute of a day is accepted (the window is inclusive at both ends); `TestProfileAcceptedIsNormalisedAndIsolatedProp` draws cutoffs on both boundaries and the fuzz invariant checks them, so a change to exclusive bounds fails.

- Observation (wave 2, pinned, not changed): the use cases have no idempotency of their own. The service model's
  `retry` re-sends the last command: a register with a vendor code, a define-region, an open-lane, an assignment and
  every lifecycle command are refused the second time (vendor code / region code taken, duplicate lane, stale
  version, illegal transition) and publish nothing; but a re-sent NETWORK node registration registers a second node
  and a re-sent cost declaration publishes a second `LaneCostDeclared`. The mandatory HTTP Idempotency-Key middleware
  replays the first answer for 24 hours, so the gap only shows after the key's TTL (or on a caller that sends a new
  key per retry).
- Observation (wave 2, pinned, not changed): `shared.ValidTextN` refuses C0 controls and DEL only; C1 controls
  (U+0080-U+009F) and other Unicode control characters inside the text are accepted, although the doc comment says
  "without control characters". `TestValidTextNProp` pins the current rule (`r < 0x20 || r == 0x7f`); tightening it
  is a contract decision for every free-text field (reasons, names, vendor codes).
- Observation (wave 2, not changed): `node.Restore` normalises the node's lifecycle instants to UTC but keeps the
  current profile revision's `DeclaredAt` in whatever zone the snapshot carries. The Postgres adapter rebuilds the
  profile through `NewOperationalProfile`, which normalises it, so production rows are UTC; only a hand-built
  snapshot keeps another zone (same instant). The model's re-zoned Restore check therefore re-zones the lifecycle
  instants only.
- cloudevents.Decode tolerates member order and numbers beyond float64 inside `data` (harness-template decision 0003): the SDK failed the envelope, dropped the members after `data` or cut `data` short, so a valid event was rejected as not-a-CloudEvent. `cloudevents_order_test.go` pins it.
