package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	accountmodule "careerlab/server/internal/modules/account"
	codingmodule "careerlab/server/internal/modules/coding"
	mysqlplatform "careerlab/server/internal/platform/mysql"
	coredb "careerlab/server/internal/platform/mysql/sqlc"
	"database/sql"
)

// mysqlStore is a transitional unit-of-work adapter for the existing API.
// Each entity has its own owned SQL table and constraint; it is not a JSON file
// or a single database snapshot row. Legacy Data callbacks still hydrate the
// core tables and take one cross-instance transaction lock row for writes. New modules
// use narrow repositories directly. This is intentionally NOT a scalability
// claim or the final module-by-module repository decomposition.
type mysqlStore struct{ pool *sql.DB }

func openMySQLStore(ctx context.Context, dsn, migrationDSN string, migrate bool) (*mysqlStore, error) {
	pool, err := mysqlplatform.Open(ctx, dsn, migrationDSN, migrate)
	if err != nil {
		return nil, err
	}
	return &mysqlStore{pool: pool}, nil
}
func (s *mysqlStore) View(fn func(Data) error) error {
	return s.ViewContext(context.Background(), fn)
}
func (s *mysqlStore) Update(fn func(*Data) error) error {
	return s.UpdateContext(context.Background(), fn)
}
func (s *mysqlStore) ViewContext(parent context.Context, fn func(Data) error) error {
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	tx, err := s.pool.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	d, err := readCore(ctx, tx, coredb.New(tx))
	if err != nil {
		return err
	}
	if err := readAssessmentState(ctx, tx, &d); err != nil {
		return err
	}
	d.sqlTx = tx
	if err := fn(d); err != nil {
		return err
	}
	return tx.Commit()
}
func (s *mysqlStore) UpdateContext(parent context.Context, fn func(*Data) error) error {
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	tx, err := s.pool.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	q := coredb.New(tx)
	if err := q.LockCoreState(ctx); err != nil {
		return err
	}
	d, err := readCore(ctx, tx, q)
	if err != nil {
		return err
	}
	if err := readAssessmentState(ctx, tx, &d); err != nil {
		return err
	}
	beforeBytes, err := json.Marshal(d)
	if err != nil {
		return err
	}
	before := NewData()
	if err := json.Unmarshal(beforeBytes, &before); err != nil {
		return err
	}
	d.sqlTx = tx
	if err := fn(&d); err != nil {
		return err
	}
	if err := writeCore(ctx, tx, q, before, d); err != nil {
		return err
	}
	if err := writeAssessmentState(ctx, tx, before, d); err != nil {
		return err
	}
	if err := writeAccountDeletions(ctx, tx, before, d); err != nil {
		return err
	}
	return tx.Commit()
}

