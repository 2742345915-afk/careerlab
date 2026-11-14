-- name: ListJobVersions :many
SELECT id, payload FROM job_versions ORDER BY id;

-- name: UpsertJobVersion :exec
INSERT INTO job_versions(id, owner_id, version, payload) VALUES (?,?,?,?)
ON DUPLICATE KEY UPDATE id=IF(id=VALUES(id),id,NULL), version=VALUES(version), payload=VALUES(payload);

