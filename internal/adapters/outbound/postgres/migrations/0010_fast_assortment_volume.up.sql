-- Optional declared fast assortment volume of a profile revision (ADR 0021):
-- the cubic decimetres of curated fast-tier assortment a fulfilment centre
-- holds forward. NULL = none declared, which is what every existing revision
-- keeps. First-class column with its own range check, like
-- monthly_volume_dm3 (migration 0009).
ALTER TABLE node_profile_revisions
    ADD COLUMN fast_assortment_volume_dm3 INTEGER NULL
    CHECK (fast_assortment_volume_dm3 BETWEEN 1 AND 2147483647);
