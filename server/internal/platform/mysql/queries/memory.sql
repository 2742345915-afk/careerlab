-- name: ListTasks :many
SELECT id, payload FROM memory_tasks ORDER BY id;

-- name: UpsertTask :exec
INSERT INTO memory_tasks(id, owner_id, version, payload) VALUES (?,?,?,?)
ON DUPLICATE KEY UPDATE id=IF(id=VALUES(id),id,NULL), version=VALUES(version), payload=VALUES(payload);

