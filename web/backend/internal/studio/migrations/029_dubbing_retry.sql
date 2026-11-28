-- A retry keeps the previous attempt and its broker receipts. Only one
-- attempt for each project revision, voice and quality can be active or ready.
ALTER TABLE dubbing_jobs
    DROP CONSTRAINT dubbing_jobs_project_id_source_version_generation_voice_id__key;
ALTER TABLE dubbing_jobs
    ADD COLUMN retry_of text UNIQUE REFERENCES dubbing_jobs(id) ON DELETE SET NULL;
CREATE UNIQUE INDEX dubbing_current_attempt
    ON dubbing_jobs(project_id,source_version,generation,voice_id,quality)
    WHERE state IN ('queued','running','succeeded');
