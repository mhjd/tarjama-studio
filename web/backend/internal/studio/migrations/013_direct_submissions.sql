CREATE TABLE dubbing_direct_submissions (
 operation_key text PRIMARY KEY,
 job_id text NOT NULL,
 definition bytea NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now()
);
