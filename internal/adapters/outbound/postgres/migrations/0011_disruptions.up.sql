-- Disruption read model (ADR 0038), fed by node-topology's DisruptionDeclared,
-- DisruptionRevised and DisruptionEnded. An ending is terminal (ended_at set);
-- effective_end is when the row stops having an effect.
CREATE TABLE rm_disruptions (
    disruption_id text        PRIMARY KEY,
    revision      integer     NOT NULL,
    node_ids      text[]      NOT NULL,
    lane_ids      text[]      NOT NULL,
    region_ids    text[]      NOT NULL,
    starts_at     timestamptz,
    ends_at       timestamptz,
    delay_minutes integer     NOT NULL,
    ended_at      timestamptz,
    effective_end timestamptz NOT NULL
);

-- A quote reads only the rows still in effect.
CREATE INDEX rm_disruptions_effective_end ON rm_disruptions (effective_end);
