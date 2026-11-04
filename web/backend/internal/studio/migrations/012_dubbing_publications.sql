-- Cleanup and reconciliation intent survives deletion of projects and jobs.
-- This table does not make artifacts visible and installs no publication endpoint.
CREATE TABLE dubbing_publications (
 id text PRIMARY KEY,
 render_key text NOT NULL UNIQUE,
 remote_job_id text NOT NULL UNIQUE,
 owner_id text NOT NULL,
 project_id text NOT NULL,
 dubbing_job_id text NOT NULL,
 source_version bigint NOT NULL,
 generation bigint NOT NULL,
 lease_hash text NOT NULL,
 pin_id text NOT NULL,
 source_sha256 text NOT NULL,
 voice_sha256 text NOT NULL,
 voice_size bigint NOT NULL,
 subtitles_sha256 text NOT NULL,
 subtitles_size bigint NOT NULL,
 manifest_sha256 text NOT NULL,
 manifest bytea NOT NULL,
 output_sha256 text NOT NULL,
 output_size bigint NOT NULL,
 output_ms bigint NOT NULL,
 output_frames bigint NOT NULL,
 published_at timestamptz,
 acknowledged boolean NOT NULL DEFAULT false,
 state text NOT NULL CHECK (state IN ('prepared','moved','committed','abort_requested','aborted','delete_requested','deleted')),
 created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX dubbing_publication_reconcile ON dubbing_publications(state,updated_at);
