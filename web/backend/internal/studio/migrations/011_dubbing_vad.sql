-- VAD results become acknowledgeable only after a durable, version-fenced checkpoint.
CREATE TABLE dubbing_vad_checkpoints (
 operation_key text PRIMARY KEY,
 job_id text NOT NULL REFERENCES dubbing_jobs(id) ON DELETE CASCADE,
 owner_id text NOT NULL,
 project_id text NOT NULL,
 ordinal integer NOT NULL,
 role text NOT NULL CHECK (role IN ('voice','source')),
 input_sha256 text NOT NULL,
 input_size bigint NOT NULL CHECK (input_size > 0),
 duration_ms bigint NOT NULL CHECK (duration_ms > 0),
 output_sha256 text NOT NULL,
 output_size bigint NOT NULL CHECK (output_size > 0),
 remote_id text NOT NULL,
 acknowledged boolean NOT NULL DEFAULT false,
 created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX dubbing_vad_ack_pending ON dubbing_vad_checkpoints(acknowledged,created_at);
