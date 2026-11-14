package practice

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"careerlab/server/internal/modules/memory"
	"careerlab/server/internal/platform/outbox"
)

type ReopenInput struct {
	Command
	RegistrationDeadline time.Time `json:"registrationDeadline"`
	ConfirmAffected      bool      `json:"confirmAffected"`
}
type AttendanceInput struct {
	Command
	UserID string `json:"userId"`
	Status string `json:"status"`
}
type FeedbackInput struct {
	Command
	CandidateID string `json:"candidateId"`
	Strengths   string `json:"strengths"`
	Suggestions string `json:"suggestions"`
	NextFocus   string `json:"nextFocus"`
}
type Feedback struct {
	ID          string     `json:"id"`
	SessionID   string     `json:"sessionId"`
	AuthorID    string     `json:"authorId"`
	CandidateID string     `json:"candidateId"`
	Strengths   string     `json:"strengths"`
	Suggestions string     `json:"suggestions"`
	NextFocus   string     `json:"nextFocus"`
	Status      string     `json:"status"`
	Version     int        `json:"version"`
	CreatedAt   time.Time  `json:"createdAt"`
	UpdatedAt   time.Time  `json:"updatedAt"`
	SubmittedAt *time.Time `json:"submittedAt"`
	WithdrawnAt *time.Time `json:"withdrawnAt"`
}

func (s *Service) Reopen(ctx context.Context, actor, id string, in ReopenInput) (json.RawMessage, error) {
	return s.command(ctx, actor, in.RequestID, "reopen:"+id, in, func(tx *sql.Tx) (any, error) {
		p, err := loadSession(ctx, tx, id, true)
		if err != nil {
			return nil, err
		}
		if err = owner(p, actor, in.ExpectedVersion); err != nil {
			return nil, err
		}
		if !in.ConfirmAffected {
			return nil, fail(409, "CHANGE_CONFIRMATION_REQUIRED", "重新开放报名需明确确认并通知参与者")
		}
		if p.Status != "PUBLISHED" || p.RegistrationDeadline.After(now()) || !p.StartsAt.After(now()) || !in.RegistrationDeadline.After(now()) || in.RegistrationDeadline.After(p.StartsAt) {
			return nil, fail(409, "REOPEN_NOT_ALLOWED", "仅可在开始前重新开放已截止场次，截止时间不得晚于开始")
		}
		p.Version++
		p.RegistrationDeadline = in.RegistrationDeadline
		if _, err = tx.ExecContext(ctx, `UPDATE practice_sessions SET registration_deadline=?,version=? WHERE id=?`, in.RegistrationDeadline, p.Version, id); err != nil {
			return nil, err
		}
		rows, err := tx.QueryContext(ctx, `SELECT user_id FROM practice_registrations WHERE session_id=? AND status IN ('CONFIRMED','WAITLISTED') ORDER BY user_id`, id)
		if err != nil {
			return nil, err
		}
		users := []string{}
		for rows.Next() {
			var uid string
			if err = rows.Scan(&uid); err != nil {
				rows.Close()
				return nil, err
			}
			users = append(users, uid)
		}
		rows.Close()
		if err = rows.Err(); err != nil {
			return nil, err
		}
		for _, uid := range users {
			if err = event(ctx, tx, uid, "PRACTICE_REOPENED", id, p.Version); err != nil {
				return nil, err
			}
		}
		for count := p.ConfirmedCount; count < p.Capacity; count++ {
			if err = promote(ctx, tx, p); err != nil {
				return nil, err
			}
		}
		return loadSession(ctx, tx, id, false)
	})
}

