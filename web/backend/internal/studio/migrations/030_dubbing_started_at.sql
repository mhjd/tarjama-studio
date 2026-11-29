-- The wall clock belongs to this dubbing, never to an individual lease.
ALTER TABLE dubbing_jobs ADD COLUMN started_at timestamptz;
