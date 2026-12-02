package practice

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"careerlab/server/internal/modules/account"
	"careerlab/server/internal/platform/outbox"
	"careerlab/server/internal/platform/telemetry"
)

type Service struct {
	Pool    *sql.DB
	Sources SourceAccess
}
type scanner interface{ Scan(...any) error }

const sessionColumns = `s.id,s.organizer_id,s.title,s.starts_at,s.ends_at,s.registration_deadline,s.capacity,s.visibility,s.participant_role,s.location,s.meeting_url,s.status,s.version,s.created_at,(SELECT count(*) FROM practice_registrations r WHERE r.session_id=s.id AND r.status IN ('CONFIRMED','ATTENDED'))`
const registrationColumns = `id,session_id,user_id,status,queue_order,auto_promote,version,created_at,updated_at`

func scanSession(row scanner) (*Session, error) {
	s := new(Session)
	err := row.Scan(&s.ID, &s.OrganizerID, &s.Title, &s.StartsAt, &s.EndsAt, &s.RegistrationDeadline, &s.Capacity, &s.Visibility, &s.ParticipantRole, &s.Location, &s.MeetingURL, &s.Status, &s.Version, &s.CreatedAt, &s.ConfirmedCount)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fail(404, "NOT_FOUND", "场次不存在或无权访问")
	}
	return s, err
}
func scanRegistration(row scanner) (*Registration, error) {
	r := new(Registration)
	err := row.Scan(&r.ID, &r.SessionID, &r.UserID, &r.Status, &r.QueueOrder, &r.AutoPromote, &r.Version, &r.CreatedAt, &r.UpdatedAt)
	return r, err
}

func loadSession(ctx context.Context, tx *sql.Tx, id string, lock bool) (*Session, error) {
	suffix := ""
	if lock {
		suffix = " FOR UPDATE"
	}
	result, err := scanSession(tx.QueryRowContext(ctx, `SELECT `+sessionColumns+` FROM practice_sessions s WHERE s.id=?`+suffix, id))
	// A SELECT waiting for FOR UPDATE may have an older statement snapshot.
	// Count seats in a fresh statement only after acquiring the session lock.
	if err == nil && lock {
		err = tx.QueryRowContext(ctx, `SELECT count(*) FROM practice_registrations WHERE session_id=? AND status IN ('CONFIRMED','ATTENDED')`, id).Scan(&result.ConfirmedCount)
	}
	return result, err
}

func (s *Service) Get(ctx context.Context, actor, id string) (*Session, error) {
	tx, err := s.Pool.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	result, err := loadSession(ctx, tx, id, false)
	if err != nil {
		return nil, err
	}
	r, regErr := scanRegistration(tx.QueryRowContext(ctx, `SELECT `+registrationColumns+` FROM practice_registrations WHERE session_id=? AND user_id=?`, id, actor))
	if regErr == nil {
		result.Registration = r
	} else if !errors.Is(regErr, sql.ErrNoRows) {
		return nil, regErr
	}
	if result.OrganizerID != actor && (result.Visibility != "PUBLIC" || result.Status == "DRAFT") && result.Registration == nil {
		return nil, fail(404, "NOT_FOUND", "场次不存在或无权访问")
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return result, nil
}

func (s *Service) ListPage(ctx context.Context, actor string, cursor *sessionCursor, limit int) ([]Session, bool, error) {
	query := `SELECT ` + sessionColumns + ` FROM practice_sessions s WHERE (s.organizer_id=? OR (s.visibility='PUBLIC' AND s.status<>'DRAFT') OR EXISTS(SELECT 1 FROM practice_registrations r WHERE r.session_id=s.id AND r.user_id=?))`
	args := []any{actor, actor}
	if cursor != nil {
		query += ` AND (s.starts_at<? OR (s.starts_at=? AND s.id<?))`
		args = append(args, cursor.StartsAt, cursor.StartsAt, cursor.ID)
	}
	query += ` ORDER BY s.starts_at DESC,s.id DESC LIMIT ?`
	args = append(args, limit+1)
	rows, err := s.Pool.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	items := []Session{}
	for rows.Next() {
		entry, err := scanSession(rows)
		if err != nil {
			return nil, false, err
		}
		items = append(items, *entry)
	}
	if err = rows.Err(); err != nil {
		return nil, false, err
	}
	more := len(items) > limit
	if more {
		items = items[:limit]
	}
	return items, more, nil
}

func (s *Service) List(ctx context.Context, actor string) ([]Session, error) {
	items, _, err := s.ListPage(ctx, actor, nil, 100)
	return items, err
}

// command locks the request before the aggregate. Every mutation then acquires
// the session row before any registration row, including cancellation/promotion.
// Request replay never repeats an event or changes the original response.
func (s *Service) command(ctx context.Context, actor, requestID, action string, input any, fn func(*sql.Tx) (any, error)) (json.RawMessage, error) {
	if len(requestID) < 8 || len(requestID) > 128 {
		return nil, fail(400, "INVALID_REQUEST_ID", "requestId需要8至128字符")
	}
	b, err := json.Marshal(struct {
		Action string
		Input  any
	}{action, input})
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(b)
	fingerprint := hex.EncodeToString(sum[:])
	tx, err := s.Pool.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err = account.RequireActiveTx(ctx, tx, actor); err != nil {
		if errors.Is(err, account.ErrUnauthenticated) {
			return nil, fail(401, "UNAUTHENTICATED", "账号已失效，请重新登录")
		}
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO practice_requests(actor_id,request_id,fingerprint,response) VALUES(?,?,?,NULL) ON DUPLICATE KEY UPDATE request_id=VALUES(request_id)`, actor, requestID, fingerprint); err != nil {
		return nil, err
	}
	var previous string
	var response []byte
	err = tx.QueryRowContext(ctx, `SELECT fingerprint,response FROM practice_requests WHERE actor_id=? AND request_id=? FOR UPDATE`, actor, requestID).Scan(&previous, &response)
	if err != nil {
		return nil, err
	}
	if previous != fingerprint {
		return nil, fail(409, "REQUEST_CONFLICT", "相同requestId不能用于不同操作或内容")
	}
	if response != nil {
		if err = tx.Commit(); err != nil {
			return nil, err
		}
		return response, nil
	}
	result, err := fn(tx)
	if err != nil {
		return nil, err
	}
	response, err = json.Marshal(result)
	if err != nil {
		return nil, err
	}
	_, err = tx.ExecContext(ctx, `UPDATE practice_requests SET response=? WHERE actor_id=? AND request_id=?`, response, actor, requestID)
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return response, nil
}

func trace(ctx context.Context) string {
	return telemetry.TraceID(ctx)
}

func event(ctx context.Context, tx *sql.Tx, recipient, kind, id string, version int) error {
	return outbox.Enqueue(ctx, tx, recipient, kind, id, version, trace(ctx))
}
func now() time.Time { return time.Now().UTC() }
