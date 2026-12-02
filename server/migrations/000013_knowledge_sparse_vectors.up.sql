ALTER TABLE knowledge_chunks
  ADD COLUMN vector_norm DOUBLE NOT NULL DEFAULT 0;

CREATE TABLE knowledge_chunk_terms (
  chunk_id varchar(96) NOT NULL,
  term_hash char(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
  weight DOUBLE NOT NULL,
  PRIMARY KEY(chunk_id,term_hash),
  INDEX knowledge_term_candidates(term_hash,chunk_id),
  FOREIGN KEY(chunk_id) REFERENCES knowledge_chunks(id) ON DELETE CASCADE,
  CHECK(weight>0)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

UPDATE knowledge_versions SET index_status='BUILDING' WHERE index_status='READY' AND review_status='APPROVED';
INSERT INTO knowledge_index_jobs(version_id,state,attempts,available_at)
  SELECT id,'READY',0,UTC_TIMESTAMP(6)
  FROM knowledge_versions
  WHERE review_status='APPROVED' AND index_status='BUILDING'
  ON DUPLICATE KEY UPDATE state='READY',attempts=0,available_at=UTC_TIMESTAMP(6),lease_until=NULL,last_error='';
