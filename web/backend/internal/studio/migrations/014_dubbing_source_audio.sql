CREATE TABLE dubbing_source_audio_checkpoints (
 operation_key text PRIMARY KEY,
 job_id text NOT NULL,
 owner_id text NOT NULL,
 project_id text NOT NULL,
 pin_id text NOT NULL,
 source_sha256 text NOT NULL,
 source_version bigint NOT NULL,
 generation bigint NOT NULL,
 manifest_sha256 text NOT NULL,
 remote_id text NOT NULL,
 flac_sha256 text NOT NULL,
 flac_size bigint NOT NULL,
 info_sha256 text NOT NULL,
 info_size bigint NOT NULL,
 acknowledged boolean NOT NULL DEFAULT false,
 created_at timestamptz NOT NULL DEFAULT now()
);
