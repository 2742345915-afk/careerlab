ALTER TABLE admin_audit ADD KEY admin_audit_created(created_at,id);
ALTER TABLE knowledge_imports ADD KEY knowledge_import_created(created_at,id);
ALTER TABLE knowledge_index_jobs ADD KEY knowledge_index_available(available_at,version_id);
ALTER TABLE knowledge_cleanup_jobs ADD KEY knowledge_cleanup_requested(requested_at,source_id);
ALTER TABLE model_runs ADD KEY model_run_created_id(created_at,id);
