-- Independent from ordinary exports: no heavy operation can hold their lease.
CREATE TABLE voice_preferences (
 owner_id text PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
 voice_id text NOT NULL CHECK (voice_id IN ('4482','1770','6318'))
);
CREATE TABLE dubbing_jobs (
 id text PRIMARY KEY,
 project_id text NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
 owner_id text NOT NULL REFERENCES users(id),
 original_job text NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
 source_version bigint NOT NULL,
 generation bigint NOT NULL,
 voice_id text NOT NULL CHECK (voice_id IN ('4482','1770','6318')),
 quality text NOT NULL CHECK (quality IN ('low','high')),
 recipe text NOT NULL,
 input jsonb NOT NULL,
 state text NOT NULL DEFAULT 'queued' CHECK (state IN ('queued','running','succeeded','failed','cancelled','expired')),
 lease text NOT NULL DEFAULT '',
 lease_until timestamptz,
 message text NOT NULL DEFAULT '',
 created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(project_id,source_version,generation,voice_id,quality)
);
CREATE TABLE dubbing_units (
 job_id text NOT NULL REFERENCES dubbing_jobs(id) ON DELETE CASCADE,
 ordinal integer NOT NULL CHECK (ordinal >= 0),
 phase text NOT NULL CHECK (phase IN ('synthesize','align','render','assemble')),
 checkpoint jsonb NOT NULL,
 elapsed_ms bigint NOT NULL CHECK (elapsed_ms >= 0),
 audio_ms bigint NOT NULL CHECK (audio_ms >= 0),
 text_chars integer NOT NULL CHECK (text_chars >= 0),
 source_ms bigint NOT NULL CHECK (source_ms >= 0),
 PRIMARY KEY (job_id,ordinal,phase)
);
CREATE INDEX dubbing_schedule ON dubbing_jobs(state,updated_at);
