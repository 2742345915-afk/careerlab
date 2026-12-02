ALTER TABLE admin_audit DROP KEY admin_audit_created;
ALTER TABLE knowledge_imports DROP KEY knowledge_import_created;
ALTER TABLE knowledge_index_jobs DROP KEY knowledge_index_available;
ALTER TABLE knowledge_cleanup_jobs DROP KEY knowledge_cleanup_requested;
ALTER TABLE model_runs DROP KEY model_run_created_id;
