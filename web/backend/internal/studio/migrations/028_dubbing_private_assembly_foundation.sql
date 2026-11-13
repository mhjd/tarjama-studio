-- Operational probe evidence; never rewrites an historical input/project.
CREATE TABLE dubbing_source_geometry (
 job_id text PRIMARY KEY REFERENCES dubbing_jobs(id) ON DELETE CASCADE,
 owner_id text NOT NULL, project_id text NOT NULL,
 source_version bigint NOT NULL, generation bigint NOT NULL,
 pin_id text NOT NULL, source_sha256 text NOT NULL,
 proof_key text NOT NULL UNIQUE, remote_id text NOT NULL,
 manifest_sha256 text NOT NULL, proof bytea NOT NULL CHECK(octet_length(proof) BETWEEN 1 AND 2048),
 acknowledged boolean NOT NULL DEFAULT false,
 proof_sha256 text NOT NULL, width integer NOT NULL, height integer NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 CHECK(width>=2 AND width<=1920 AND height>=2 AND height<=1080 AND width%2=0 AND height%2=0)
);
-- Reusable, bounded TestOnly preparation after operator-reviewed PRE-RENDER
-- application failures. It does not retry an unresolved broker failure.
CREATE TABLE dubbing_private_assembly_recoveries (
 job_id text NOT NULL REFERENCES dubbing_jobs(id),
 attempt integer NOT NULL CHECK(attempt BETWEEN 1 AND 3),
 retry_token text NOT NULL UNIQUE,
 review_sha256 text NOT NULL,
 reason text NOT NULL CHECK(reason ~ '^[a-z][a-z0-9_]{0,79}$'),
 owner_id text NOT NULL, project_id text NOT NULL,
 source_version bigint NOT NULL, generation bigint NOT NULL,
 pin_id text NOT NULL, source_sha256 text NOT NULL,
 assembly_key text NOT NULL, input_sha256 text NOT NULL,
 takes_sha256 text NOT NULL, caches_sha256 text NOT NULL,
 original_sha256 text NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(job_id,attempt)
);
