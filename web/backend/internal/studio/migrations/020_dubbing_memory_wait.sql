ALTER TABLE dubbing_jobs ADD COLUMN next_attempt_at timestamptz NOT NULL DEFAULT now();
CREATE TABLE dubbing_memory_waits (
 job_id text PRIMARY KEY REFERENCES dubbing_jobs(id) ON DELETE CASCADE,
 ordinal integer NOT NULL CHECK (ordinal >= 0),
 phase text NOT NULL CHECK (phase IN ('synthesize','align')),
 old_key text NOT NULL,
 remote_id text NOT NULL,
 retry_token text NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now()
);
