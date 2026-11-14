package practice

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"sort"
	"time"
)

// SourceAccess is implemented by the owning module. Practice never reads or
// updates another module's private tables to decide source ownership.
type SourceAccess interface {
	ValidateSource(context.Context, string, string, string) error
	ReadSource(context.Context, string, string, string) (any, error)
}
type ShareInput struct {
	Command
	SourceKind   string   `json:"sourceKind"`
	SourceID     string   `json:"sourceId"`
	RecipientIDs []string `json:"recipientIds"`
	Consent      bool     `json:"consent"`
}
type Share struct {
	ID           string     `json:"id"`
	SessionID    string     `json:"sessionId"`
	OwnerID      string     `json:"ownerId"`
	SourceKind   string     `json:"sourceKind"`
	SourceID     string     `json:"sourceId"`
	Status       string     `json:"status"`
	Version      int        `json:"version"`
	CreatedAt    time.Time  `json:"createdAt"`
	RevokedAt    *time.Time `json:"revokedAt"`
	RecipientIDs []string   `json:"recipientIds"`
}

// InvalidateSourceSharesTx is called by the source owner only on deletion or
// sharing withdrawal. Model-processing consent is a separate capability.
func InvalidateSourceSharesTx(ctx context.Context, tx *sql.Tx, owner, kind, id string) error {
	_, err := tx.ExecContext(ctx, `UPDATE practice_shares SET status='REVOKED',version=version+1,revoked_at=UTC_TIMESTAMP(6) WHERE owner_id=? AND source_kind=? AND source_id=? AND status='ACTIVE'`, owner, kind, id)
	return err
}

const shareColumns = `id,session_id,owner_id,source_kind,source_id,status,version,created_at,revoked_at`

func scanShare(row scanner) (*Share, error) {
	v := new(Share)
	err := row.Scan(&v.ID, &v.SessionID, &v.OwnerID, &v.SourceKind, &v.SourceID, &v.Status, &v.Version, &v.CreatedAt, &v.RevokedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fail(404, "NOT_FOUND", "共享不存在或已失效")
	}
	return v, err
}

func (s *Service) SetShare(ctx context.Context, actor, id string, in ShareInput) (json.RawMessage, error) {
	if s.Sources == nil {
		return nil, fail(503, "SOURCE_ACCESS_UNAVAILABLE", "资料所属模块尚未配置共享接口")
	}
	if err := s.Sources.ValidateSource(ctx, actor, in.SourceKind, in.SourceID); err != nil {
		return nil, fail(403, "SOURCE_UNAVAILABLE", "资料不存在、已撤权或不属于本人")
	}
	return s.command(ctx, actor, in.RequestID, "share:"+id, in, func(tx *sql.Tx) (any, error) {
		if !in.Consent || in.SourceKind != "RESUME_VERSION" || len(in.RecipientIDs) < 1 || len(in.RecipientIDs) > 100 {
			return nil, fail(400, "SHARE_CONSENT_REQUIRED", "须明确选择资料及1至100位接收者并同意本次共享")
		}
		p, err := loadSession(ctx, tx, id, true)
		if err != nil {
			return nil, err
		}
		if p.Status == "DRAFT" || p.Status == "CANCELLED" || p.Status == "FINISHED" || !p.EndsAt.After(now()) {
			return nil, fail(409, "SHARE_NOT_OPEN", "当前场次不允许共享资料")
		}
		members := append([]string{actor}, in.RecipientIDs...)
		sort.Strings(members)
		seen := map[string]bool{}
		for _, uid := range members {
			if uid == "" || seen[uid] {
				continue
			}
			seen[uid] = true
			var status string
			if err = tx.QueryRowContext(ctx, `SELECT status FROM practice_registrations WHERE session_id=? AND user_id=?`, id, uid).Scan(&status); err != nil || status != "CONFIRMED" && status != "ATTENDED" {
				return nil, fail(403, "MEMBERSHIP_REQUIRED", "资料提供者与接收者均须为有效参与者；组织者也不例外")
			}
		}
		delete(seen, actor)
		if len(seen) == 0 {
			return nil, fail(400, "RECIPIENT_REQUIRED", "至少选择一位其他有效参与者")
		}
		share, err := scanShare(tx.QueryRowContext(ctx, `SELECT `+shareColumns+` FROM practice_shares WHERE session_id=? AND owner_id=? AND source_kind=? AND source_id=? FOR UPDATE`, id, actor, in.SourceKind, in.SourceID))
		var notFound *Error
		if errors.As(err, &notFound) && notFound.Code == "NOT_FOUND" {
			if in.ExpectedVersion != 0 {
				return nil, fail(409, "VERSION_CONFLICT", "新共享的expectedVersion须为0")
			}
			share = &Share{ID: newID("share"), Version: 1}
			_, err = tx.ExecContext(ctx, `INSERT INTO practice_shares(id,session_id,owner_id,source_kind,source_id) VALUES(?,?,?,?,?)`, share.ID, id, actor, in.SourceKind, in.SourceID)
		} else if err == nil {
			if share.Version != in.ExpectedVersion {
				return nil, fail(409, "VERSION_CONFLICT", "共享已更新，请刷新后重试")
			}
			_, err = tx.ExecContext(ctx, `UPDATE practice_shares SET status='ACTIVE',version=version+1,revoked_at=NULL WHERE id=?`, share.ID)
		}
		if err != nil {
			return nil, err
		}
		if _, err = tx.ExecContext(ctx, `DELETE FROM practice_share_recipients WHERE share_id=?`, share.ID); err != nil {
			return nil, err
		}
		for uid := range seen {
			if _, err = tx.ExecContext(ctx, `INSERT INTO practice_share_recipients(share_id,recipient_id) VALUES(?,?)`, share.ID, uid); err != nil {
				return nil, err
			}
		}
		share, err = scanShare(tx.QueryRowContext(ctx, `SELECT `+shareColumns+` FROM practice_shares WHERE id=?`, share.ID))
		if err != nil {
			return nil, err
		}
		for uid := range seen {
			share.RecipientIDs = append(share.RecipientIDs, uid)
		}
		sort.Strings(share.RecipientIDs)
		return share, nil
	})
}

