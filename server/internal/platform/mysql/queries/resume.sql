-- name: ListResumeVersions :many
SELECT id, payload FROM resume_versions ORDER BY id;

-- name: UpsertResumeVersion :exec
INSERT INTO resume_versions(id, owner_id, document_id, version, deleted, consent, payload) VALUES (?,?,?,?,?,?,?)
ON DUPLICATE KEY UPDATE id=IF(id=VALUES(id),id,NULL), version=VALUES(version), deleted=VALUES(deleted), consent=VALUES(consent), payload=VALUES(payload);

