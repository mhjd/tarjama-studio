-- Explicit private recovery of one reviewed failed source window. Parent
-- assembly identity, successful source/VAD caches and diagnostics are retained.
CREATE TABLE dubbing_assembly_window_recoveries (
 job_id text PRIMARY KEY REFERENCES dubbing_jobs(id),
 retry_token text NOT NULL UNIQUE,
 failed_key text NOT NULL UNIQUE REFERENCES dubbing_direct_submissions(operation_key),
 failed_remote text NOT NULL,
 retry_key text NOT NULL UNIQUE,
 pin_id text NOT NULL,
 source_version bigint NOT NULL,
 generation bigint NOT NULL,
 source_sha256 text NOT NULL,
 manifest_sha256 text NOT NULL,
 diagnostic_sha256 text NOT NULL,
 qualified_profile_sha256 text NOT NULL,
 takes_sha256 text NOT NULL,
 source_cache_sha256 text NOT NULL,
 vad_cache_sha256 text NOT NULL,
 reason text NOT NULL CHECK(reason='source_window_sample_count_operator_review'),
 created_at timestamptz NOT NULL DEFAULT now()
);
