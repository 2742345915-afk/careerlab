package memory

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"careerlab/server/internal/platform/outbox"
)

func validateInput(in Input, proposal bool) error {
	if in.Category != "GOAL" && in.Category != "PREFERENCE" && in.Category != "HISTORICAL_FEEDBACK" {
		return fail(400, "INVALID_CATEGORY", "仅可保存目标、练习偏好或经授权历史反馈")
	}
	if len([]rune(strings.TrimSpace(in.Content))) < 1 || len([]rune(in.Content)) > 2000 {
		return fail(400, "INVALID_CONTENT", "记忆正文需要1至2000字符")
	}
	if len(in.Sources) > 10 {
		return fail(400, "TOO_MANY_SOURCES", "最多关联10项来源")
	}
	if !proposal && !in.Confirmed {
		return fail(409, "CONFIRMATION_REQUIRED", "长期记忆须由本人明确确认")
	}
	if proposal && in.Confirmed {
		return fail(400, "PROPOSAL_NOT_CONFIRMED", "建议草稿不能自动标为已确认")
	}
	if in.Category == "HISTORICAL_FEEDBACK" && (len(in.Sources) == 0 || !proposal && !in.AllowHistoryReuse) {
		return fail(409, "HISTORY_CONSENT_REQUIRED", "历史反馈须关联来源并明确同意再次使用")
	}
	return nil
}
func (s *Service) validateSources(ctx context.Context, owner string, refs []SourceRef) error {
	if len(refs) > 0 && s.Sources == nil {
		return fail(503, "SOURCE_ACCESS_UNAVAILABLE", "来源权限接口尚未配置")
	}
	seen := map[string]bool{}
	for _, ref := range refs {
		if ref.Kind != "INTERVIEW" && ref.Kind != "RESUME_VERSION" && ref.Kind != "PRACTICE_FEEDBACK" {
			return fail(400, "INVALID_SOURCE_KIND", "记忆来源类型无效")
		}
		if ref.ID == "" || len(ref.ID) > 96 || len(ref.TurnID) > 96 || ref.Version < 1 {
			return fail(400, "INVALID_SOURCE", "记忆来源须包含固定版本")
		}
		key := ref.Kind + ":" + ref.ID + ":" + ref.TurnID
		if seen[key] {
			return fail(400, "DUPLICATE_SOURCE", "来源不可重复")
		}
		seen[key] = true
		if err := s.Sources.ValidateMemorySource(ctx, owner, ref); err != nil {
			return fail(403, "SOURCE_REVOKED", "来源已撤回、删除、版本不符或无权使用")
		}
	}
	return nil
}