func (s *Service) Attendance(ctx context.Context, actor, id string, in AttendanceInput) (json.RawMessage, error) {
	return s.command(ctx, actor, in.RequestID, "attendance:"+id, in, func(tx *sql.Tx) (any, error) {
		p, err := loadSession(ctx, tx, id, true)
		if err != nil {
			return nil, err
		}
		if err = owner(p, actor, in.ExpectedVersion); err != nil {
			return nil, err
		}
		if p.Status == "CANCELLED" || p.Status == "DRAFT" || now().Before(p.StartsAt) {
			return nil, fail(409, "ATTENDANCE_NOT_OPEN", "场次开始后才可登记出席")
		}
		if in.Status != "ATTENDED" && in.Status != "NO_SHOW" {
			return nil, fail(400, "INVALID_ATTENDANCE", "出席状态须为ATTENDED或NO_SHOW")
		}
		r, err := scanRegistration(tx.QueryRowContext(ctx, `SELECT `+registrationColumns+` FROM practice_registrations WHERE session_id=? AND user_id=? FOR UPDATE`, id, in.UserID))
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fail(404, "NOT_FOUND", "报名不存在")
		}
		if err != nil {
			return nil, err
		}
		if r.Status != "CONFIRMED" && r.Status != "ATTENDED" && r.Status != "NO_SHOW" {
			return nil, fail(409, "INVALID_ATTENDANCE", "仅已确认参与者可登记出席")
		}
		if _, err = tx.ExecContext(ctx, `UPDATE practice_registrations SET status=?,version=version+1,updated_at=UTC_TIMESTAMP(6),attendance_recorded_by=?,attendance_recorded_at=UTC_TIMESTAMP(6) WHERE id=?`, in.Status, actor, r.ID); err != nil {
			return nil, err
		}
		p.Version++
		if _, err = tx.ExecContext(ctx, `UPDATE practice_sessions SET version=? WHERE id=?`, p.Version, id); err != nil {
			return nil, err
		}
		if err = event(ctx, tx, in.UserID, "PRACTICE_ATTENDANCE_RECORDED", id, p.Version); err != nil {
			return nil, err
		}
		return scanRegistration(tx.QueryRowContext(ctx, `SELECT `+registrationColumns+` FROM practice_registrations WHERE id=?`, r.ID))
	})
}

