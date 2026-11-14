CREATE TABLE IF NOT EXISTS model_runs (
 id VARCHAR(96) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin PRIMARY KEY,
 owner_id VARCHAR(96) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL,
 request_id VARCHAR(128) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL,
 role VARCHAR(20) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
 input_hash CHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
 payload JSON NOT NULL,
 created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 UNIQUE KEY model_run_request(owner_id,request_id,role),
 KEY model_run_created(created_at)
) ENGINE=InnoDB;
