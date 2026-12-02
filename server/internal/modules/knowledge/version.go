package knowledge

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"careerlab/server/internal/modules/account"
)

const versionSelect = `SELECT v.id,v.document_id,v.version,v.revision,d.source_id,v.content_type,v.title,v.body,v.rights_statement,v.original_url,v.allow_model,v.allow_display,v.job_direction,v.reported_round,v.reported_at,v.applicable_version,v.discussion,v.tags,v.review_status,v.index_status,v.review_note,v.content_hash,d.current_version,d.state FROM knowledge_versions v JOIN knowledge_documents d ON d.id=v.document_id `

func loadVersion(ctx context.Context, q queryer, id string, lock bool) (Version, error) {
	var v Version
	var model, display bool
	var tags []byte
	suffix := ""
	if lock {
		suffix = " FOR UPDATE"
	}
	err := q.QueryRowContext(ctx, versionSelect+`WHERE v.id=?`+suffix, id).Scan(&v.ID, &v.DocumentID, &v.Version, &v.Revision, &v.SourceID, &v.ContentType, &v.Title, &v.Body, &v.RightsStatement, &v.OriginalURL, &model, &display, &v.JobDirection, &v.ReportedRound, &v.ReportedAt, &v.ApplicableVersion, &v.Discussion, &tags, &v.ReviewStatus, &v.IndexStatus, &v.ReviewNote, &v.Hash, &v.CurrentVersion, &v.DocumentState)
	if err == sql.ErrNoRows {
		return v, fail(404, "VERSION_NOT_FOUND", "内容版本不存在")
	}
	if err != nil {
		return v, err
	}
	v.AllowModel = &model
	v.AllowDisplay = &display
	if err = json.Unmarshal(tags, &v.Tags); err != nil {
		return v, err
	}
	v.Warnings = PrivacyWarnings(v.Body)
	return v, nil
}
func (s *Service) GetVersion(ctx context.Context, id string) (Version, error) {
	return loadVersion(ctx, s.DB, id, false)
}
func (s *Service) ListVersions(ctx context.Context) ([]Version, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT v.id FROM knowledge_versions v JOIN knowledge_documents d ON d.id=v.document_id ORDER BY v.created_at DESC LIMIT 200`)
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	items := []Version{}
	for _, id := range ids {
		v, err := s.GetVersion(ctx, id)
		if err != nil {
			return nil, err
		}
		items = append(items, v)
	}
	return items, nil
}

// ListVersionsPage returns a bounded descending page. The timestamp and ID
// returned with the page are cursor material owned by the admin transport;
// Version intentionally does not expose created_at as business data.
func (s *Service) ListVersionsPage(ctx context.Context, limit int, before time.Time, beforeID string) (items []Version, hasMore bool, lastCreatedAt time.Time, lastID string, err error) {
	if limit < 1 {
		limit = 1
	}
	query := `SELECT v.id,v.created_at FROM knowledge_versions v JOIN knowledge_documents d ON d.id=v.document_id`
	args := []any{}
	if !before.IsZero() && beforeID != "" {
		query += ` WHERE (v.created_at < ? OR (v.created_at = ? AND v.id < ?))`
		args = append(args, before, before, beforeID)
	}
	query += ` ORDER BY v.created_at DESC,v.id DESC LIMIT ?`
	args = append(args, limit+1)
	rows, err := s.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, false, time.Time{}, "", err
	}
	defer rows.Close()
	ids := []string{}
	created := []time.Time{}
	for rows.Next() {
		var id string
		var at time.Time
		if err = rows.Scan(&id, &at); err != nil {
			return nil, false, time.Time{}, "", err
		}
		ids = append(ids, id)
		created = append(created, at)
	}
	if err = rows.Err(); err != nil {
		return nil, false, time.Time{}, "", err
	}
	hasMore = len(ids) > limit
	if hasMore {
		ids = ids[:limit]
		created = created[:limit]
	}
	items = make([]Version, 0, len(ids))
	for _, id := range ids {
		item, loadErr := s.GetVersion(ctx, id)
		if loadErr != nil {
			return nil, false, time.Time{}, "", loadErr
		}
		items = append(items, item)
	}
	if len(ids) > 0 {
		lastCreatedAt, lastID = created[len(created)-1], ids[len(ids)-1]
	}
	return items, hasMore, lastCreatedAt, lastID, nil
}

// Editing ALWAYS creates a new current version and suspends the previous
// version from serving. No update can silently rewrite an approved snapshot.
func (s *Service) EditVersion(ctx context.Context, actor, id string, expected int, in RowInput) (Version, error) {
	if err := validateRow(in); err != nil {
		return Version{}, err
	}
	old, err := s.GetVersion(ctx, id)
	if err != nil {
		return old, err
	}
	if in.SourceID != old.SourceID {
		return old, fail(400, "SOURCE_IMMUTABLE", "来源不可改写；如为另一来源请新导入")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return old, err
	}
	defer tx.Rollback()
	if err = account.RequireActiveTx(ctx, tx, actor); err != nil {
		return old, err
	}
	if err = s.sourcePermission(ctx, tx, in, true); err != nil {
		return old, err
	}
	current, err := loadVersion(ctx, tx, id, true)
	if err != nil {
		return old, err
	}
	if current.Revision != expected || current.Version != current.CurrentVersion {
		return old, fail(409, "VERSION_CONFLICT", "此版本已变化或已有新版本，请刷新")
	}
	if current.DocumentState != "ACTIVE" || current.ReviewStatus == "WITHDRAWN" {
		return old, fail(409, "VERSION_WITHDRAWN", "已撤回内容不能重新发布")
	}
	next := current.Version + 1
	newID := ID("kv")
	if err = insertVersion(ctx, tx, actor, current.DocumentID, newID, next, in); err != nil {
		return old, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE knowledge_documents SET current_version=? WHERE id=?`, next, current.DocumentID); err != nil {
		return old, err
	}
	if err = s.Audit(ctx, tx, actor, "knowledge.new_version", newID, map[string]any{"version": next, "documentId": current.DocumentID}); err != nil {
		return old, err
	}
	v, err := loadVersion(ctx, tx, newID, false)
	if err != nil {
		return v, err
	}
	return v, tx.Commit()
}

