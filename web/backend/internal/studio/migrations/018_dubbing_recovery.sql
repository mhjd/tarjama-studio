-- Durable, explicit recovery identity. The cancelled operation and source pin
-- remain immutable history; no new job is automatically admitted.
CREATE TABLE dubbing_recoveries (
 job_id text PRIMARY KEY REFERENCES dubbing_jobs(id),
 owner_id text NOT NULL,
 project_id text NOT NULL,
 source_version bigint NOT NULL,
 generation bigint NOT NULL,
 original_pin text NOT NULL,
 source_sha256 text NOT NULL,
 retry_ordinal integer NOT NULL CHECK (retry_ordinal >= 0),
 retry_phase text NOT NULL CHECK (retry_phase IN ('synthesize','align')),
 retry_token text NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now()
);
