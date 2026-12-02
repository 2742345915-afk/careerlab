ALTER TABLE knowledge_chunks ADD COLUMN term_count INT NOT NULL DEFAULT 0;
ALTER TABLE knowledge_chunk_terms ADD COLUMN term_frequency INT NOT NULL DEFAULT 1;
CREATE TABLE knowledge_dense_jobs (
 chunk_id VARCHAR(96) NOT NULL,
 profile VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
 state VARCHAR(16) NOT NULL DEFAULT 'READY',
 attempts INT NOT NULL DEFAULT 0,
 available_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 lease_until DATETIME(6) NULL,
 lease_token VARCHAR(96) NULL,
 last_error VARCHAR(64) NOT NULL DEFAULT '',
 PRIMARY KEY(chunk_id,profile),
 INDEX dense_pending(profile,state,available_at),
 INDEX dense_chunk(chunk_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;
UPDATE knowledge_versions SET index_status='BUILDING' WHERE index_status='READY' AND review_status='APPROVED';
INSERT INTO knowledge_index_jobs(version_id,state,attempts,available_at)
 SELECT id,'READY',0,UTC_TIMESTAMP(6) FROM knowledge_versions
 WHERE review_status='APPROVED' AND index_status='BUILDING'
 ON DUPLICATE KEY UPDATE state='READY',attempts=0,available_at=UTC_TIMESTAMP(6),lease_until=NULL,last_error='';
