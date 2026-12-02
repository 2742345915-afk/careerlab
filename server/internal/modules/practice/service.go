package practice

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"strings"

	"careerlab/server/internal/platform/outbox"
)

func validate(in *CreateInput) error {
	in.Title = strings.TrimSpace(in.Title)
	if in.Visibility == "" {
		in.Visibility = "PRIVATE"
	}
	if len([]rune(in.Title)) < 1 || len([]rune(in.Title)) > 200 || in.Capacity < 1 || in.Capacity > 100 || !in.StartsAt.After(now()) || !in.EndsAt.After(in.StartsAt) || in.RegistrationDeadline.After(in.StartsAt) || !in.RegistrationDeadline.After(now()) {
		return fail(400, "INVALID_PRACTICE", "需要主题、1至100席位及有效的未来时间和截止时间")
	}
	if in.Visibility != "PRIVATE" && in.Visibility != "PUBLIC" {
		return fail(400, "INVALID_VISIBILITY", "可见范围必须为PRIVATE或PUBLIC")
	}
	if len([]rune(in.Location)) > 500 || len([]rune(in.ParticipantRole)) > 200 || len(in.MeetingURL) > 2048 {
		return fail(400, "INPUT_TOO_LONG", "地点、角色或链接过长")
	}
	if in.MeetingURL != "" {
		u, err := url.Parse(in.MeetingURL)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
			return fail(400, "INVALID_MEETING_URL", "会议链接须为HTTPS链接")
		}
	}
	return nil
}

func (s *Service) Create(ctx context.Context, actor string, in CreateInput) (json.RawMessage, error) {
	return s.command(ctx, actor, in.RequestID, "create", in, func(tx *sql.Tx) (any, error) {
		if err := validate(&in); err != nil {
			return nil, err
		}
		id := outbox.NewID("practice")
		_, err := tx.ExecContext(ctx, `INSERT INTO practice_sessions(id,organizer_id,request_id,title,starts_at,ends_at,registration_deadline,capacity,visibility,participant_role,location,meeting_url) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`, id, actor, in.RequestID, in.Title, in.StartsAt, in.EndsAt, in.RegistrationDeadline, in.Capacity, in.Visibility, in.ParticipantRole, in.Location, in.MeetingURL)
		if err != nil {
			return nil, err
		}
		return loadSession(ctx, tx, id, false)
	})
}

func owner(session *Session, actor string, version int) error {
	if session.OrganizerID != actor {
		return fail(404, "NOT_FOUND", "场次不存在或无权访问")
	}
	if session.Version != version {
		return fail(409, "VERSION_CONFLICT", "场次已更新，请刷新后重试")
	}
	return nil
}

func (s *Service) Publish(ctx context.Context, actor, id string, in Command) (json.RawMessage, error) {
	return s.command(ctx, actor, in.RequestID, "publish:"+id, in, func(tx *sql.Tx) (any, error) {
		p, err := loadSession(ctx, tx, id, true)
		if err != nil {
			return nil, err
		}
		if err = owner(p, actor, in.ExpectedVersion); err != nil {
			return nil, err
		}
		if p.Status != "DRAFT" || !p.RegistrationDeadline.After(now()) {
			return nil, fail(409, "STATE_CONFLICT", "仅可发布截止时间未到的草稿")
		}
		_, err = tx.ExecContext(ctx, `UPDATE practice_sessions SET status='PUBLISHED',version=version+1 WHERE id=?`, id)
		if err != nil {
			return nil, err
		}
		return loadSession(ctx, tx, id, false)
	})
}

