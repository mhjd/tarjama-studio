-- Auditable private recovery attempts; existing retry identities stay intact.
CREATE TABLE dubbing_memory_retries (
 job_id text NOT NULL REFERENCES dubbing_jobs(id),
 ordinal integer NOT NULL CHECK (ordinal >= 0),
 phase text NOT NULL CHECK (phase IN ('synthesize','align')),
 attempt integer NOT NULL CHECK (attempt > 0),
 retry_token text NOT NULL,
 old_key text NOT NULL,
 remote_id text NOT NULL,
 pin_id text NOT NULL,
 reason text NOT NULL CHECK (reason='memory_below_threshold'),
 created_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY (job_id, ordinal, phase, attempt),
 UNIQUE (job_id, retry_token)
);
