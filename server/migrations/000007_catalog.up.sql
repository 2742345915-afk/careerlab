CREATE TABLE IF NOT EXISTS catalog_heads (
 kind VARCHAR(20) CHARACTER SET ascii COLLATE ascii_bin PRIMARY KEY,
 active_version_id VARCHAR(96) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NULL,
 revision INT NOT NULL DEFAULT 1
) ENGINE=InnoDB;
INSERT IGNORE INTO catalog_heads(kind) VALUES('TEMPLATE'),('RUBRIC'),('PROBLEM');
CREATE TABLE IF NOT EXISTS catalog_versions (
 id VARCHAR(96) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin PRIMARY KEY,
 kind VARCHAR(20) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
 name VARCHAR(200) NOT NULL,
 state VARCHAR(20) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT 'DRAFT',
 payload JSON NOT NULL,
 content_hash CHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
 validation JSON NOT NULL,
 created_by VARCHAR(96) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL,
 created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 validated_at DATETIME(6) NULL,
 published_at DATETIME(6) NULL,
 KEY catalog_version_kind(kind,created_at)
) ENGINE=InnoDB;