func (s *Service) Register(ctx context.Context, actor, id string, in Command) (json.RawMessage, error) {
	return s.command(ctx, actor, in.RequestID, "register:"+id, in, func(tx *sql.Tx) (any, error) {
		p, err := loadSession(ctx, tx, id, true)
		if err != nil {
			return nil, err
		}
		if p.Visibility != "PUBLIC" && p.OrganizerID != actor {
			return nil, fail(404, "NOT_FOUND", "场次不存在或无权访问")
		}
		if p.Status != "PUBLISHED" || !p.RegistrationDeadline.After(now()) {
			return nil, fail(409, "REGISTRATION_CLOSED", "场次未开放报名或已经截止")
		}
		r, err := scanRegistration(tx.QueryRowContext(ctx, `SELECT `+registrationColumns+` FROM practice_registrations WHERE session_id=? AND user_id=?`, id, actor))
		if err == nil && r.Status != "CANCELLED" {
			return r, nil
		}
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		status := "CONFIRMED"
		if p.ConfirmedCount >= p.Capacity {
			status = "WAITLISTED"
			if !in.AutoPromote {
				return nil, fail(409, "WAITLIST_CONSENT_REQUIRED", "满员；加入候补需同意截止前自动递补及站内通知")
			}
		}
		if _, err = tx.ExecContext(ctx, `UPDATE practice_sessions SET next_queue_order=next_queue_order+1 WHERE id=?`, id); err != nil {
			return nil, err
		}
		var order int64
		if err = tx.QueryRowContext(ctx, `SELECT next_queue_order FROM practice_sessions WHERE id=?`, id).Scan(&order); err != nil {
			return nil, err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO practice_registrations(id,session_id,user_id,status,auto_promote,queue_order) VALUES(?,?,?,?,?,?) ON DUPLICATE KEY UPDATE status=VALUES(status),auto_promote=VALUES(auto_promote),queue_order=VALUES(queue_order),version=version+1,updated_at=UTC_TIMESTAMP(6)`, outbox.NewID("registration"), id, actor, status, in.AutoPromote, order)
		if err != nil {
			return nil, err
		}
		r, err = scanRegistration(tx.QueryRowContext(ctx, `SELECT `+registrationColumns+` FROM practice_registrations WHERE session_id=? AND user_id=?`, id, actor))
		if err != nil {
			return nil, err
		}
		p.Version++
		if _, err = tx.ExecContext(ctx, `UPDATE practice_sessions SET version=? WHERE id=?`, p.Version, id); err != nil {
			return nil, err
		}
		if err = event(ctx, tx, actor, "PRACTICE_"+status, id, p.Version); err != nil {
			return nil, err
		}
		return r, nil
	})
}

func (s *Service) CancelRegistration(ctx context.Context, actor, id string, in Command) (json.RawMessage, error) {
	return s.command(ctx, actor, in.RequestID, "cancel-registration:"+id, in, func(tx *sql.Tx) (any, error) {
		p, err := loadSession(ctx, tx, id, true)
		if err != nil {
			return nil, err
		}
		r, err := scanRegistration(tx.QueryRowContext(ctx, `SELECT `+registrationColumns+` FROM practice_registrations WHERE session_id=? AND user_id=? FOR UPDATE`, id, actor))
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fail(404, "NOT_FOUND", "报名不存在")
		}
		if err != nil {
			return nil, err
		}
		if r.Status == "CANCELLED" {
			return r, nil
		}
		if r.Status == "ATTENDED" || r.Status == "NO_SHOW" {
			return nil, fail(409, "STATE_CONFLICT", "出席记录不能改为取消报名")
		}
		wasConfirmed := r.Status == "CONFIRMED"
		_, err = tx.ExecContext(ctx, `UPDATE practice_registrations SET status='CANCELLED',version=version+1,updated_at=UTC_TIMESTAMP(6) WHERE id=?`, r.ID)
		if err != nil {
			return nil, err
		}
		r, err = scanRegistration(tx.QueryRowContext(ctx, `SELECT `+registrationColumns+` FROM practice_registrations WHERE session_id=? AND user_id=?`, id, actor))
		if err != nil {
			return nil, err
		}
		p.Version++
		if _, err = tx.ExecContext(ctx, `UPDATE practice_sessions SET version=? WHERE id=?`, p.Version, id); err != nil {
			return nil, err
		}
		if err = event(ctx, tx, actor, "PRACTICE_REGISTRATION_CANCELLED", id, p.Version); err != nil {
			return nil, err
		}
		if wasConfirmed && p.Status == "PUBLISHED" && p.RegistrationDeadline.After(now()) {
			if err = promote(ctx, tx, p); err != nil {
				return nil, err
			}
		}
		return r, nil
	})
}

func promote(ctx context.Context, tx *sql.Tx, p *Session) error {
	r, err := scanRegistration(tx.QueryRowContext(ctx, `SELECT `+registrationColumns+` FROM practice_registrations WHERE session_id=? AND status='WAITLISTED' AND auto_promote=true ORDER BY queue_order,id LIMIT 1 FOR UPDATE`, p.ID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE practice_registrations SET status='CONFIRMED',version=version+1,updated_at=now() WHERE id=?`, r.ID); err != nil {
		return err
	}
	return event(ctx, tx, r.UserID, "PRACTICE_PROMOTED", p.ID, p.Version)
}

func (s *Service) Cancel(ctx context.Context, actor, id string, in Command) (json.RawMessage, error) {
	return s.command(ctx, actor, in.RequestID, "cancel:"+id, in, func(tx *sql.Tx) (any, error) {
		p, err := loadSession(ctx, tx, id, true)
		if err != nil {
			return nil, err
		}
		if err = owner(p, actor, in.ExpectedVersion); err != nil {
			return nil, err
		}
		if p.Status == "FINISHED" || p.Status == "CANCELLED" {
			return nil, fail(409, "STATE_CONFLICT", "场次已结束或取消")
		}
		p.Version++
		if _, err = tx.ExecContext(ctx, `UPDATE practice_sessions SET status='CANCELLED',version=? WHERE id=?`, p.Version, id); err != nil {
			return nil, err
		}
		rows, err := tx.QueryContext(ctx, `SELECT user_id FROM practice_registrations WHERE session_id=? AND status IN ('CONFIRMED','WAITLISTED') ORDER BY user_id FOR UPDATE`, id)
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
		if _, err = tx.ExecContext(ctx, `UPDATE practice_registrations SET status='CANCELLED',version=version+1,updated_at=UTC_TIMESTAMP(6) WHERE session_id=? AND status IN ('CONFIRMED','WAITLISTED')`, id); err != nil {
			return nil, err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE practice_shares SET status='REVOKED',version=version+1,revoked_at=UTC_TIMESTAMP(6) WHERE session_id=? AND status='ACTIVE'`, id); err != nil {
			return nil, err
		}
		for _, uid := range users {
			if err = event(ctx, tx, uid, "PRACTICE_CANCELLED", id, p.Version); err != nil {
				return nil, err
			}
		}
		return loadSession(ctx, tx, id, false)
	})
}

// Update requires an explicit second confirmation once anyone registered, and
// notifies them atomically. It never silently reduces capacity below occupancy.
func (s *Service) Update(ctx context.Context, actor, id string, in UpdateInput) (json.RawMessage, error) {
	return s.command(ctx, actor, in.RequestID, "update:"+id, in, func(tx *sql.Tx) (any, error) {
		if err := validate(&in.CreateInput); err != nil {
			return nil, err
		}
		p, err := loadSession(ctx, tx, id, true)
		if err != nil {
			return nil, err
		}
		if err = owner(p, actor, in.ExpectedVersion); err != nil {
			return nil, err
		}
		if p.Status != "DRAFT" && p.Status != "PUBLISHED" {
			return nil, fail(409, "STATE_CONFLICT", "当前状态不可编辑")
		}
		if in.Capacity < p.ConfirmedCount {
			return nil, fail(409, "CAPACITY_OCCUPIED", "容量不能小于当前有效占位数")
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
		if len(users) > 0 && !in.ConfirmAffected {
			return nil, fail(409, "CHANGE_CONFIRMATION_REQUIRED", "已有报名，请确认时间地点等变更并通知参与者")
		}
		if len(users) > 0 && p.Visibility != in.Visibility {
			return nil, fail(409, "VISIBILITY_FROZEN", "已有报名后不可直接修改可见范围")
		}
		if in.Capacity < p.Capacity && len(users) > 0 {
			return nil, fail(409, "CAPACITY_FROZEN", "已有报名后不可缩减容量")
		}
		if len(users) > 0 && !p.RegistrationDeadline.After(now()) && in.RegistrationDeadline.After(now()) {
			return nil, fail(409, "REOPEN_NOT_SUPPORTED", "已截止场次的重新开放流程尚未支持")
		}
		additionalSeats := in.Capacity - p.Capacity
		p.Version++
		_, err = tx.ExecContext(ctx, `UPDATE practice_sessions SET title=?,starts_at=?,ends_at=?,registration_deadline=?,capacity=?,visibility=?,participant_role=?,location=?,meeting_url=?,version=? WHERE id=?`, in.Title, in.StartsAt, in.EndsAt, in.RegistrationDeadline, in.Capacity, in.Visibility, in.ParticipantRole, in.Location, in.MeetingURL, p.Version, id)
		if err != nil {
			return nil, err
		}
		p.Capacity = in.Capacity
		for _, uid := range users {
			if err = event(ctx, tx, uid, "PRACTICE_CHANGED", id, p.Version); err != nil {
				return nil, err
			}
		}
		if p.RegistrationDeadline.After(now()) {
			for seat := 0; seat < additionalSeats; seat++ {
				if err = promote(ctx, tx, p); err != nil {
					return nil, err
				}
			}
		}
		return loadSession(ctx, tx, id, false)
	})
}
