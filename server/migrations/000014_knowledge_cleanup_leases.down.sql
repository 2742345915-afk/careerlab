ALTER TABLE knowledge_cleanup_jobs
 DROP KEY knowledge_cleanup_claim,
 DROP COLUMN lease_token,
 DROP COLUMN lease_until;