func (s *Service) Finish(ctx context.Context, actor, id string, in Command) (json.RawMessage, error) {
	return s.command(ctx, actor, in.RequestID, "finish:"+id, in, func(tx *sql.Tx) (any, error) {
		p, err := loadSession(ctx, tx, id, true)
		if err != nil {
			return nil, err
		}
		if err = owner(p, actor, in.ExpectedVersion); err != nil {
			return nil, err
		}
		if p.Status != "PUBLISHED" && p.Status != "IN_PROGRESS" || now().Before(p.StartsAt) {
			return nil, fail(409, "STATE_CONFLICT", "当前场次不可结束")
		}
		p.Version++
		if _, err = tx.ExecContext(ctx, `UPDATE practice_sessions SET status='FINISHED',version=? WHERE id=?`, p.Version, id); err != nil {
			return nil, err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE practice_shares SET status='REVOKED',version=version+1,revoked_at=UTC_TIMESTAMP(6) WHERE session_id=? AND status='ACTIVE'`, id); err != nil {
			return nil, err
		}
		return loadSession(ctx, tx, id, false)
	})
}

const feedbackColumns = `id,session_id,author_id,candidate_id,strengths,suggestions,next_focus,status,version,created_at,updated_at,submitted_at,withdrawn_at`

func scanFeedback(row scanner) (*Feedback, error) {
	f := new(Feedback)
	err := row.Scan(&f.ID, &f.SessionID, &f.AuthorID, &f.CandidateID, &f.Strengths, &f.Suggestions, &f.NextFocus, &f.Status, &f.Version, &f.CreatedAt, &f.UpdatedAt, &f.SubmittedAt, &f.WithdrawnAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fail(404, "NOT_FOUND", "反馈不存在或无权访问")
	}
	return f, err
}
func validateFeedback(in FeedbackInput) error {
	if len([]rune(in.Strengths)) > 2000 || len([]rune(in.Suggestions)) > 2000 || len([]rune(in.NextFocus)) > 2000 {
		return fail(400, "FEEDBACK_TOO_LONG", "每项反馈最多2000字符")
	}
	return nil
}

func (s *Service) SaveFeedback(ctx context.Context, actor, id string, in FeedbackInput) (json.RawMessage, error) {
	return s.command(ctx, actor, in.RequestID, "save-feedback:"+id, in, func(tx *sql.Tx) (any, error) {
		if err := validateFeedback(in); err != nil {
			return nil, err
		}
		p, err := loadSession(ctx, tx, id, true)
		if err != nil {
			return nil, err
		}
		if p.Status == "CANCELLED" || p.Status == "DRAFT" || now().Before(p.StartsAt) {
			return nil, fail(409, "FEEDBACK_NOT_OPEN", "场次开始后可提交参与反馈")
		}
		if actor == in.CandidateID {
			return nil, fail(400, "SELF_FEEDBACK", "共练反馈需选择另一位参与者")
		}
		for _, uid := range []string{actor, in.CandidateID} {
			var status string
			if err = tx.QueryRowContext(ctx, `SELECT status FROM practice_registrations WHERE session_id=? AND user_id=?`, id, uid).Scan(&status); err != nil || status != "CONFIRMED" && status != "ATTENDED" {
				return nil, fail(403, "PARTICIPATION_REQUIRED", "作者与候选人均须为已确认或出席的参与者")
			}
		}
		f, err := scanFeedback(tx.QueryRowContext(ctx, `SELECT `+feedbackColumns+` FROM practice_feedback WHERE session_id=? AND author_id=? AND candidate_id=? FOR UPDATE`, id, actor, in.CandidateID))
		var missing *Error
		if errors.As(err, &missing) && missing.Code == "NOT_FOUND" {
			if in.ExpectedVersion != 0 {
				return nil, fail(409, "VERSION_CONFLICT", "新反馈的expectedVersion必须为0")
			}
			newID := newID("feedback")
			_, err = tx.ExecContext(ctx, `INSERT INTO practice_feedback(id,session_id,author_id,candidate_id,strengths,suggestions,next_focus) VALUES(?,?,?,?,?,?,?)`, newID, id, actor, in.CandidateID, in.Strengths, in.Suggestions, in.NextFocus)
			if err != nil {
				return nil, err
			}
			return scanFeedback(tx.QueryRowContext(ctx, `SELECT `+feedbackColumns+` FROM practice_feedback WHERE id=?`, newID))
		}
		if err != nil {
			return nil, err
		}
		if f.Version != in.ExpectedVersion {
			return nil, fail(409, "VERSION_CONFLICT", "反馈已更新，请刷新后重试")
		}
		if f.Status != "DRAFT" {
			return nil, fail(409, "FEEDBACK_FROZEN", "已提交或撤回的反馈不可改写")
		}
		if _, err = tx.ExecContext(ctx, `UPDATE practice_feedback SET strengths=?,suggestions=?,next_focus=?,version=version+1,updated_at=UTC_TIMESTAMP(6) WHERE id=?`, in.Strengths, in.Suggestions, in.NextFocus, f.ID); err != nil {
			return nil, err
		}
		return scanFeedback(tx.QueryRowContext(ctx, `SELECT `+feedbackColumns+` FROM practice_feedback WHERE id=?`, f.ID))
	})
}

func (s *Service) FeedbackCommand(ctx context.Context, actor, id, feedbackID, action string, in Command) (json.RawMessage, error) {
	return s.command(ctx, actor, in.RequestID, "feedback-"+action+":"+id+":"+feedbackID, in, func(tx *sql.Tx) (any, error) {
		p, err := loadSession(ctx, tx, id, true)
		if err != nil {
			return nil, err
		}
		f, err := scanFeedback(tx.QueryRowContext(ctx, `SELECT `+feedbackColumns+` FROM practice_feedback WHERE id=? AND session_id=? FOR UPDATE`, feedbackID, id))
		if err != nil {
			return nil, err
		}
		if f.AuthorID != actor {
			return nil, fail(404, "NOT_FOUND", "反馈不存在或无权访问")
		}
		if f.Version != in.ExpectedVersion {
			return nil, fail(409, "VERSION_CONFLICT", "反馈已更新，请刷新后重试")
		}
		switch action {
		case "submit":
			if p.Status == "CANCELLED" || f.Status != "DRAFT" || strings.TrimSpace(f.Strengths+f.Suggestions+f.NextFocus) == "" {
				return nil, fail(409, "FEEDBACK_NOT_SUBMITTABLE", "需要有效草稿且场次未取消")
			}
			_, err = tx.ExecContext(ctx, `UPDATE practice_feedback SET status='SUBMITTED',version=version+1,submitted_at=UTC_TIMESTAMP(6),updated_at=UTC_TIMESTAMP(6) WHERE id=?`, f.ID)
			if err == nil {
				err = event(ctx, tx, f.CandidateID, "PRACTICE_FEEDBACK_SUBMITTED", id, p.Version)
			}
		case "withdraw":
			if f.Status != "SUBMITTED" && f.Status != "DRAFT" {
				return nil, fail(409, "STATE_CONFLICT", "反馈已撤回")
			}
			_, err = tx.ExecContext(ctx, `UPDATE practice_feedback SET status='WITHDRAWN',strengths='',suggestions='',next_focus='',version=version+1,withdrawn_at=UTC_TIMESTAMP(6),updated_at=UTC_TIMESTAMP(6) WHERE id=?`, f.ID)
			if err == nil {
				_, err = tx.ExecContext(ctx, `UPDATE practice_requests SET response=JSON_OBJECT('id',?,'status','WITHDRAWN') WHERE actor_id=? AND JSON_UNQUOTE(JSON_EXTRACT(response,'$.id'))=?`, f.ID, actor, f.ID)
			}
			if err == nil {
				err = memory.InvalidateSourceTx(ctx, tx, f.AuthorID, "PRACTICE_FEEDBACK", f.ID)
			}
			if err == nil {
				err = memory.InvalidateSourceTx(ctx, tx, f.CandidateID, "PRACTICE_FEEDBACK", f.ID)
			}
		default:
			return nil, fail(400, "INVALID_ACTION", "反馈操作无效")
		}
		if err != nil {
			return nil, err
		}
		return scanFeedback(tx.QueryRowContext(ctx, `SELECT `+feedbackColumns+` FROM practice_feedback WHERE id=?`, f.ID))
	})
}

func (s *Service) Feedbacks(ctx context.Context, actor, id string) ([]Feedback, error) {
	// Organizer authority is deliberately absent: only author and recipient
	// can see submitted feedback; drafts remain exclusively with the author.
	rows, err := s.Pool.QueryContext(ctx, `SELECT `+feedbackColumns+` FROM practice_feedback WHERE session_id=? AND (author_id=? OR candidate_id=? AND status='SUBMITTED') ORDER BY created_at DESC LIMIT 100`, id, actor, actor)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Feedback{}
	for rows.Next() {
		f, err := scanFeedback(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *f)
	}
	return items, rows.Err()
}

func (s *Service) Feedback(ctx context.Context, actor, feedbackID string) (*Feedback, error) {
	return scanFeedback(s.Pool.QueryRowContext(ctx, `SELECT `+feedbackColumns+` FROM practice_feedback WHERE id=? AND (author_id=? OR candidate_id=? AND status='SUBMITTED')`, feedbackID, actor, actor))
}

// ValidateFeedbackSource exposes only the narrow authorization/version check
// needed by private Memory. Organizer status does not grant this capability.
func (s *Service) ValidateFeedbackSource(ctx context.Context, userID, feedbackID string, version int) error {
	f, err := s.Feedback(ctx, userID, feedbackID)
	if err != nil {
		return err
	}
	if f.Status != "SUBMITTED" || f.Version != version {
		return fail(403, "SOURCE_REVOKED", "反馈已撤回或版本已改变")
	}
	return nil
}

// ValidateFeedbackSourceTx holds the exact submitted feedback version until
// its private derivative commits. Withdrawal locks this same row before
// invalidating both parties' derived memory on that transaction.
func (s *Service) ValidateFeedbackSourceTx(ctx context.Context, tx *sql.Tx, userID, feedbackID string, version int) error {
	f, err := scanFeedback(tx.QueryRowContext(ctx, `SELECT `+feedbackColumns+` FROM practice_feedback WHERE id=? AND (author_id=? OR candidate_id=? AND status='SUBMITTED') FOR SHARE`, feedbackID, userID, userID))
	if err != nil {
		return err
	}
	if f.Status != "SUBMITTED" || f.Version != version {
		return fail(403, "SOURCE_REVOKED", "反馈已撤回或版本已改变")
	}
	return nil
}

// Participants exposes only the collaboration roster, never email or a credit
// score. The organizer can manage registrations; confirmed participants can
// choose another confirmed/attended candidate for private feedback.
func (s *Service) Participants(ctx context.Context, actor, id string) ([]Registration, error) {
	tx, err := s.Pool.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	p, err := loadSession(ctx, tx, id, false)
	if err != nil {
		return nil, err
	}
	organizer := p.OrganizerID == actor
	if !organizer {
		var status string
		if err = tx.QueryRowContext(ctx, `SELECT status FROM practice_registrations WHERE session_id=? AND user_id=?`, id, actor).Scan(&status); err != nil || status != "CONFIRMED" && status != "ATTENDED" {
			return nil, fail(403, "PARTICIPATION_REQUIRED", "仅组织者或有效参与者可查看共练名单")
		}
	}
	query := `SELECT ` + registrationColumns + ` FROM practice_registrations WHERE session_id=?`
	if !organizer {
		query += ` AND status IN ('CONFIRMED','ATTENDED')`
	}
	query += ` ORDER BY queue_order,id LIMIT 200`
	rows, err := tx.QueryContext(ctx, query, id)
	if err != nil {
		return nil, err
	}
	items := []Registration{}
	for rows.Next() {
		v, err := scanRegistration(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		items = append(items, *v)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return items, nil
}

func newID(prefix string) string { return outbox.NewID(prefix) }
