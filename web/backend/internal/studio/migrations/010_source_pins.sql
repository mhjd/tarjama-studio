-- Cleanup intent deliberately survives deletion of the project or dubbing job.
CREATE TABLE source_pin_operations (
  key text PRIMARY KEY,
  owner_id text NOT NULL,
  project_id text NOT NULL,
  media text NOT NULL,
  generation bigint NOT NULL,
  source_version bigint NOT NULL,
  job_id text NOT NULL DEFAULT '',
  job_lease text NOT NULL DEFAULT '',
  expected_sha256 text NOT NULL DEFAULT '',
  state text NOT NULL CHECK (state IN ('requested','bound','committed','abort_requested','aborted','retire_requested','retired')),
  size bigint NOT NULL DEFAULT 0,
  sha256 text NOT NULL DEFAULT '',
  attempts integer NOT NULL DEFAULT 0,
  next_attempt_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX source_pin_active_project ON source_pin_operations(owner_id,project_id,media,generation,job_id)
  WHERE state NOT IN ('aborted','retired');
CREATE INDEX source_pin_reconcile ON source_pin_operations(state,updated_at);
