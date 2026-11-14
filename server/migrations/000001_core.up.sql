-- MySQL 8.0.16+; tables belong to the configured MYSQL_DSN database.
-- No automatic database creation or JSON-file fallback.
CREATE TABLE platform_core_lock (id integer PRIMARY KEY) ENGINE=InnoDB;
INSERT INTO platform_core_lock(id) VALUES (1);

-- Per-entity JSON details are versioned; identity, ownership, versions and run
-- uniqueness are constrained relationally. There is no whole-system JSON row.
CREATE TABLE account_users (
    id varchar(96) PRIMARY KEY,
    email varchar(254) NOT NULL UNIQUE,
    payload json NOT NULL,
    CHECK (email = lower(email)),
    CHECK (JSON_UNQUOTE(JSON_EXTRACT(payload,'$.id')) = id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;
CREATE TABLE account_sessions (
    id char(64) PRIMARY KEY,
    user_id varchar(96) NOT NULL,
    expires_at datetime(6) NOT NULL,
    payload json NOT NULL,
    FOREIGN KEY (user_id) REFERENCES account_users(id),
    INDEX sessions_owner(user_id),
    CHECK (JSON_UNQUOTE(JSON_EXTRACT(payload,'$.userId')) = user_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;
CREATE TABLE resume_versions (
    id varchar(96) PRIMARY KEY,
    owner_id varchar(96) NOT NULL,
    document_id varchar(96) NOT NULL,
    version integer NOT NULL,
    deleted boolean NOT NULL DEFAULT false,
    consent boolean NOT NULL DEFAULT false,
    payload json NOT NULL,
    FOREIGN KEY (owner_id) REFERENCES account_users(id),
    UNIQUE(document_id, version), UNIQUE(id, owner_id),
    INDEX resume_owner(owner_id, deleted), CHECK(version > 0),
    CHECK (JSON_UNQUOTE(JSON_EXTRACT(payload,'$.id')) = id AND JSON_UNQUOTE(JSON_EXTRACT(payload,'$.ownerId')) = owner_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;
CREATE TABLE job_versions (
    id varchar(96) PRIMARY KEY,
    owner_id varchar(96) NOT NULL,
    version integer NOT NULL,
    payload json NOT NULL,
    FOREIGN KEY (owner_id) REFERENCES account_users(id),
    UNIQUE(id, owner_id), CHECK(version > 0),
    CHECK (JSON_UNQUOTE(JSON_EXTRACT(payload,'$.id')) = id AND JSON_UNQUOTE(JSON_EXTRACT(payload,'$.ownerId')) = owner_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;
CREATE TABLE interview_sessions (
    id varchar(96) PRIMARY KEY,
    owner_id varchar(96) NOT NULL,
    version integer NOT NULL,
    status varchar(32) NOT NULL,
    payload json NOT NULL,
    FOREIGN KEY (owner_id) REFERENCES account_users(id),
    UNIQUE(id, owner_id), INDEX interviews_owner(owner_id), CHECK(version > 0),
    CHECK (JSON_UNQUOTE(JSON_EXTRACT(payload,'$.id')) = id AND JSON_UNQUOTE(JSON_EXTRACT(payload,'$.ownerId')) = owner_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;
CREATE TABLE interview_generation_runs (
    id varchar(96) PRIMARY KEY,
    interview_id varchar(96) NOT NULL,
    owner_id varchar(96) NOT NULL,
    request_id varchar(128) NOT NULL,
    status varchar(32) NOT NULL,
    expires_at datetime(6) NOT NULL,
    payload json NOT NULL,
    active_owner_id varchar(96) GENERATED ALWAYS AS (IF(status IN ('CREATED','RUNNING'), owner_id, NULL)) STORED,
    active_interview_id varchar(96) GENERATED ALWAYS AS (IF(status IN ('CREATED','RUNNING'), interview_id, NULL)) STORED,
    FOREIGN KEY (interview_id, owner_id) REFERENCES interview_sessions(id, owner_id),
    UNIQUE(interview_id, request_id),
    UNIQUE KEY one_active_run_per_account(active_owner_id),
    UNIQUE KEY one_active_run_per_interview(active_interview_id),
    INDEX run_expiry(status, expires_at),
    CHECK(status IN ('CREATED','RUNNING','SUCCEEDED','FAILED','CANCELLED','EXPIRED')),
    CHECK (JSON_UNQUOTE(JSON_EXTRACT(payload,'$.id')) = id AND JSON_UNQUOTE(JSON_EXTRACT(payload,'$.status')) = status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;
CREATE TABLE coding_submissions (
    id varchar(128) PRIMARY KEY,
    interview_id varchar(96) NOT NULL,
    owner_id varchar(96) NOT NULL,
    request_id varchar(128) NOT NULL,
    code_hash char(64) NOT NULL,
    kind varchar(16) NOT NULL,
    payload json NOT NULL,
    FOREIGN KEY (interview_id, owner_id) REFERENCES interview_sessions(id, owner_id),
    UNIQUE(interview_id, request_id), UNIQUE(id, interview_id, owner_id), CHECK(kind IN ('SAMPLE','FORMAL')),
    CHECK (JSON_UNQUOTE(JSON_EXTRACT(payload,'$.id')) = id AND JSON_UNQUOTE(JSON_EXTRACT(payload,'$.ownerId')) = owner_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;
CREATE TABLE coding_attempts (
    id varchar(96) PRIMARY KEY,
    submission_id varchar(128) NOT NULL,
    request_id varchar(128) NOT NULL,
    status varchar(32) NOT NULL,
    payload json NOT NULL,
    FOREIGN KEY (submission_id) REFERENCES coding_submissions(id),
    UNIQUE(submission_id, request_id), UNIQUE(id, submission_id),
    CHECK (JSON_UNQUOTE(JSON_EXTRACT(payload,'$.id')) = id AND JSON_UNQUOTE(JSON_EXTRACT(payload,'$.status')) = status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;
CREATE TABLE assessment_reports (
    id varchar(96) PRIMARY KEY,
    interview_id varchar(96) NOT NULL,
    owner_id varchar(96) NOT NULL,
    version integer NOT NULL,
    submission_id varchar(128),
    attempt_id varchar(96),
    status varchar(32) NOT NULL,
    payload json NOT NULL,
    FOREIGN KEY (interview_id, owner_id) REFERENCES interview_sessions(id, owner_id),
    FOREIGN KEY (submission_id) REFERENCES coding_submissions(id),
    FOREIGN KEY (submission_id, interview_id, owner_id) REFERENCES coding_submissions(id, interview_id, owner_id),
    FOREIGN KEY (attempt_id, submission_id) REFERENCES coding_attempts(id, submission_id),
    UNIQUE(interview_id, version), CHECK(version > 0),
    CHECK ((submission_id IS NULL) = (attempt_id IS NULL)),
    CHECK (JSON_UNQUOTE(JSON_EXTRACT(payload,'$.id')) = id AND JSON_UNQUOTE(JSON_EXTRACT(payload,'$.ownerId')) = owner_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;
CREATE TABLE memory_tasks (
    id varchar(96) PRIMARY KEY,
    owner_id varchar(96) NOT NULL,
    version integer NOT NULL,
    payload json NOT NULL,
    FOREIGN KEY (owner_id) REFERENCES account_users(id),
    INDEX tasks_owner(owner_id), CHECK(version > 0),
    CHECK (JSON_UNQUOTE(JSON_EXTRACT(payload,'$.id')) = id AND JSON_UNQUOTE(JSON_EXTRACT(payload,'$.ownerId')) = owner_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;
