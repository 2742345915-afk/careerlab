package memory

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"

	"careerlab/server/internal/modules/account"
)

const entryColumns = `id,owner_id,category,content,state,version,confirmed_at,allow_history_reuse,created_at,updated_at`

type scanner interface{ Scan(...any) error }

func scanEntry(row scanner) (*Entry, error) {
	v := new(Entry)
	err := row.Scan(&v.ID, &v.OwnerID, &v.Category, &v.Content, &v.State, &v.Version, &v.ConfirmedAt, &v.AllowHistoryReuse, &v.CreatedAt, &v.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fail(404, "NOT_FOUND", "记忆不存在或无权访问")
	}
	v.Sources = []SourceRef{}
	return v, err
}
func (s *Service) command(ctx context.Context, owner, requestID, action string, input any, fn func(*sql.Tx) (any, error)) (json.RawMessage, error) {
	return s.commandSources(ctx, owner, requestID, action, input, nil, fn)
}
func (s *Service) commandSources(ctx context.Context, owner, requestID, action string, input any, refs []SourceRef, fn func(*sql.Tx) (any, error)) (json.RawMessage, error) {
	if len(requestID) < 8 || len(requestID) > 128 {
		return nil, fail(400, "INVALID_REQUEST_ID", "requestId需要8至128字符")
	}
	data, err := json.Marshal(struct {
		Action string
		Input  any
	}{action, input})
	if err != nil {
		return nil, err
	}
	hash := sha256.Sum256(data)
	fingerprint := hex.EncodeToString(hash[:])
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err = account.RequireActiveTx(ctx, tx, owner); err != nil {
		if errors.Is(err, account.ErrUnauthenticated) {
			return nil, fail(401, "UNAUTHENTICATED", "账号已失效，请重新登录")
		}
		return nil, err
	}
	if len(refs) > 0 {
		if port, ok := s.Sources.(TransactionalSourceAccess); ok {
			if err = port.ValidateMemorySourcesTx(ctx, tx, owner, refs); err != nil {
				return nil, fail(403, "SOURCE_REVOKED", "来源已撤回、删除、版本不符或无权使用")
			}
		} else if err = s.validateSources(ctx, owner, refs); err != nil {
			return nil, err
		}
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO memory_requests(actor_id,request_id,fingerprint,response) VALUES(?,?,?,NULL) ON DUPLICATE KEY UPDATE request_id=VALUES(request_id)`, owner, requestID, fingerprint); err != nil {
		return nil, err
	}
	var previous string
	var response []byte
	if err = tx.QueryRowContext(ctx, `SELECT fingerprint,response FROM memory_requests WHERE actor_id=? AND request_id=? FOR UPDATE`, owner, requestID).Scan(&previous, &response); err != nil {
		return nil, err
	}
	if previous != fingerprint {
		return nil, fail(409, "REQUEST_CONFLICT", "相同requestId不能用于不同内容")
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
	if _, err = tx.ExecContext(ctx, `UPDATE memory_requests SET response=? WHERE actor_id=? AND request_id=?`, response, owner, requestID); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return response, nil
}
func sources(ctx context.Context, tx *sql.Tx, id string) ([]SourceRef, error) {
	rows, err := tx.QueryContext(ctx, `SELECT source_kind,source_id,source_version,turn_id FROM memory_sources WHERE entry_id=? ORDER BY source_kind,source_id,turn_id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []SourceRef{}
	for rows.Next() {
		var ref SourceRef
		if err = rows.Scan(&ref.Kind, &ref.ID, &ref.Version, &ref.TurnID); err != nil {
			return nil, err
		}
		items = append(items, ref)
	}
	return items, rows.Err()
}
func entry(ctx context.Context, tx *sql.Tx, owner, id string, lock bool) (*Entry, error) {
	suffix := ""
	if lock {
		suffix = " FOR UPDATE"
	}
	v, err := scanEntry(tx.QueryRowContext(ctx, `SELECT `+entryColumns+` FROM memory_entries WHERE id=? AND owner_id=?`+suffix, id, owner))
	if err != nil {
		return nil, err
	}
	v.Sources, err = sources(ctx, tx, id)
	return v, err
}
func (s *Service) Get(ctx context.Context, owner, id string) (*Entry, error) {
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	v, err := entry(ctx, tx, owner, id, false)
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	if v.State == "ACTIVE" || v.State == "PROPOSED" {
		if err = s.validateSources(ctx, owner, v.Sources); err != nil {
			v.Content = ""
			v.State = "INVALIDATED"
		}
	}
	return v, nil
}
