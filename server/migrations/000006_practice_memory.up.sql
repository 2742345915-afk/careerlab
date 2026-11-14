ALTER TABLE practice_registrations ADD COLUMN attendance_recorded_by VARCHAR(96) NULL, ADD COLUMN attendance_recorded_at DATETIME(6) NULL;

CREATE TABLE practice_feedback (
 id VARCHAR(96) PRIMARY KEY,
 session_id VARCHAR(96) NOT NULL,
 author_id VARCHAR(96) NOT NULL,
 candidate_id VARCHAR(96) NOT NULL,
 strengths TEXT NOT NULL,
 suggestions TEXT NOT NULL,
 next_focus TEXT NOT NULL,
 status VARCHAR(16) NOT NULL DEFAULT 'DRAFT',
 version INT NOT NULL DEFAULT 1,
 created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 submitted_at DATETIME(6) NULL,
 withdrawn_at DATETIME(6) NULL,
 CONSTRAINT feedback_status CHECK (status IN ('DRAFT','SUBMITTED','WITHDRAWN')),
 CONSTRAINT feedback_not_self CHECK (author_id <> candidate_id),
 CONSTRAINT feedback_session_fk FOREIGN KEY (session_id) REFERENCES practice_sessions(id),
 CONSTRAINT feedback_author_fk FOREIGN KEY (author_id) REFERENCES account_users(id),
 CONSTRAINT feedback_candidate_fk FOREIGN KEY (candidate_id) REFERENCES account_users(id),
 UNIQUE KEY practice_feedback_author_candidate (session_id,author_id,candidate_id),
 KEY practice_feedback_candidate (candidate_id,status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE practice_shares (
 id VARCHAR(96) PRIMARY KEY,
 session_id VARCHAR(96) NOT NULL,
 owner_id VARCHAR(96) NOT NULL,
 source_kind VARCHAR(32) NOT NULL,
 source_id VARCHAR(96) NOT NULL,
 status VARCHAR(16) NOT NULL DEFAULT 'ACTIVE',
 version INT NOT NULL DEFAULT 1,
 created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 revoked_at DATETIME(6) NULL,
 CONSTRAINT share_status CHECK (status IN ('ACTIVE','REVOKED')),
 CONSTRAINT share_session_fk FOREIGN KEY(session_id) REFERENCES practice_sessions(id),
 CONSTRAINT share_owner_fk FOREIGN KEY(owner_id) REFERENCES account_users(id),
 UNIQUE KEY practice_source_share(session_id,owner_id,source_kind,source_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;
CREATE TABLE practice_share_recipients (
 share_id VARCHAR(96) NOT NULL,
 recipient_id VARCHAR(96) NOT NULL,
 PRIMARY KEY(share_id,recipient_id),
 CONSTRAINT share_recipient_share_fk FOREIGN KEY(share_id) REFERENCES practice_shares(id),
 CONSTRAINT share_recipient_user_fk FOREIGN KEY(recipient_id) REFERENCES account_users(id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE memory_entries (
 id VARCHAR(96) PRIMARY KEY,
 owner_id VARCHAR(96) NOT NULL,
 category VARCHAR(32) NOT NULL,
 content TEXT NOT NULL,
 state VARCHAR(16) NOT NULL,
 version INT NOT NULL DEFAULT 1,
 confirmed_at DATETIME(6) NULL,
 allow_history_reuse BOOLEAN NOT NULL DEFAULT FALSE,
 created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 CONSTRAINT memory_category CHECK (category IN ('GOAL','PREFERENCE','HISTORICAL_FEEDBACK')),
 CONSTRAINT memory_state CHECK (state IN ('PROPOSED','ACTIVE','REJECTED','DELETED','INVALIDATED')),
 CONSTRAINT memory_confirmation CHECK (state <> 'ACTIVE' OR confirmed_at IS NOT NULL),
 CONSTRAINT memory_owner_fk FOREIGN KEY(owner_id) REFERENCES account_users(id),
 KEY memory_owner_state(owner_id,state)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;
CREATE TABLE memory_sources (
 entry_id VARCHAR(96) NOT NULL,
 source_kind VARCHAR(32) NOT NULL,
 source_id VARCHAR(96) NOT NULL,
 source_version INT NOT NULL,
 turn_id VARCHAR(96) NOT NULL DEFAULT '',
 PRIMARY KEY(entry_id,source_kind,source_id,turn_id),
 CONSTRAINT memory_source_entry_fk FOREIGN KEY(entry_id) REFERENCES memory_entries(id),
 KEY memory_dependency(source_kind,source_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;
CREATE TABLE memory_requests (
 actor_id VARCHAR(96) NOT NULL,
 request_id VARCHAR(128) NOT NULL,
 fingerprint CHAR(64) NOT NULL,
 response JSON NULL,
 created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 PRIMARY KEY(actor_id,request_id),
 CONSTRAINT memory_request_actor_fk FOREIGN KEY(actor_id) REFERENCES account_users(id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;
CREATE TABLE memory_summaries (
 id VARCHAR(96) PRIMARY KEY,
 owner_id VARCHAR(96) NOT NULL,
 interview_id VARCHAR(96) NOT NULL,
 source_version INT NOT NULL,
 content TEXT NOT NULL,
 turn_ids JSON NOT NULL,
 version INT NOT NULL DEFAULT 1,
 state VARCHAR(16) NOT NULL DEFAULT 'ACTIVE',
 created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 CONSTRAINT summary_state CHECK(state IN ('ACTIVE','INVALIDATED','DELETED')),
 CONSTRAINT summary_owner_fk FOREIGN KEY(owner_id) REFERENCES account_users(id),
 UNIQUE KEY memory_interview_summary(owner_id,interview_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;
