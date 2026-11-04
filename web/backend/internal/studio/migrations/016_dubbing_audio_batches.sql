-- Intentionally no foreign key: cleanup can outlive deletion of a project.
CREATE TABLE dubbing_audio_batch_checkpoints (
 job_id text NOT NULL,
 ordinal integer NOT NULL CHECK (ordinal >= 0),
 owner_id text NOT NULL,
 project_id text NOT NULL,
 source_version bigint NOT NULL,
 generation bigint NOT NULL,
 pin_id text NOT NULL,
 plan_sha256 text NOT NULL,
 start_ms bigint NOT NULL,
 end_ms bigint NOT NULL,
 remote_id text NOT NULL,
 output_sha256 text NOT NULL,
 output_size bigint NOT NULL,
 PRIMARY KEY (job_id,ordinal)
);
