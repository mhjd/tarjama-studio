-- No foreign key on job_id: cleanup intent survives deletion of a project/job.
CREATE TABLE dubbing_operations (
 key text PRIMARY KEY,
 job_id text NOT NULL,
 owner_id text NOT NULL,
 project_id text NOT NULL,
 ordinal integer NOT NULL,
 phase text NOT NULL,
 profile text NOT NULL,
 voice_id text NOT NULL,
 remote_id text NOT NULL DEFAULT '',
 retired boolean NOT NULL DEFAULT false,
 updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX dubbing_operations_cleanup ON dubbing_operations(retired,updated_at);
