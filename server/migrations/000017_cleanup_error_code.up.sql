ALTER TABLE knowledge_cleanup_jobs
 ADD COLUMN last_error varchar(64) NOT NULL DEFAULT '' AFTER completed_at;
