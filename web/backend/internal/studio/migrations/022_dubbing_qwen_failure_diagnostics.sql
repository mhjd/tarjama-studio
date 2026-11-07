-- Only a bounded classification is retained in the application database.
-- Unknown diagnostics remain unacknowledged on the private broker for review.
CREATE TABLE dubbing_qwen_failure_diagnostics (
 operation_key text PRIMARY KEY REFERENCES dubbing_operations(key),
 remote_id text NOT NULL,
 category text NOT NULL CHECK (category IN ('out_of_memory','storage_full','time_limit','invalid_input','model_unavailable','unknown','unavailable')),
 ack_confirmed boolean NOT NULL DEFAULT false,
 created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now()
);