func (s *Service) RevokeShare(ctx context.Context, actor, id, shareID string, in Command) (json.RawMessage, error) {
	return s.command(ctx, actor, in.RequestID, "revoke-share:"+id+":"+shareID, in, func(tx *sql.Tx) (any, error) {
		if _, err := loadSession(ctx, tx, id, true); err != nil {
			return nil, err
		}
		share, err := scanShare(tx.QueryRowContext(ctx, `SELECT `+shareColumns+` FROM practice_shares WHERE id=? AND session_id=? AND owner_id=? FOR UPDATE`, shareID, id, actor))
		if err != nil {
			return nil, err
		}
		if share.Version != in.ExpectedVersion {
			return nil, fail(409, "VERSION_CONFLICT", "共享已更新，请刷新后重试")
		}
		if _, err = tx.ExecContext(ctx, `UPDATE practice_shares SET status='REVOKED',version=version+1,revoked_at=UTC_TIMESTAMP(6) WHERE id=?`, shareID); err != nil {
			return nil, err
		}
		return scanShare(tx.QueryRowContext(ctx, `SELECT `+shareColumns+` FROM practice_shares WHERE id=?`, shareID))
	})
}

// CheckShared checks the current ACL on every read; it never trusts old cache
// entries or the organizer role, and cancellation invalidates access immediately.
func (s *Service) CheckShared(ctx context.Context, viewer, practiceID, shareID string) (*Share, error) {
	if s.Sources == nil {
		return nil, fail(503, "SOURCE_ACCESS_UNAVAILABLE", "资料共享接口尚未配置")
	}
	tx, err := s.Pool.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	p, err := loadSession(ctx, tx, practiceID, false)
	if err != nil {
		return nil, err
	}
	if p.Status == "DRAFT" || p.Status == "CANCELLED" || p.Status == "FINISHED" || !p.EndsAt.After(now()) {
		return nil, fail(404, "NOT_FOUND", "共享不存在或已失效")
	}
	share, err := scanShare(tx.QueryRowContext(ctx, `SELECT `+shareColumns+` FROM practice_shares WHERE id=? AND session_id=? AND status='ACTIVE'`, shareID, practiceID))
	if err != nil {
		return nil, err
	}
	if viewer != share.OwnerID {
		var exists int
		if err = tx.QueryRowContext(ctx, `SELECT 1 FROM practice_share_recipients WHERE share_id=? AND recipient_id=?`, shareID, viewer).Scan(&exists); err != nil {
			return nil, fail(404, "NOT_FOUND", "共享不存在或已失效")
		}
	}
	for _, uid := range []string{share.OwnerID, viewer} {
		var status string
		if err = tx.QueryRowContext(ctx, `SELECT status FROM practice_registrations WHERE session_id=? AND user_id=?`, practiceID, uid).Scan(&status); err != nil || status != "CONFIRMED" && status != "ATTENDED" {
			return nil, fail(404, "NOT_FOUND", "共享不存在或已失效")
		}
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	if err = s.Sources.ValidateSource(ctx, share.OwnerID, share.SourceKind, share.SourceID); err != nil {
		return nil, fail(404, "NOT_FOUND", "共享来源已失效")
	}
	return share, nil
}
func (s *Service) SharedContent(ctx context.Context, viewer, practiceID, shareID string) (any, error) {
	grant, err := s.CheckShared(ctx, viewer, practiceID, shareID)
	if err != nil {
		return nil, err
	}
	content, err := s.Sources.ReadSource(ctx, grant.OwnerID, grant.SourceKind, grant.SourceID)
	if err != nil {
		return nil, fail(404, "NOT_FOUND", "共享来源已失效")
	}
	if _, err = s.CheckShared(ctx, viewer, practiceID, shareID); err != nil {
		return nil, err
	}
	return map[string]any{"share": grant, "content": content}, nil
}
func (s *Service) Shares(ctx context.Context, actor, id string) ([]Share, error) {
	rows, err := s.Pool.QueryContext(ctx, `SELECT `+shareColumns+` FROM practice_shares s WHERE session_id=? AND (owner_id=? OR EXISTS(SELECT 1 FROM practice_share_recipients r WHERE r.share_id=s.id AND r.recipient_id=?)) ORDER BY created_at DESC LIMIT 100`, id, actor, actor)
	if err != nil {
		return nil, err
	}
	items := []Share{}
	for rows.Next() {
		v, err := scanShare(rows)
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
	visible := []Share{}
	for _, v := range items {
		if v.OwnerID != actor {
			if _, err = s.CheckShared(ctx, actor, id, v.ID); err != nil {
				continue
			}
		} else {
			recipients, err := s.Pool.QueryContext(ctx, `SELECT recipient_id FROM practice_share_recipients WHERE share_id=? ORDER BY recipient_id`, v.ID)
			if err != nil {
				return nil, err
			}
			for recipients.Next() {
				var uid string
				if err = recipients.Scan(&uid); err != nil {
					recipients.Close()
					return nil, err
				}
				v.RecipientIDs = append(v.RecipientIDs, uid)
			}
			recipients.Close()
			if err = recipients.Err(); err != nil {
				return nil, err
			}
		}
		visible = append(visible, v)
	}
	return visible, nil
}
