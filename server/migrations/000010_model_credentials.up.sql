-- Per-account BYOK secret. Never part of core JSON payloads or model metadata.
-- Deleted credentials retain only their owner/version tombstone.
CREATE TABLE account_model_credentials (
    owner_id varchar(96) PRIMARY KEY,
    provider varchar(16) NOT NULL DEFAULT '',
    model varchar(128) NOT NULL DEFAULT '',
    key_hint varchar(8) NOT NULL DEFAULT '',
    credential_version bigint NOT NULL DEFAULT 0,
    ciphertext blob NULL,
    nonce varbinary(12) NULL,
    updated_at datetime(6) NOT NULL,
    FOREIGN KEY (owner_id) REFERENCES account_users(id),
    CHECK (credential_version >= 0 AND credential_version <= 9007199254740991),
    CHECK (
      (ciphertext IS NULL AND nonce IS NULL AND provider='' AND model='' AND key_hint='')
      OR
      (ciphertext IS NOT NULL AND OCTET_LENGTH(ciphertext) > 16
       AND nonce IS NOT NULL AND OCTET_LENGTH(nonce)=12 AND provider IN ('OPENAI','DEEPSEEK','DASHSCOPE')
       AND model<>'' AND key_hint<>'')
    )
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;
