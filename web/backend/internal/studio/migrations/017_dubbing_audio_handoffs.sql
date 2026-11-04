-- Cleanup must survive project deletion; entries contain only opaque IDs and hashes.
CREATE TABLE dubbing_audio_handoffs (
 operation_key text PRIMARY KEY,
 job_id text NOT NULL,
 owner_id text NOT NULL,
 project_id text NOT NULL,
 source_version bigint NOT NULL,
 generation bigint NOT NULL,
 pin_id text NOT NULL,
 remote_id text NOT NULL UNIQUE,
 manifest_sha256 text NOT NULL,
 samples bigint NOT NULL CHECK (samples > 0 AND samples <= 345600000),
 output_size bigint NOT NULL CHECK (output_size > 0 AND output_size <= 805306368),
 output_sha256 text NOT NULL,
 state text NOT NULL CHECK (state IN ('pending','committed','abort_requested','aborted','delete_requested','deleted')),
 acknowledged boolean NOT NULL DEFAULT false,
 updated_at timestamptz NOT NULL DEFAULT now()
);
