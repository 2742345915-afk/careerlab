CREATE TABLE account_email_tokens (
    user_id varchar(96) NOT NULL,
    kind varchar(32) NOT NULL,
    digest char(64) NOT NULL,
    created_at datetime(6) NOT NULL,
    expires_at datetime(6) NOT NULL,
    PRIMARY KEY(user_id, kind),
    UNIQUE KEY email_token_digest_kind(digest, kind),
    FOREIGN KEY(user_id) REFERENCES account_users(id) ON DELETE CASCADE,
    CHECK (kind IN ('VERIFY_EMAIL','PASSWORD_RESET')),
    CHECK (char_length(digest)=64)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

-- Accounts created before optional SMTP verification remain usable. New
-- accounts explicitly write emailVerified=false until their token is consumed.
UPDATE account_users
SET payload = JSON_SET(payload, '$.emailVerified', true)
WHERE JSON_EXTRACT(payload, '$.emailVerified') IS NULL;
