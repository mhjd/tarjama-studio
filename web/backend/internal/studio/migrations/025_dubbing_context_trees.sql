-- Private candidate: no worker invokes this store without a qualified broker
-- completion and context-exhaustion protocol.
CREATE TABLE dubbing_context_trees (
 job_id text NOT NULL REFERENCES dubbing_jobs(id) ON DELETE CASCADE,
 ordinal integer NOT NULL CHECK (ordinal >= 0),
 source_version bigint NOT NULL,
 generation bigint NOT NULL,
 parent_key text NOT NULL,
 revision bigint NOT NULL CHECK (revision > 0),
 tree jsonb NOT NULL,
 updated_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(job_id, ordinal)
);
