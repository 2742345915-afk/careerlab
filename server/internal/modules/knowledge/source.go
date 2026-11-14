package knowledge

import (
	"context"
	"time"

	"careerlab/server/internal/modules/account"
)

func (s *Service) CreateSource(ctx context.Context, actor string, in SourceInput) (Source, error) {
	if err := validSource(in); err != nil {
		return Source{}, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Source{}, err
	}
	defer tx.Rollback()
	if err = account.RequireActiveTx(ctx, tx, actor); err != nil {
		return Source{}, err
	}
	id := ID("source")
	_, err = tx.ExecContext(ctx, `INSERT INTO knowledge_sources(id,name,kind,rights_holder,license_evidence,contact,source_url,allow_storage,allow_model,allow_display,allow_summary,valid_from,valid_until,created_by) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, id, in.Name, in.Kind, in.RightsHolder, in.LicenseEvidence, in.Contact, in.SourceURL, in.AllowStorage, in.AllowModel, in.AllowDisplay, in.AllowSummary, in.ValidFrom, in.ValidUntil, actor)
	if err != nil {
		return Source{}, err
	}
	if err = s.Audit(ctx, tx, actor, "source.created", id, map[string]any{"state": "ACTIVE", "version": 1}); err != nil {
		return Source{}, err
	}
	result, err := loadSource(ctx, tx, id, false)
	if err != nil {
		return result, err
	}
	return result, tx.Commit()
}
func (s *Service) ListSources(ctx context.Context) ([]Source, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id FROM knowledge_sources ORDER BY created_at DESC LIMIT 500`)
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	items := []Source{}
	for _, id := range ids {
		source, err := loadSource(ctx, s.DB, id, false)
		if err != nil {
			return nil, err
		}
		items = append(items, source)
	}
	return items, nil
}
func (s *Service) UpdateSource(ctx context.Context, actor, id string, expected int, in SourceInput) (Source, error) {
	if err := validSource(in); err != nil {
		return Source{}, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Source{}, err
	}
	defer tx.Rollback()
	if err = account.RequireActiveTx(ctx, tx, actor); err != nil {
		return Source{}, err
	}
	old, err := loadSource(ctx, tx, id, true)
	if err != nil {
		return old, err
	}
	if old.Version != expected {
		return old, fail(409, "VERSION_CONFLICT", "来源已变化，请刷新")
	}
	if old.State != "ACTIVE" {
		return old, fail(409, "SOURCE_WITHDRAWN", "已撤回来源不能恢复；须重新登记并审核")
	}
	_, err = tx.ExecContext(ctx, `UPDATE knowledge_sources SET name=?,kind=?,rights_holder=?,license_evidence=?,contact=?,source_url=?,allow_storage=?,allow_model=?,allow_display=?,allow_summary=?,valid_from=?,valid_until=?,version=version+1 WHERE id=?`, in.Name, in.Kind, in.RightsHolder, in.LicenseEvidence, in.Contact, in.SourceURL, in.AllowStorage, in.AllowModel, in.AllowDisplay, in.AllowSummary, in.ValidFrom, in.ValidUntil, id)
	if err != nil {
		return old, err
	}
	if !in.AllowStorage {
		if _, err = tx.ExecContext(ctx, `UPDATE knowledge_sources SET state='WITHDRAWN' WHERE id=?`, id); err != nil {
			return old, err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE knowledge_documents SET state='WITHDRAWN' WHERE source_id=?`, id); err != nil {
			return old, err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO knowledge_cleanup_jobs(source_id) VALUES(?) ON DUPLICATE KEY UPDATE state='READY',completed_at=NULL`, id); err != nil {
			return old, err
		}
	}
	if err = s.Audit(ctx, tx, actor, "source.permissions_changed", id, map[string]any{"version": expected + 1}); err != nil {
		return old, err
	}
	result, err := loadSource(ctx, tx, id, false)
	if err != nil {
		return result, err
	}
	return result, tx.Commit()
}
func (s *Service) WithdrawSource(ctx context.Context, actor, id string, expected int) (Source, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Source{}, err
	}
	defer tx.Rollback()
	if err = account.RequireActiveTx(ctx, tx, actor); err != nil {
		return Source{}, err
	}
	old, err := loadSource(ctx, tx, id, true)
	if err != nil {
		return old, err
	}
	if old.State == "WITHDRAWN" {
		return old, tx.Commit()
	}
	if old.Version != expected {
		return old, fail(409, "VERSION_CONFLICT", "来源已变化，请刷新")
	}
	if _, err = tx.ExecContext(ctx, `UPDATE knowledge_sources SET state='WITHDRAWN',allow_model=FALSE,allow_display=FALSE,allow_summary=FALSE,version=version+1 WHERE id=?`, id); err != nil {
		return old, err
	}
	// Search joins this source state on every query. Chunk cleanup is not a gate
	// for revocation, and an old index job rechecks the same source lock.
	if _, err = tx.ExecContext(ctx, `UPDATE knowledge_documents SET state='WITHDRAWN' WHERE source_id=?`, id); err != nil {
		return old, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO knowledge_cleanup_jobs(source_id) VALUES(?) ON DUPLICATE KEY UPDATE state='READY',completed_at=NULL`, id); err != nil {
		return old, err
	}
	if err = s.Audit(ctx, tx, actor, "source.withdrawn", id, map[string]any{"version": expected + 1, "state": "WITHDRAWN"}); err != nil {
		return old, err
	}
	result, err := loadSource(ctx, tx, id, false)
	if err != nil {
		return result, err
	}
	return result, tx.Commit()
}

func (s *Service) sourcePermission(ctx context.Context, q queryer, in RowInput, lock bool) error {
	source, err := loadSource(ctx, q, in.SourceID, lock)
	if err != nil {
		return err
	}
	if !sourceValid(source, time.Now().UTC()) {
		return fail(409, "SOURCE_UNAVAILABLE", "来源未获存储许可、未到有效期、已过期或已撤回")
	}
	if in.AllowModel != nil && *in.AllowModel && !source.AllowModel {
		return fail(400, "MODEL_PERMISSION_DENIED", "行用途超出来源允许的模型处理范围")
	}
	if in.AllowDisplay != nil && *in.AllowDisplay && !source.AllowDisplay {
		return fail(400, "DISPLAY_PERMISSION_DENIED", "行用途超出来源允许的展示范围")
	}
	return nil
}

func (s *Service) RetryCleanup(ctx context.Context, actor, id string) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = account.RequireActiveTx(ctx, tx, actor); err != nil {
		return err
	}
	source, err := loadSource(ctx, tx, id, true)
	if err != nil {
		return err
	}
	if source.State != "WITHDRAWN" {
		return fail(409, "SOURCE_NOT_WITHDRAWN", "只能清理已撤回来源")
	}
	result, err := tx.ExecContext(ctx, `UPDATE knowledge_cleanup_jobs SET state='READY',completed_at=NULL WHERE source_id=? AND state='FAILED'`, id)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return fail(409, "CLEANUP_NOT_FAILED", "没有可重试的失败清理任务")
	}
	if err = s.Audit(ctx, tx, actor, "source.cleanup_retry", id, map[string]any{"state": "READY"}); err != nil {
		return err
	}
	return tx.Commit()
}
