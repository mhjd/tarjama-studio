CREATE TABLE dubbing_composed_audio_checkpoints (
 operation_key text PRIMARY KEY,
 job_id text NOT NULL,
 owner_id text NOT NULL,
 project_id text NOT NULL,
 pin_id text NOT NULL,
 source_version bigint NOT NULL,
 generation bigint NOT NULL,
 manifest_sha256 text NOT NULL,
 remote_id text NOT NULL,
 output_sha256 text NOT NULL,
 output_size bigint NOT NULL,
 acknowledged boolean NOT NULL DEFAULT false,
 created_at timestamptz NOT NULL DEFAULT now()
);
