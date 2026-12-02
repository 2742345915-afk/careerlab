CREATE TABLE account_recovery_codes (
    user_id varchar(96) PRIMARY KEY,
    digest char(64) NOT NULL,
    created_at datetime(6) NOT NULL,
    FOREIGN KEY (user_id) REFERENCES account_users(id) ON DELETE CASCADE,
    CHECK (char_length(digest) = 64)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;
