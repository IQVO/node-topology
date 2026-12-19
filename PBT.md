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

## Not covered, and why

- Kafka consumers: node-topology consumes no topic, so there is no consumer fuzz target (the outbox/relay side is covered by the existing integration tests).
- MCP/A2A `rejectNUL` and the REST NUL guards beyond `containsNUL`: against the in-memory store a NUL prefix is simply "not found", so no property distinguishes the guard (it protects Postgres); covered by the example and integration tests.
- Postgres repositories, idempotency-key replay middleware and the outbox relay: need a database, covered by the testcontainers integration tests.
- `inbound` limits (carton dims, monthly volume) are generated but not modelled field by field; they are checked through the profile round trip and the capability gate.
- Region has no transition, so it gets a Define/Restore property rather than a state-machine test; the richest aggregate (Node) has the model-based test, Lane and ServiceArea have their own.

## Findings

- Fixed (pure bug fix, kit): `decodeStrict` (a2a skills) and `decodeJSON` (REST) used `dec.More()` to reject trailing data, which is false before `}`/`]`, so a body like `{}}` was accepted. The second token must now be EOF (2 sites). Guarded by the kit's two decoder fuzz targets, whose seeds include `{}}` and `{}]`.

## Observations

- Observation (docs, not changed): the `list_nodes` MCP tool, the `find_nodes` A2A skill and the MCP server instructions enumerate six node types (up to AIR_HUB); the seventh, PICKUP_POINT (ADR 0017, in openapi.yaml), is accepted as a filter by every surface. The list-filter fuzz targets pin the accepted behaviour (any of the seven types answers, anything else is validation-failed); the descriptions are the part that is behind.
- Observation (pinned, not changed): a profile cutoff exactly at the closing minute of a day is accepted (the window is inclusive at both ends); `TestProfileAcceptedIsNormalisedAndIsolatedProp` draws cutoffs on both boundaries and the fuzz invariant checks them, so a change to exclusive bounds fails.

- cloudevents.Decode tolerates member order and numbers beyond float64 inside `data` (harness-template decision 0003): the SDK failed the envelope, dropped the members after `data` or cut `data` short, so a valid event was rejected as not-a-CloudEvent. `cloudevents_order_test.go` pins it.
