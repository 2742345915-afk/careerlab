-- name: ListInterviews :many
SELECT id, payload FROM interview_sessions ORDER BY id;

-- name: ListGenerationRuns :many
SELECT id, interview_id, payload FROM interview_generation_runs ORDER BY id;

-- name: UpsertInterview :exec
INSERT INTO interview_sessions(id, owner_id, version, status, payload) VALUES (?,?,?,?,?)
ON DUPLICATE KEY UPDATE id=IF(id=VALUES(id),id,NULL), version=VALUES(version), status=VALUES(status), payload=VALUES(payload);

-- name: UpsertGenerationRun :exec
INSERT INTO interview_generation_runs(id, interview_id, owner_id, request_id, status, expires_at, payload) VALUES (?,?,?,?,?,?,?)
ON DUPLICATE KEY UPDATE id=IF(id=VALUES(id),id,NULL), status=VALUES(status), expires_at=VALUES(expires_at), payload=VALUES(payload);

