-- Private immutable originals. Business bytes are stored in MySQL, never at a
-- public filesystem URL. The mutex row serializes each owner's storage quota.
CREATE TABLE document_file_owners (
    owner_id varchar(96) PRIMARY KEY,
    FOREIGN KEY (owner_id) REFERENCES account_users(id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE document_files (
    id varchar(96) PRIMARY KEY,
    owner_id varchar(96) NOT NULL,
    resume_version_id varchar(96) NOT NULL UNIQUE,
    request_id varchar(128) NULL,
    request_hash char(64) NOT NULL,
    filename varchar(200) NOT NULL,
    media_type varchar(96) NOT NULL,
    sha256 char(64) NOT NULL,
    resume_text_hash char(64) NOT NULL,
    byte_size integer NOT NULL,
    content mediumblob NULL,
    created_at datetime(6) NOT NULL,
    deleted_at datetime(6) NULL,
    FOREIGN KEY (owner_id) REFERENCES account_users(id),
    FOREIGN KEY (resume_version_id, owner_id) REFERENCES resume_versions(id, owner_id),
    UNIQUE(owner_id, request_id),
    INDEX file_owner_state(owner_id, deleted_at),
    CHECK (byte_size >= 0 AND byte_size <= 10485760),
    CHECK (
      (deleted_at IS NULL AND content IS NOT NULL AND byte_size > 0
       AND byte_size = OCTET_LENGTH(content) AND CHAR_LENGTH(sha256) = 64
       AND CHAR_LENGTH(resume_text_hash) = 64 AND request_id IS NOT NULL)
      OR
      (deleted_at IS NOT NULL AND content IS NULL AND byte_size = 0
       AND filename = '' AND media_type = '' AND sha256 = ''
       AND resume_text_hash = '' AND request_id IS NULL AND request_hash = '')
    )
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;
