-- One explicitly attested private qualification retry, never a memory failure.
CREATE TABLE dubbing_exit1_private_retries (
 job_id text PRIMARY KEY REFERENCES dubbing_jobs(id),
 ordinal integer NOT NULL CHECK (ordinal=71),
 phase text NOT NULL CHECK (phase='synthesize'),
 retry_token text NOT NULL UNIQUE,
 old_key text NOT NULL,
 remote_id text NOT NULL,
 pin_id text NOT NULL,
 reason text NOT NULL CHECK (reason='exit_code_1_operator_attested'),
 created_at timestamptz NOT NULL DEFAULT now()
);
