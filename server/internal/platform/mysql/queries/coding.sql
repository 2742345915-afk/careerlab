-- name: ListSubmissions :many
SELECT id, payload FROM coding_submissions ORDER BY id;

-- name: ListAttempts :many
SELECT id, submission_id, payload FROM coding_attempts ORDER BY JSON_UNQUOTE(JSON_EXTRACT(payload,'$.createdAt')), id;

-- name: InsertSubmission :exec
INSERT INTO coding_submissions(id, interview_id, owner_id, request_id, code_hash, kind, payload) VALUES (?,?,?,?,?,?,?);

-- name: UpsertAttempt :exec
INSERT INTO coding_attempts(id, submission_id, request_id, status, payload) VALUES (?,?,?,?,?)
ON DUPLICATE KEY UPDATE id=IF(id=VALUES(id),id,NULL), status=VALUES(status), payload=VALUES(payload);