func (s *Service) Review(ctx context.Context, actor, id, action, note string, expected int) (Version, error) {
	if !allowed(action, "SUBMIT", "APPROVE", "REJECT", "WITHDRAW", "RETRY_INDEX") || len([]rune(note)) > 2000 {
		return Version{}, fail(400, "INVALID_REVIEW", "审核动作无效或说明过长")
	}
	v, err := s.GetVersion(ctx, id)
	if err != nil {
		return v, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return v, err
	}
	defer tx.Rollback()
	if err = account.RequireActiveTx(ctx, tx, actor); err != nil {
		return v, err
	}
	source, err := loadSource(ctx, tx, v.SourceID, true)
	if err != nil {
		return v, err
	}
	v, err = loadVersion(ctx, tx, id, true)
	if err != nil {
		return v, err
	}
	if v.Revision != expected || v.Version != v.CurrentVersion {
		return v, fail(409, "VERSION_CONFLICT", "版本已变化或不再是当前版本")
	}
	if action != "WITHDRAW" && (v.DocumentState != "ACTIVE" || !sourceValid(source, nowUTC())) {
		return v, fail(409, "SOURCE_UNAVAILABLE", "当前来源/版本已撤回或许可无效")
	}
	switch action {
	case "SUBMIT":
		if !allowed(v.ReviewStatus, "DRAFT", "REJECTED") {
			return v, fail(409, "INVALID_REVIEW_STATE", "仅草稿或退回版本可提交审核")
		}
		v.ReviewStatus = "IN_REVIEW"
		v.IndexStatus = "NOT_BUILT"
	case "APPROVE":
		if v.ReviewStatus != "IN_REVIEW" {
			return v, fail(409, "INVALID_REVIEW_STATE", "需先提交人工审核")
		}
		if len(PrivacyWarnings(v.Body)) > 0 {
			return v, fail(409, "REDACTION_REQUIRED", "正文疑含个人邮箱或手机号，请建立脱敏新版本并重新审核")
		}
		if *v.AllowModel && !source.AllowModel || *v.AllowDisplay && !source.AllowDisplay {
			return v, fail(409, "PERMISSION_CHANGED", "版本用途超出当前来源许可")
		}
		v.ReviewStatus = "APPROVED"
		v.IndexStatus = "BUILDING"
	case "REJECT":
		if v.ReviewStatus != "IN_REVIEW" {
			return v, fail(409, "INVALID_REVIEW_STATE", "仅待审版本可退回")
		}
		if note == "" {
			return v, fail(400, "REVIEW_NOTE_REQUIRED", "退回需说明原因")
		}
		v.ReviewStatus = "REJECTED"
		v.IndexStatus = "NOT_BUILT"
	case "WITHDRAW":
		v.ReviewStatus = "WITHDRAWN"
		v.IndexStatus = "NOT_BUILT"
		if _, err = tx.ExecContext(ctx, `UPDATE knowledge_documents SET state='WITHDRAWN' WHERE id=?`, v.DocumentID); err != nil {
			return v, err
		}
	case "RETRY_INDEX":
		if v.ReviewStatus != "APPROVED" || v.IndexStatus != "FAILED" {
			return v, fail(409, "INVALID_INDEX_STATE", "仅已批准且索引失败的当前版本可重试")
		}
		v.IndexStatus = "BUILDING"
	}
	v.Revision++
	v.ReviewNote = note
	if _, err = tx.ExecContext(ctx, `UPDATE knowledge_versions SET review_status=?,index_status=?,review_note=?,reviewed_by=?,revision=? WHERE id=?`, v.ReviewStatus, v.IndexStatus, note, actor, v.Revision, id); err != nil {
		return v, err
	}
	if action == "APPROVE" || action == "RETRY_INDEX" {
		if _, err = tx.ExecContext(ctx, `INSERT INTO knowledge_index_jobs(version_id,state,attempts) VALUES(?,'READY',0) ON DUPLICATE KEY UPDATE state='READY',attempts=0,available_at=UTC_TIMESTAMP(6),lease_until=NULL,last_error=''`, id); err != nil {
			return v, err
		}
	}
	if err = s.Audit(ctx, tx, actor, "knowledge."+action, id, map[string]any{"version": v.Version, "revision": v.Revision, "state": v.ReviewStatus}); err != nil {
		return v, err
	}
	return v, tx.Commit()
}
