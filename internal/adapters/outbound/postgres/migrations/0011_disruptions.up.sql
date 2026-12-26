-- Declared disruptions (ADR 0024): one row per Disruption aggregate. The scope
-- is three id arrays, not foreign keys: the use case checks that every id
-- exists, and nodes, lanes and regions are never deleted. New table only, so
-- the previous release keeps running against this schema.
CREATE TABLE disruptions (
    id                     TEXT        PRIMARY KEY,
    kind                   TEXT        NOT NULL CHECK (kind IN ('WEATHER', 'STRIKE', 'CLOSURE', 'OTHER')),
    node_ids               TEXT[]      NOT NULL,
    lane_ids               TEXT[]      NOT NULL,
    region_ids             TEXT[]      NOT NULL,
    starts_at              TIMESTAMPTZ NOT NULL,
    ends_at                TIMESTAMPTZ NOT NULL,
    expected_delay_minutes INTEGER     NOT NULL CHECK (expected_delay_minutes BETWEEN 1 AND 20160),
    note                   TEXT,
    state                  TEXT        NOT NULL CHECK (state IN ('DECLARED', 'ENDED')),
    revision               INTEGER     NOT NULL CHECK (revision >= 1),
    declared_at            TIMESTAMPTZ NOT NULL,
    ended_at               TIMESTAMPTZ,
    version                BIGINT      NOT NULL CHECK (version >= 1),
    CONSTRAINT disruptions_span CHECK (starts_at < ends_at),
    CONSTRAINT disruptions_scope CHECK (cardinality(node_ids) + cardinality(lane_ids) + cardinality(region_ids) BETWEEN 1 AND 200),
    CONSTRAINT disruptions_ended_at_matches_state CHECK ((state = 'ENDED') = (ended_at IS NOT NULL))
);
