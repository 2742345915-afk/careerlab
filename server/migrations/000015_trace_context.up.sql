ALTER TABLE platform_outbox
 ADD COLUMN traceparent VARCHAR(55) NOT NULL DEFAULT '' AFTER trace_id;

ALTER TABLE coding_dispatch_jobs
 ADD COLUMN traceparent VARCHAR(55) NOT NULL DEFAULT '' AFTER attempt_id;