func readCore(ctx context.Context, tx *sql.Tx, q *coredb.Queries) (Data, error) {
	d := NewData()
	users, err := q.ListUsers(ctx)
	if err != nil {
		return d, err
	}
	for _, row := range users {
		var v userRecord
		if err := json.Unmarshal(row.Payload, &v); err != nil {
			return d, err
		}
		d.Users[row.ID] = v
	}
	sessions, err := q.ListSessions(ctx)
	if err != nil {
		return d, err
	}
	for _, row := range sessions {
		var v Session
		if err := json.Unmarshal(row.Payload, &v); err != nil {
			return d, err
		}
		d.Sessions[row.ID] = v
	}
	recoveryRows, err := tx.QueryContext(ctx, `SELECT user_id, digest, created_at FROM account_recovery_codes`)
	if err != nil {
		return d, err
	}
	for recoveryRows.Next() {
		var userID, digest string
		var createdAt time.Time
		if err := recoveryRows.Scan(&userID, &digest, &createdAt); err != nil {
			recoveryRows.Close()
			return d, err
		}
		d.RecoveryCodes[userID] = accountmodule.RecoveryCode{Digest: digest, CreatedAt: createdAt}
	}
	if err := recoveryRows.Err(); err != nil {
		recoveryRows.Close()
		return d, err
	}
	if err := recoveryRows.Close(); err != nil {
		return d, err
	}
	emailRows, err := tx.QueryContext(ctx, `SELECT user_id, kind, digest, created_at, expires_at FROM account_email_tokens`)
	if err != nil {
		return d, err
	}
	for emailRows.Next() {
		var userID, kind, digest string
		var createdAt, expiresAt time.Time
		if err := emailRows.Scan(&userID, &kind, &digest, &createdAt, &expiresAt); err != nil {
			emailRows.Close()
			return d, err
		}
		d.EmailTokens[userID+"\x00"+kind] = accountmodule.EmailToken{Kind: kind, Digest: digest, CreatedAt: createdAt, ExpiresAt: expiresAt}
	}
	if err := emailRows.Err(); err != nil {
		emailRows.Close()
		return d, err
	}
	if err := emailRows.Close(); err != nil {
		return d, err
	}
	resumes, err := q.ListResumeVersions(ctx)
	if err != nil {
		return d, err
	}
	for _, row := range resumes {
		var v Resume
		if err := json.Unmarshal(row.Payload, &v); err != nil {
			return d, err
		}
		d.Resumes[row.ID] = &v
	}
	jobs, err := q.ListJobVersions(ctx)
	if err != nil {
		return d, err
	}
	for _, row := range jobs {
		var v Job
		if err := json.Unmarshal(row.Payload, &v); err != nil {
			return d, err
		}
		d.Jobs[row.ID] = &v
	}
	interviews, err := q.ListInterviews(ctx)
	if err != nil {
		return d, err
	}
	for _, row := range interviews {
		var v Interview
		if err := json.Unmarshal(row.Payload, &v); err != nil {
			return d, err
		}
		v.Runs = map[string]*Run{}
		d.Interviews[row.ID] = &v
	}
	runs, err := q.ListGenerationRuns(ctx)
	if err != nil {
		return d, err
	}
	for _, row := range runs {
		var v Run
		if err := json.Unmarshal(row.Payload, &v); err != nil {
			return d, err
		}
		i := d.Interviews[row.InterviewID]
		if i == nil {
			return d, errors.New("orphan generation run")
		}
		i.Runs[row.ID] = &v
	}
	submissions, err := q.ListSubmissions(ctx)
	if err != nil {
		return d, err
	}
	for _, row := range submissions {
		var v Submission
		if err := json.Unmarshal(row.Payload, &v); err != nil {
			return d, err
		}
		v.Attempts = []Attempt{}
		d.Submissions[row.ID] = &v
	}
	attempts, err := q.ListAttempts(ctx)
	if err != nil {
		return d, err
	}
	for _, row := range attempts {
		var v Attempt
		if err := json.Unmarshal(row.Payload, &v); err != nil {
			return d, err
		}
		sub := d.Submissions[row.SubmissionID]
		if sub == nil {
			return d, errors.New("orphan execution attempt")
		}
		sub.Attempts = append(sub.Attempts, v)
	}
	reports, err := q.ListReports(ctx)
	if err != nil {
		return d, err
	}
	for _, row := range reports {
		var v Report
		if err := json.Unmarshal(row.Payload, &v); err != nil {
			return d, err
		}
		d.Reports[row.ID] = &v
	}
	tasks, err := q.ListTasks(ctx)
	if err != nil {
		return d, err
	}
	for _, row := range tasks {
		var v Task
		if err := json.Unmarshal(row.Payload, &v); err != nil {
			return d, err
		}
		d.Tasks[row.ID] = &v
	}
	return d, nil
}

func payload(v any) ([]byte, error) { return json.Marshal(v) }
func equalJSON(a, b any) bool {
	x, err := json.Marshal(a)
	if err != nil {
		return false
	}
	y, err := json.Marshal(b)
	return err == nil && bytes.Equal(x, y)
}
func timestamp(t time.Time) time.Time            { return t.UTC() }
func optionalText(v string) sql.NullString       { return sql.NullString{String: v, Valid: v != ""} }
func interviewPayload(i *Interview) Interview    { copy := *i; copy.Runs = nil; return copy }
func submissionPayload(s *Submission) Submission { copy := *s; copy.Attempts = nil; return copy }

