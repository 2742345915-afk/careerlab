CREATE TABLE IF NOT EXISTS coding_dispatch_jobs (
    attempt_id varchar(96) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL PRIMARY KEY,
    state varchar(24) NOT NULL DEFAULT 'READY',
    external_token varchar(256) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT '',
    lease_token varchar(128) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT '',
    lease_until datetime(6) NULL,
    available_at datetime(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    deadline_at datetime(6) NOT NULL,
    dispatch_count int NOT NULL DEFAULT 0,
    poll_count int NOT NULL DEFAULT 0,
    last_error varchar(64) NOT NULL DEFAULT '',
    created_at datetime(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    completed_at datetime(6) NULL,
    CONSTRAINT coding_dispatch_attempt_fk FOREIGN KEY (attempt_id) REFERENCES coding_attempts(id),
    CONSTRAINT coding_dispatch_state CHECK (state IN ('READY','DISPATCHING','POLLING','COMPLETED','FAILED')),
    INDEX coding_dispatch_due (state, available_at, lease_until)
) ENGINE=InnoDB;
