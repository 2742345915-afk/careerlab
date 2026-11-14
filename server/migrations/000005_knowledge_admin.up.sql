CREATE TABLE IF NOT EXISTS admin_grants (
 user_id varchar(96) NOT NULL,
 capability varchar(64) NOT NULL,
 granted_by varchar(96) NOT NULL,
 created_at datetime(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 PRIMARY KEY(user_id,capability),
 FOREIGN KEY(user_id) REFERENCES account_users(id),
 FOREIGN KEY(granted_by) REFERENCES account_users(id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;
CREATE TABLE IF NOT EXISTS admin_audit (
 id varchar(96) PRIMARY KEY,
 actor_id varchar(96) NOT NULL,
 action varchar(64) NOT NULL,
 target_id varchar(128) NOT NULL,
 metadata json NOT NULL,
 created_at datetime(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 INDEX audit_actor(actor_id,created_at), INDEX audit_target(target_id,created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;
CREATE TABLE IF NOT EXISTS knowledge_sources (
 id varchar(96) PRIMARY KEY,
 name varchar(200) NOT NULL,
 kind varchar(32) NOT NULL,
 rights_holder varchar(200) NOT NULL,
 license_evidence text NOT NULL,
 contact varchar(254) NOT NULL,
 source_url varchar(2048) NOT NULL DEFAULT '',
 allow_storage boolean NOT NULL,
 allow_model boolean NOT NULL,
 allow_display boolean NOT NULL,
 allow_summary boolean NOT NULL,
 valid_from datetime(6) NULL,
 valid_until datetime(6) NULL,
 state varchar(24) NOT NULL DEFAULT 'ACTIVE',
 version integer NOT NULL DEFAULT 1,
 created_by varchar(96) NOT NULL,
 created_at datetime(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 FOREIGN KEY(created_by) REFERENCES account_users(id),
 CHECK(kind IN ('ORIGINAL','AUTHOR_SUBMISSION','LICENSED_DATASET','CONNECTOR')),
 CHECK(state IN ('ACTIVE','WITHDRAWN')),
 CHECK(version>0), CHECK(valid_until IS NULL OR valid_from IS NULL OR valid_until>valid_from)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;
CREATE TABLE IF NOT EXISTS knowledge_documents (
 id varchar(96) PRIMARY KEY,
 source_id varchar(96) NOT NULL,
 current_version integer NOT NULL DEFAULT 1,
 state varchar(24) NOT NULL DEFAULT 'ACTIVE',
 created_at datetime(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 FOREIGN KEY(source_id) REFERENCES knowledge_sources(id),
 CHECK(state IN ('ACTIVE','WITHDRAWN')), CHECK(current_version>0)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;
CREATE TABLE IF NOT EXISTS knowledge_versions (
 id varchar(96) PRIMARY KEY,
 document_id varchar(96) NOT NULL,
 version integer NOT NULL,
 content_type varchar(24) NOT NULL,
 title varchar(300) NOT NULL,
 body mediumtext NOT NULL,
 content_hash char(64) NOT NULL,
 original_url varchar(2048) NOT NULL DEFAULT '',
 rights_statement text NOT NULL,
 job_direction varchar(200) NOT NULL,
 reported_round varchar(100) NOT NULL DEFAULT '',
 reported_at varchar(100) NOT NULL DEFAULT '',
 applicable_version varchar(200) NOT NULL DEFAULT '',
 discussion text NOT NULL,
 tags json NOT NULL,
 allow_model boolean NOT NULL,
 allow_display boolean NOT NULL,
 review_status varchar(24) NOT NULL DEFAULT 'DRAFT',
 index_status varchar(24) NOT NULL DEFAULT 'NOT_BUILT',
 review_note varchar(2000) NOT NULL DEFAULT '',
 reviewed_by varchar(96) NULL,
 revision integer NOT NULL DEFAULT 1,
 created_by varchar(96) NOT NULL,
 created_at datetime(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 FOREIGN KEY(document_id) REFERENCES knowledge_documents(id),
 FOREIGN KEY(created_by) REFERENCES account_users(id),
 FOREIGN KEY(reviewed_by) REFERENCES account_users(id),
 UNIQUE(document_id,version),
 INDEX knowledge_hash(content_hash), INDEX knowledge_review(review_status,index_status),
 CHECK(content_type IN ('EXPERIENCE','TECHNICAL')),
 CHECK(review_status IN ('DRAFT','IN_REVIEW','APPROVED','REJECTED','WITHDRAWN')),
 CHECK(index_status IN ('NOT_BUILT','BUILDING','READY','FAILED')),
 CHECK(CHAR_LENGTH(body) BETWEEN 1 AND 50000), CHECK(revision>0)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;
CREATE TABLE IF NOT EXISTS knowledge_imports (
 id varchar(96) PRIMARY KEY,
 created_by varchar(96) NOT NULL,
 format varchar(8) NOT NULL,
 state varchar(24) NOT NULL DEFAULT 'PREFLIGHT',
 created_at datetime(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 FOREIGN KEY(created_by) REFERENCES account_users(id),
 CHECK(format IN ('JSONL','CSV')),
 CHECK(state IN ('PREFLIGHT','PROCESSING','SUCCEEDED','PARTIAL_FAILED','FAILED'))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;
CREATE TABLE IF NOT EXISTS knowledge_import_rows (
 import_id varchar(96) NOT NULL,
 row_no integer NOT NULL,
 status varchar(24) NOT NULL,
 error_code varchar(64) NOT NULL DEFAULT '',
 error_message varchar(500) NOT NULL DEFAULT '',
 input_data json NULL,
 content_hash char(64) NOT NULL DEFAULT '',
 document_id varchar(96) NULL,
 version_id varchar(96) NULL,
 PRIMARY KEY(import_id,row_no),
 FOREIGN KEY(import_id) REFERENCES knowledge_imports(id),
 FOREIGN KEY(document_id) REFERENCES knowledge_documents(id),
 FOREIGN KEY(version_id) REFERENCES knowledge_versions(id),
 CHECK(status IN ('VALID','INVALID','DUPLICATE','IMPORTED','FAILED'))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;
CREATE TABLE IF NOT EXISTS knowledge_chunks (
 id varchar(96) PRIMARY KEY,
 version_id varchar(96) NOT NULL,
 ordinal integer NOT NULL,
 body text NOT NULL,
 FOREIGN KEY(version_id) REFERENCES knowledge_versions(id),
 UNIQUE(version_id,ordinal),
 FULLTEXT KEY knowledge_chunk_text(body) WITH PARSER ngram
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;
CREATE TABLE IF NOT EXISTS knowledge_index_jobs (
 version_id varchar(96) PRIMARY KEY,
 state varchar(16) NOT NULL DEFAULT 'READY',
 attempts integer NOT NULL DEFAULT 0,
 available_at datetime(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 lease_until datetime(6) NULL,
 last_error varchar(64) NOT NULL DEFAULT '',
 FOREIGN KEY(version_id) REFERENCES knowledge_versions(id),
 CHECK(state IN ('READY','RUNNING','DONE','FAILED')),
 INDEX knowledge_index_due(state,available_at,lease_until)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;
CREATE TABLE IF NOT EXISTS knowledge_cleanup_jobs (
 source_id varchar(96) PRIMARY KEY,
 state varchar(16) NOT NULL DEFAULT 'READY',
 requested_at datetime(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 completed_at datetime(6) NULL,
 FOREIGN KEY(source_id) REFERENCES knowledge_sources(id),
 CHECK(state IN ('READY','DONE','FAILED'))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;
