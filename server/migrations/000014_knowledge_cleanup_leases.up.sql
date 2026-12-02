ALTER TABLE knowledge_cleanup_jobs
 ADD COLUMN lease_until datetime(6) NULL,
 ADD COLUMN lease_token varchar(96) NULL,
 ADD KEY knowledge_cleanup_claim(state,lease_until,requested_at,source_id);