func writeCore(ctx context.Context, tx *sql.Tx, q *coredb.Queries, before, after Data) error {
	// Immutable history is not silently deleted by an incomplete callback. Sources
	// are tombstoned by the resume application service; session/task deletion is explicit.
	if len(after.Users) < len(before.Users) || len(after.Resumes) < len(before.Resumes) || len(after.Jobs) < len(before.Jobs) || len(after.Interviews) < len(before.Interviews) || len(after.Submissions) < len(before.Submissions) || len(after.Reports) < len(before.Reports) {
		return errors.New("unsupported hard deletion of core history")
	}
	for key, v := range after.Users {
		if old, ok := before.Users[key]; ok && equalJSON(old, v) {
			continue
		}
		b, err := payload(v)
		if err != nil {
			return err
		}
		if err := q.UpsertUser(ctx, coredb.UpsertUserParams{ID: key, Email: v.Email, Payload: b}); err != nil {
			return err
		}
	}
	for key := range before.Sessions {
		if _, ok := after.Sessions[key]; !ok {
			if _, err := tx.ExecContext(ctx, `DELETE FROM account_sessions WHERE id=?`, key); err != nil {
				return err
			}
		}
	}
	for key, v := range after.Sessions {
		if old, ok := before.Sessions[key]; ok && equalJSON(old, v) {
			continue
		}
		b, err := payload(v)
		if err != nil {
			return err
		}
		if err := q.UpsertSession(ctx, coredb.UpsertSessionParams{ID: key, UserID: v.UserID, ExpiresAt: timestamp(v.ExpiresAt), Payload: b}); err != nil {
			return err
		}
	}
	for key := range before.RecoveryCodes {
		if _, ok := after.RecoveryCodes[key]; !ok {
			if _, err := tx.ExecContext(ctx, `DELETE FROM account_recovery_codes WHERE user_id=?`, key); err != nil {
				return err
			}
		}
	}
	for key, v := range after.RecoveryCodes {
		if old, ok := before.RecoveryCodes[key]; ok && equalJSON(old, v) {
			continue
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO account_recovery_codes(user_id,digest,created_at) VALUES (?,?,?) ON DUPLICATE KEY UPDATE digest=VALUES(digest),created_at=VALUES(created_at)`, key, v.Digest, timestamp(v.CreatedAt)); err != nil {
			return err
		}
	}
	for key := range before.EmailTokens {
		if _, ok := after.EmailTokens[key]; !ok {
			parts := strings.SplitN(key, "\x00", 2)
			if len(parts) == 2 {
				if _, err := tx.ExecContext(ctx, `DELETE FROM account_email_tokens WHERE user_id=? AND kind=?`, parts[0], parts[1]); err != nil {
					return err
				}
			}
		}
	}
	for key, v := range after.EmailTokens {
		if old, ok := before.EmailTokens[key]; ok && equalJSON(old, v) {
			continue
		}
		parts := strings.SplitN(key, "\x00", 2)
		if len(parts) != 2 {
			return errors.New("invalid email token key")
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO account_email_tokens(user_id,kind,digest,created_at,expires_at) VALUES (?,?,?,?,?) ON DUPLICATE KEY UPDATE digest=VALUES(digest),created_at=VALUES(created_at),expires_at=VALUES(expires_at)`, parts[0], parts[1], v.Digest, timestamp(v.CreatedAt), timestamp(v.ExpiresAt)); err != nil {
			return err
		}
	}
	for key, v := range after.Resumes {
		if old := before.Resumes[key]; old != nil && equalJSON(old, v) {
			continue
		}
		b, err := payload(v)
		if err != nil {
			return err
		}
		if err := q.UpsertResumeVersion(ctx, coredb.UpsertResumeVersionParams{ID: key, OwnerID: v.OwnerID, DocumentID: v.DocumentID, Version: int32(v.Version), Deleted: v.Deleted, Consent: v.Consent, Payload: b}); err != nil {
			return err
		}
	}
	for key, v := range after.Jobs {
		if old := before.Jobs[key]; old != nil && equalJSON(old, v) {
			continue
		}
		b, err := payload(v)
		if err != nil {
			return err
		}
		if err := q.UpsertJobVersion(ctx, coredb.UpsertJobVersionParams{ID: key, OwnerID: v.OwnerID, Version: int32(v.Version), Payload: b}); err != nil {
			return err
		}
	}
	for key, v := range after.Interviews {
		p := interviewPayload(v)
		if old := before.Interviews[key]; old != nil && equalJSON(interviewPayload(old), p) {
			continue
		}
		b, err := payload(p)
		if err != nil {
			return err
		}
		if err := q.UpsertInterview(ctx, coredb.UpsertInterviewParams{ID: key, OwnerID: v.OwnerID, Version: int32(v.Version), Status: v.Status, Payload: b}); err != nil {
			return err
		}
	}
	// End old runs before inserting/restarting a new active one so the partial
	// unique indexes remain valid regardless of map iteration order.
	type runChange struct {
		interview *Interview
		run       *Run
	}
	changes := []runChange{}
	for key, i := range after.Interviews {
		for rid, run := range i.Runs {
			if old := before.Interviews[key]; old != nil && old.Runs[rid] != nil && equalJSON(old.Runs[rid], run) {
				continue
			}
			changes = append(changes, runChange{i, run})
		}
	}
	active := func(run *Run) bool { return run.Status == "CREATED" || run.Status == "RUNNING" }
	sort.Slice(changes, func(i, j int) bool {
		if active(changes[i].run) != active(changes[j].run) {
			return !active(changes[i].run)
		}
		return changes[i].run.ID < changes[j].run.ID
	})
	for _, change := range changes {
		i, v := change.interview, change.run
		b, err := payload(v)
		if err != nil {
			return err
		}
		if err := q.UpsertGenerationRun(ctx, coredb.UpsertGenerationRunParams{ID: v.ID, InterviewID: i.ID, OwnerID: i.OwnerID, RequestID: v.RequestID, Status: v.Status, ExpiresAt: timestamp(v.ExpiresAt), Payload: b}); err != nil {
			return err
		}
	}
	for key, v := range after.Submissions {
		p := submissionPayload(v)
		if old := before.Submissions[key]; old != nil {
			if !equalJSON(submissionPayload(old), p) {
				if !permittedSubmissionDeletion(after, submissionPayload(old), p) {
					return errors.New("submission snapshot is immutable")
				}
				b, err := payload(p)
				if err != nil {
					return err
				}
				if _, err = tx.ExecContext(ctx, `UPDATE coding_submissions SET payload=? WHERE id=?`, b, key); err != nil {
					return err
				}
			}
		} else {
			b, err := payload(p)
			if err != nil {
				return err
			}
			if err := q.InsertSubmission(ctx, coredb.InsertSubmissionParams{ID: key, InterviewID: v.InterviewID, OwnerID: v.OwnerID, RequestID: v.RequestID, CodeHash: v.Hash, Kind: v.Kind, Payload: b}); err != nil {
				return err
			}
		}
		oldAttempts := map[string]Attempt{}
		if old := before.Submissions[key]; old != nil {
			for _, a := range old.Attempts {
				oldAttempts[a.ID] = a
			}
		}
		for _, a := range v.Attempts {
			if old, ok := oldAttempts[a.ID]; ok && equalJSON(old, a) {
				continue
			}
			b, err := payload(a)
			if err != nil {
				return err
			}
			if err := q.UpsertAttempt(ctx, coredb.UpsertAttemptParams{ID: a.ID, SubmissionID: key, RequestID: a.RequestID, Status: a.Status, Payload: b}); err != nil {
				return err
			}
			if a.Status == "QUEUED" {
				if err := codingmodule.EnqueueTx(ctx, tx, a.ID); err != nil {
					return err
				}
			}
		}
	}
	for key, v := range after.Reports {
		if old := before.Reports[key]; old != nil {
			if !equalJSON(old, v) {
				if !permittedReportRedaction(old, v) && !permittedReportDeletion(after, old, v) {
					return errors.New("report revision is immutable; create a new version")
				}
				b, err := payload(v)
				if err != nil {
					return err
				}
				if _, err = tx.ExecContext(ctx, `UPDATE assessment_reports SET status=?,payload=? WHERE id=?`, v.Status, b, v.ID); err != nil {
					return err
				}
			}
			continue
		}
		b, err := payload(v)
		if err != nil {
			return err
		}
		if err := q.InsertReport(ctx, coredb.InsertReportParams{ID: key, InterviewID: v.InterviewID, OwnerID: v.OwnerID, Version: int32(v.Version), SubmissionID: optionalText(v.SelectedSubmissionID), AttemptID: optionalText(v.SelectedAttemptID), Status: v.Status, Payload: b}); err != nil {
			return err
		}
	}
	for key := range before.Tasks {
		if _, ok := after.Tasks[key]; !ok {
			if _, err := tx.ExecContext(ctx, `DELETE FROM memory_tasks WHERE id=?`, key); err != nil {
				return err
			}
		}
	}
	for key, v := range after.Tasks {
		if old := before.Tasks[key]; old != nil && equalJSON(old, v) {
			continue
		}
		b, err := payload(v)
		if err != nil {
			return err
		}
		if err := q.UpsertTask(ctx, coredb.UpsertTaskParams{ID: key, OwnerID: v.OwnerID, Version: int32(v.Version), Payload: b}); err != nil {
			return fmt.Errorf("save task: %w", err)
		}
	}
	return writeSourceInvalidations(ctx, tx, before, after)
}
