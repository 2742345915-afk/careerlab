CREATE TABLE assessment_records (
    id varchar(96) PRIMARY KEY,
    interview_id varchar(96) NOT NULL,
    owner_id varchar(96) NOT NULL,
    request_id varchar(128) NOT NULL,
    evidence_hash char(64) NOT NULL,
    plan_hash char(64) NOT NULL,
    payload json NOT NULL,
    FOREIGN KEY(interview_id,owner_id) REFERENCES interview_sessions(id,owner_id),
    UNIQUE(interview_id,request_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;
CREATE TABLE assessment_suggestion_decisions (
    id varchar(96) PRIMARY KEY,
    report_id varchar(96) NOT NULL,
    owner_id varchar(96) NOT NULL,
    suggestion_id varchar(128) NOT NULL,
    action varchar(16) NOT NULL,
    task_id varchar(96) NULL,
    payload json NOT NULL,
    FOREIGN KEY(report_id) REFERENCES assessment_reports(id),
    FOREIGN KEY(owner_id) REFERENCES account_users(id),
    UNIQUE(report_id,suggestion_id),
    CHECK(action IN ('ACCEPT','IGNORE'))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;
