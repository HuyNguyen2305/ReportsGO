-- When the job was finished. Empty for jobs that are not completed, and for completed jobs from before this column.
ALTER TABLE jobs ADD COLUMN completed_at timestamptz;