func (s *Service) Create(ctx context.Context, owner string, in Input, proposal bool) (json.RawMessage, error) {
	if err := validateInput(in, proposal); err != nil {
		return nil, err
	}
	if err := s.validateSources(ctx, owner, in.Sources); err != nil {
		return nil, err
	}
	action := "create"
	if proposal {
		action = "propose"
	}
	return s.commandSources(ctx, owner, in.RequestID, action, in, in.Sources, func(tx *sql.Tx) (any, error) {
		id := outbox.NewID("memory")
		state := "ACTIVE"
		var confirmed any
		if proposal {
			state = "PROPOSED"
		} else {
			confirmed = "confirmed"
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO memory_entries(id,owner_id,category,content,state,confirmed_at,allow_history_reuse) VALUES(?,?,?,?,?,IF(? IS NULL,NULL,UTC_TIMESTAMP(6)),?)`, id, owner, in.Category, in.Content, state, confirmed, in.AllowHistoryReuse)
		if err != nil {
			return nil, err
		}
		for _, ref := range in.Sources {
			if _, err = tx.ExecContext(ctx, `INSERT INTO memory_sources(entry_id,source_kind,source_id,source_version,turn_id) VALUES(?,?,?,?,?)`, id, ref.Kind, ref.ID, ref.Version, ref.TurnID); err != nil {
				return nil, err
			}
		}
		return entry(ctx, tx, owner, id, false)
	})
}

func (s *Service) Update(ctx context.Context, owner, id string, in Input) (json.RawMessage, error) {
	current, err := s.Get(ctx, owner, id)
	if err != nil {
		return nil, err
	}
	if current.State != "ACTIVE" && current.State != "PROPOSED" {
		return nil, fail(409, "MEMORY_INACTIVE", "已失效或删除的记忆不可改写")
	}
	if in.Category != "" && in.Category != current.Category {
		return nil, fail(409, "CATEGORY_FROZEN", "来源与类别不能通过编辑改写")
	}
	if len(in.Sources) > 0 {
		return nil, fail(400, "SOURCES_FROZEN", "编辑不接受替换来源")
	}
	in.Category = current.Category
	in.Sources = current.Sources
	proposal := current.State == "PROPOSED"
	if proposal {
		in.Confirmed = false
	}
	if err = validateInput(in, proposal); err != nil {
		return nil, err
	}
	if err = s.validateSources(ctx, owner, in.Sources); err != nil {
		return nil, err
	}
	return s.commandSources(ctx, owner, in.RequestID, "update:"+id, in, in.Sources, func(tx *sql.Tx) (any, error) {
		v, err := entry(ctx, tx, owner, id, true)
		if err != nil {
			return nil, err
		}
		if v.Version != in.ExpectedVersion {
			return nil, fail(409, "VERSION_CONFLICT", "记忆已更新，请刷新后重试")
		}
		if v.State != current.State {
			return nil, fail(409, "STATE_CONFLICT", "记忆状态已改变")
		}
		if _, err = tx.ExecContext(ctx, `UPDATE memory_entries SET content=?,allow_history_reuse=?,version=version+1,updated_at=UTC_TIMESTAMP(6) WHERE id=?`, in.Content, in.AllowHistoryReuse, id); err != nil {
			return nil, err
		}
		return entry(ctx, tx, owner, id, false)
	})
}

func (s *Service) Transition(ctx context.Context, owner, id, action string, in Command) (json.RawMessage, error) {
	current, err := s.Get(ctx, owner, id)
	if err != nil {
		return nil, err
	}
	if action == "accept" {
		if !in.Confirmed {
			return nil, fail(409, "CONFIRMATION_REQUIRED", "须由本人明确确认长期保存")
		}
		if err = s.validateSources(ctx, owner, current.Sources); err != nil {
			return nil, err
		}
		if current.Category == "HISTORICAL_FEEDBACK" && !in.AllowHistoryReuse {
			return nil, fail(409, "HISTORY_CONSENT_REQUIRED", "须明确同意历史反馈再次使用")
		}
	}
	var refs []SourceRef
	if action == "accept" {
		refs = current.Sources
	}
	return s.commandSources(ctx, owner, in.RequestID, action+":"+id, in, refs, func(tx *sql.Tx) (any, error) {
		v, err := entry(ctx, tx, owner, id, true)
		if err != nil {
			return nil, err
		}
		if v.Version != in.ExpectedVersion {
			return nil, fail(409, "VERSION_CONFLICT", "记忆已更新，请刷新后重试")
		}
		switch action {
		case "accept":
			if v.State != "PROPOSED" {
				return nil, fail(409, "STATE_CONFLICT", "仅可确认待审核建议")
			}
			content := v.Content
			if in.Content != "" {
				content = in.Content
			}
			if len([]rune(strings.TrimSpace(content))) < 1 || len([]rune(content)) > 2000 {
				return nil, fail(400, "INVALID_CONTENT", "记忆正文需要1至2000字符")
			}
			_, err = tx.ExecContext(ctx, `UPDATE memory_entries SET state='ACTIVE',content=?,confirmed_at=UTC_TIMESTAMP(6),allow_history_reuse=?,version=version+1,updated_at=UTC_TIMESTAMP(6) WHERE id=?`, content, in.AllowHistoryReuse, id)
		case "reject":
			if v.State != "PROPOSED" {
				return nil, fail(409, "STATE_CONFLICT", "仅可忽略待审核建议")
			}
			_, err = tx.ExecContext(ctx, `UPDATE memory_entries SET state='REJECTED',content='',version=version+1,updated_at=UTC_TIMESTAMP(6) WHERE id=?`, id)
		case "delete":
			if v.State == "DELETED" {
				return v, nil
			}
			_, err = tx.ExecContext(ctx, `UPDATE memory_entries SET state='DELETED',content='',version=version+1,updated_at=UTC_TIMESTAMP(6) WHERE id=?`, id)
		default:
			return nil, fail(400, "INVALID_ACTION", "记忆操作无效")
		}
		if err != nil {
			return nil, err
		}
		if action == "delete" || action == "reject" {
			redactedState := "DELETED"
			if action == "reject" {
				redactedState = "REJECTED"
			}
			if _, err = tx.ExecContext(ctx, `UPDATE memory_requests SET response=JSON_OBJECT('id',?,'state',?) WHERE actor_id=? AND JSON_UNQUOTE(JSON_EXTRACT(response,'$.id'))=?`, id, redactedState, owner, id); err != nil {
				return nil, err
			}
		}
		return entry(ctx, tx, owner, id, false)
	})
}

func (s *Service) List(ctx context.Context, owner string, proposals bool) ([]Entry, error) {
	state := "ACTIVE"
	if proposals {
		state = "PROPOSED"
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id FROM memory_entries WHERE owner_id=? AND state=? ORDER BY created_at DESC LIMIT 100`, owner, state)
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
	rows.Close()
	if err = rows.Err(); err != nil {
		return nil, err
	}
	items := []Entry{}
	for _, id := range ids {
		v, err := s.Get(ctx, owner, id)
		if err != nil {
			return nil, err
		}
		items = append(items, *v)
	}
	return items, nil
}

// ActiveForModel never returns proposals, withdrawn history or a memory whose
// source authorization cannot currently be verified. Callers supply trusted user
// identity, never one generated by a model or taken from request JSON.
func (s *Service) ActiveForModel(ctx context.Context, owner string) ([]Entry, error) {
	items, err := s.List(ctx, owner, false)
	if err != nil {
		return nil, err
	}
	usable := []Entry{}
	for _, item := range items {
		if item.State == "ACTIVE" && item.ConfirmedAt != nil && (item.Category != "HISTORICAL_FEEDBACK" || item.AllowHistoryReuse) {
			usable = append(usable, item)
		}
	}
	return usable, nil
}

func (s *Service) InvalidateSource(ctx context.Context, owner, kind, id string) error {
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = InvalidateSourceTx(ctx, tx, owner, kind, id); err != nil {
		return err
	}
	return tx.Commit()
}

// InvalidateSourceTx is the transaction-bound form used by source owners when
// they revoke or delete a source. Keeping this on the same *sql.Tx means the
// source tombstone and removal of derived memory/receipt plaintext commit (or
// roll back) together; a second connection could otherwise race a source
// deletion and leave a stale copy visible.
func InvalidateSourceTx(ctx context.Context, tx *sql.Tx, owner, kind, id string) error {
	if tx == nil || owner == "" || kind == "" || id == "" {
		return fail(400, "INVALID_SOURCE", "失效来源需要完整的事务、所有者、类型和标识")
	}
	// Responses are private derived copies too; source removal cannot leave
	// plaintext behind in an idempotency receipt available for replay. Lock
	// receipts before derived rows, matching the normal command lock order.
	_, err := tx.ExecContext(ctx, `UPDATE memory_requests SET response=JSON_OBJECT('state','INVALIDATED') WHERE actor_id=? AND JSON_CONTAINS(JSON_EXTRACT(response,'$.sources'),JSON_OBJECT('kind',?,'id',?))`, owner, kind, id)
	if err != nil {
		return err
	}
	if kind == "INTERVIEW" {
		if _, err = tx.ExecContext(ctx, `UPDATE memory_requests SET response=JSON_OBJECT('state','INVALIDATED') WHERE actor_id=? AND JSON_UNQUOTE(JSON_EXTRACT(response,'$.interviewId'))=?`, owner, id); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE memory_entries m JOIN memory_sources s ON s.entry_id=m.id SET m.state='INVALIDATED',m.content='',m.version=m.version+1,m.updated_at=UTC_TIMESTAMP(6) WHERE m.owner_id=? AND s.source_kind=? AND s.source_id=? AND m.state IN ('ACTIVE','PROPOSED')`, owner, kind, id); err != nil {
		return err
	}
	if kind == "INTERVIEW" {
		if _, err = tx.ExecContext(ctx, `UPDATE memory_summaries SET state='INVALIDATED',content='',version=version+1,updated_at=UTC_TIMESTAMP(6) WHERE owner_id=? AND interview_id=? AND state='ACTIVE'`, owner, id); err != nil {
			return err
		}
	}
	return nil
}
