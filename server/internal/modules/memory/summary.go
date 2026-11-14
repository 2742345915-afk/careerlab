package memory

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"careerlab/server/internal/platform/outbox"
)

func (s *Service) SaveSummary(ctx context.Context, owner, interviewID string, in SummaryInput) (json.RawMessage, error) {
	if strings.TrimSpace(in.Content) == "" || len([]rune(in.Content)) > 8000 || len(in.TurnIDs) < 1 || len(in.TurnIDs) > 50 {
		return nil, fail(400, "INVALID_SUMMARY", "摘要需要1至8000字符，并关联1至50条原始回答")
	}
	refs := []SourceRef{}
	for _, turnID := range in.TurnIDs {
		refs = append(refs, SourceRef{Kind: "INTERVIEW", ID: interviewID, Version: in.SourceVersion, TurnID: turnID})
	}
	if err := s.validateSources(ctx, owner, refs); err != nil {
		return nil, err
	}
	return s.commandSources(ctx, owner, in.RequestID, "summary:"+interviewID, in, refs, func(tx *sql.Tx) (any, error) {
		var id string
		var version int
		err := tx.QueryRowContext(ctx, `SELECT id,version FROM memory_summaries WHERE owner_id=? AND interview_id=? FOR UPDATE`, owner, interviewID).Scan(&id, &version)
		turns, _ := json.Marshal(in.TurnIDs)
		if errors.Is(err, sql.ErrNoRows) {
			if in.ExpectedVersion != 0 {
				return nil, fail(409, "VERSION_CONFLICT", "新摘要的expectedVersion须为0")
			}
			id = outbox.NewID("summary")
			_, err = tx.ExecContext(ctx, `INSERT INTO memory_summaries(id,owner_id,interview_id,source_version,content,turn_ids) VALUES(?,?,?,?,?,?)`, id, owner, interviewID, in.SourceVersion, in.Content, turns)
		} else if err == nil {
			if version != in.ExpectedVersion {
				return nil, fail(409, "VERSION_CONFLICT", "摘要已更新，请刷新后重试")
			}
			_, err = tx.ExecContext(ctx, `UPDATE memory_summaries SET content=?,turn_ids=?,source_version=?,state='ACTIVE',version=version+1,updated_at=UTC_TIMESTAMP(6) WHERE id=?`, in.Content, turns, in.SourceVersion, id)
		}
		if err != nil {
			return nil, err
		}
		return scanSummary(tx.QueryRowContext(ctx, `SELECT id,interview_id,source_version,content,turn_ids,state,version,updated_at FROM memory_summaries WHERE id=?`, id))
	})
}
func scanSummary(row scanner) (*Summary, error) {
	v := new(Summary)
	var turns []byte
	err := row.Scan(&v.ID, &v.InterviewID, &v.SourceVersion, &v.Content, &turns, &v.State, &v.Version, &v.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fail(404, "NOT_FOUND", "摘要不存在或无权访问")
	}
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(turns, &v.TurnIDs); err != nil {
		return nil, err
	}
	return v, nil
}
func (s *Service) Summary(ctx context.Context, owner, interviewID string) (*Summary, error) {
	v, err := scanSummary(s.DB.QueryRowContext(ctx, `SELECT id,interview_id,source_version,content,turn_ids,state,version,updated_at FROM memory_summaries WHERE owner_id=? AND interview_id=?`, owner, interviewID))
	if err != nil {
		return nil, err
	}
	refs := []SourceRef{}
	for _, id := range v.TurnIDs {
		refs = append(refs, SourceRef{Kind: "INTERVIEW", ID: interviewID, Version: v.SourceVersion, TurnID: id})
	}
	if v.State == "ACTIVE" {
		if err = s.validateSources(ctx, owner, refs); err != nil {
			v.Content = ""
			v.State = "INVALIDATED"
		}
	}
	return v, nil
}
