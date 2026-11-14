CREATE TABLE practice_sessions (
 id VARCHAR(96) PRIMARY KEY,
 organizer_id VARCHAR(96) NOT NULL,
 request_id VARCHAR(128) NOT NULL,
 title VARCHAR(200) NOT NULL,
 starts_at DATETIME(6) NOT NULL,
 ends_at DATETIME(6) NOT NULL,
 registration_deadline DATETIME(6) NOT NULL,
 capacity INT NOT NULL,
 visibility VARCHAR(16) NOT NULL,
 participant_role VARCHAR(200) NOT NULL DEFAULT '',
 location VARCHAR(500) NOT NULL DEFAULT '',
 meeting_url VARCHAR(2048) NOT NULL DEFAULT '',
 status VARCHAR(24) NOT NULL DEFAULT 'DRAFT',
 version INT NOT NULL DEFAULT 1,
 next_queue_order BIGINT NOT NULL DEFAULT 0,
 created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 CONSTRAINT practice_capacity CHECK (capacity BETWEEN 1 AND 100),
 CONSTRAINT practice_dates CHECK (ends_at > starts_at AND registration_deadline <= starts_at),
 CONSTRAINT practice_visibility CHECK (visibility IN ('PRIVATE','PUBLIC')),
 CONSTRAINT practice_status CHECK (status IN ('DRAFT','PUBLISHED','IN_PROGRESS','FINISHED','CANCELLED')),
 CONSTRAINT practice_version CHECK (version > 0),
 CONSTRAINT practice_organizer_fk FOREIGN KEY (organizer_id) REFERENCES account_users(id),
 UNIQUE KEY practice_create_request (organizer_id, request_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;
CREATE TABLE practice_registrations (
 id VARCHAR(96) PRIMARY KEY,
 session_id VARCHAR(96) NOT NULL,
 user_id VARCHAR(96) NOT NULL,
 status VARCHAR(24) NOT NULL,
 queue_order BIGINT NOT NULL,
 auto_promote BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 CONSTRAINT practice_reg_status CHECK (status IN ('CONFIRMED','WAITLISTED','CANCELLED','ATTENDED','NO_SHOW')),
 CONSTRAINT practice_reg_session_fk FOREIGN KEY (session_id) REFERENCES practice_sessions(id),
 CONSTRAINT practice_reg_user_fk FOREIGN KEY (user_id) REFERENCES account_users(id),
 UNIQUE KEY practice_user_once (session_id,user_id),
 KEY practice_waitlist (session_id,status,queue_order),
 KEY practice_by_user (user_id,session_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;
CREATE TABLE practice_requests (
 actor_id VARCHAR(96) NOT NULL,
 request_id VARCHAR(128) NOT NULL,
 fingerprint CHAR(64) NOT NULL,
 response JSON NULL,
 created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 PRIMARY KEY(actor_id,request_id),
 CONSTRAINT practice_request_actor_fk FOREIGN KEY(actor_id) REFERENCES account_users(id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;
CREATE TABLE platform_outbox (
 event_id VARCHAR(96) PRIMARY KEY,
 aggregate_id VARCHAR(96) NOT NULL,
 aggregate_version INT NOT NULL,
 event_type VARCHAR(96) NOT NULL,
 recipient_id VARCHAR(96) NOT NULL,
 trace_id VARCHAR(128) NOT NULL DEFAULT '',
 payload JSON NOT NULL,
 state VARCHAR(16) NOT NULL DEFAULT 'PENDING',
 attempt_count INT NOT NULL DEFAULT 0,
 available_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 lease_until DATETIME(6) NULL,
 lease_token VARCHAR(96) NOT NULL DEFAULT '',
 last_error VARCHAR(96) NOT NULL DEFAULT '',
 created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 published_at DATETIME(6) NULL,
 CONSTRAINT outbox_version CHECK (aggregate_version>0),
 CONSTRAINT outbox_state CHECK (state IN ('PENDING','PUBLISHING','PUBLISHED','DEAD')),
 CONSTRAINT outbox_recipient_fk FOREIGN KEY(recipient_id) REFERENCES account_users(id),
 KEY outbox_pending(state,available_at,created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;
CREATE TABLE platform_inbox (
 event_id VARCHAR(96) PRIMARY KEY,
 processed_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;
CREATE TABLE platform_consumer_failures (
 event_id VARCHAR(96) PRIMARY KEY,
 payload_hash CHAR(64) NOT NULL,
 reason VARCHAR(96) NOT NULL,
 created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;
CREATE TABLE notification_notifications (
 id VARCHAR(96) PRIMARY KEY,
 event_id VARCHAR(96) NOT NULL UNIQUE,
 recipient_id VARCHAR(96) NOT NULL,
 kind VARCHAR(96) NOT NULL,
 aggregate_id VARCHAR(96) NOT NULL,
 aggregate_version INT NOT NULL,
 read_at DATETIME(6) NULL,
 created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 CONSTRAINT notification_inbox_fk FOREIGN KEY(event_id) REFERENCES platform_inbox(event_id),
 CONSTRAINT notification_recipient_fk FOREIGN KEY(recipient_id) REFERENCES account_users(id),
 KEY notification_recipient(recipient_id,created_at DESC)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;
