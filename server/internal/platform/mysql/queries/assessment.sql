-- name: ListReports :many
SELECT id, payload FROM assessment_reports ORDER BY id;

-- name: InsertReport :exec
INSERT INTO assessment_reports(id, interview_id, owner_id, version, submission_id, attempt_id, status, payload) VALUES (?,?,?,?,?,?,?,?);

