-- Failed context jobs retain their remote diagnostics without ACK.
CREATE TABLE dubbing_context_failures (
 operation_key text PRIMARY KEY REFERENCES dubbing_operations(key),
 remote_id text NOT NULL,
 category text NOT NULL CHECK (category IN ('context_exhausted','generation_limit')),
 input_sha256 text NOT NULL,
 profile text NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now()
);
