-- name: ListUsers :many
SELECT id, payload FROM account_users ORDER BY id;

-- name: ListSessions :many
SELECT id, payload FROM account_sessions ORDER BY id;

-- name: UpsertUser :exec
INSERT INTO account_users(id, email, payload) VALUES (?,?,?)
ON DUPLICATE KEY UPDATE id=IF(id=VALUES(id),id,NULL), email=VALUES(email), payload=VALUES(payload);

-- name: UpsertSession :exec
INSERT INTO account_sessions(id, user_id, expires_at, payload) VALUES (?,?,?,?)
ON DUPLICATE KEY UPDATE id=IF(id=VALUES(id),id,NULL), user_id=VALUES(user_id), expires_at=VALUES(expires_at), payload=VALUES(payload);

