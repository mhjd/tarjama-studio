-- Private qualification only: one additional retry after an unacknowledged
-- failure, whose diagnostic remains quarantined on the broker.
CREATE TABLE dubbing_second_private_retries (
 job_id text PRIMARY KEY REFERENCES dubbing_jobs(id),
 ordinal integer NOT NULL CHECK (ordinal=71),
 phase text NOT NULL CHECK (phase='synthesize'),
 retry_token text NOT NULL UNIQUE,
 old_key text NOT NULL UNIQUE REFERENCES dubbing_operations(key),
 remote_id text NOT NULL,
 pin_id text NOT NULL,
 reason text NOT NULL CHECK (reason='operator_review_unacknowledged'),
 created_at timestamptz NOT NULL DEFAULT now()
);
