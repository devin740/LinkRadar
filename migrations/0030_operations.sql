-- Look up a job's latest run and its staged rows without scanning all history.
CREATE INDEX IF NOT EXISTS crawl_runs_job_latest_idx ON crawl_runs (job_id,id DESC) WHERE job_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS staged_items_run_latest_idx ON staged_items (run_id,id DESC) WHERE run_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS jobs_finished_issue_idx ON jobs (finished_at DESC) WHERE state IN ('failed','dead','partial');
