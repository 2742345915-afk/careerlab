package catalog

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"time"

	"careerlab/server/internal/modules/account"
	planmodule "careerlab/server/internal/modules/interview"
	"careerlab/server/internal/modules/knowledge"
)

type Audit func(context.Context, *sql.Tx, string, string, string, map[string]any) error
type Service struct {
	DB    *sql.DB
	Audit Audit
}

func hash(data []byte) string { value := sha256.Sum256(data); return hex.EncodeToString(value[:]) }
func (s *Service) Create(ctx context.Context, actor string, input Input) (Version, error) {
	if !knownKind(input.Kind) || !bounded(input.Name, 200) || len(input.Payload) == 0 || len(input.Payload) > 65536 {
		return Version{}, fail(400, "INVALID_CATALOG_INPUT", "配置类型、名称无效或配置超过64KiB")
	}
	var object map[string]any
	if err := json.Unmarshal(input.Payload, &object); err != nil || object == nil {
		return Version{}, fail(400, "INVALID_CATALOG_PAYLOAD", "配置需为JSON对象")
	}
	// Drafts may be incomplete. Their body is immutable; corrections create new versions.
	canonical, err := json.Marshal(object)
	if err != nil {
		return Version{}, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Version{}, err
	}
	defer tx.Rollback()
	if err = account.RequireActiveTx(ctx, tx, actor); err != nil {
		return Version{}, err
	}
	id := knowledge.ID("cfg")
	if _, err = tx.ExecContext(ctx, `INSERT INTO catalog_versions(id,kind,name,payload,content_hash,validation,created_by) VALUES(?,?,?,?,?,'[]',?)`, id, input.Kind, input.Name, canonical, hash(canonical), actor); err != nil {
		return Version{}, err
	}
	if err = s.Audit(ctx, tx, actor, "catalog.created", id, map[string]any{"kind": input.Kind, "contentHash": hash(canonical)}); err != nil {
		return Version{}, err
	}
	if err = tx.Commit(); err != nil {
		return Version{}, err
	}
	return s.Get(ctx, id)
}
func (s *Service) Get(ctx context.Context, id string) (Version, error) {
	return load(ctx, s.DB, id, false)
}

type queryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func load(ctx context.Context, q queryer, id string, lock bool) (Version, error) {
	var value Version
	var checks []byte
	suffix := ""
	if lock {
		suffix = " FOR UPDATE"
	}
	err := q.QueryRowContext(ctx, `SELECT v.id,v.kind,v.name,v.state,v.payload,v.content_hash,v.validation,v.created_by,v.created_at,IF(h.active_version_id=v.id,TRUE,FALSE) FROM catalog_versions v JOIN catalog_heads h ON h.kind=v.kind WHERE v.id=?`+suffix, id).Scan(&value.ID, &value.Kind, &value.Name, &value.State, &value.Payload, &value.ContentHash, &checks, &value.CreatedBy, &value.CreatedAt, &value.Active)
	if err == sql.ErrNoRows {
		return value, fail(404, "CATALOG_VERSION_NOT_FOUND", "配置版本不存在")
	}
	if err != nil {
		return value, err
	}
	err = json.Unmarshal(checks, &value.Validation)
	return value, err
}
func (s *Service) List(ctx context.Context, kind string) ([]Version, error) {
	if !knownKind(kind) {
		return nil, fail(400, "INVALID_CATALOG_KIND", "配置类型无效")
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id FROM catalog_versions WHERE kind=? ORDER BY created_at DESC LIMIT 100`, kind)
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
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	items := []Version{}
	for _, id := range ids {
		value, e := s.Get(ctx, id)
		if e != nil {
			return nil, e
		}
		items = append(items, value)
	}
	return items, nil
}

// ListPage returns a bounded descending page while preserving List's
// validation and materialization semantics. Callers encode the returned time
// and ID as an opaque cursor.
func (s *Service) ListPage(ctx context.Context, kind string, limit int, before time.Time, beforeID string) (items []Version, hasMore bool, err error) {
	if !knownKind(kind) {
		return nil, false, fail(400, "INVALID_CATALOG_KIND", "配置类型无效")
	}
	if limit < 1 {
		limit = 1
	}
	query := `SELECT id FROM catalog_versions WHERE kind=?`
	args := []any{kind}
	if !before.IsZero() && beforeID != "" {
		query += ` AND (created_at < ? OR (created_at = ? AND id < ?))`
		args = append(args, before, before, beforeID)
	}
	query += ` ORDER BY created_at DESC,id DESC LIMIT ?`
	args = append(args, limit+1)
	rows, err := s.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	ids := []string{}
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return nil, false, err
		}
		ids = append(ids, id)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return nil, false, err
	}
	if err = rows.Close(); err != nil {
		return nil, false, err
	}
	hasMore = len(ids) > limit
	if hasMore {
		ids = ids[:limit]
	}
	items = make([]Version, 0, len(ids))
	for _, id := range ids {
		value, loadErr := s.Get(ctx, id)
		if loadErr != nil {
			return nil, false, loadErr
		}
		items = append(items, value)
	}
	return items, hasMore, nil
}
func (s *Service) Heads(ctx context.Context) ([]Head, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT kind,active_version_id,revision FROM catalog_heads ORDER BY kind`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Head{}
	for rows.Next() {
		var value Head
		if err = rows.Scan(&value.Kind, &value.ActiveVersionID, &value.Revision); err != nil {
			return nil, err
		}
		items = append(items, value)
	}
	return items, rows.Err()
}
func (s *Service) Validate(ctx context.Context, actor, id string) (Version, error) {
	value, err := s.Get(ctx, id)
	if err != nil {
		return value, err
	}
	checks, err := Validate(value.Kind, value.Payload)
	if err != nil {
		return value, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return value, err
	}
	defer tx.Rollback()
	if err = account.RequireActiveTx(ctx, tx, actor); err != nil {
		return value, err
	}
	value, err = load(ctx, tx, id, true)
	if err != nil {
		return value, err
	}
	if value.State != "DRAFT" && value.State != "VALIDATED" {
		return value, fail(409, "CATALOG_STATE_CONFLICT", "已发布版本不可改写校验状态")
	}
	body, _ := json.Marshal(checks)
	if _, err = tx.ExecContext(ctx, `UPDATE catalog_versions SET state='VALIDATED',validation=?,validated_at=UTC_TIMESTAMP(6) WHERE id=?`, body, id); err != nil {
		return value, err
	}
	if err = s.Audit(ctx, tx, actor, "catalog.validated", id, map[string]any{"kind": value.Kind, "contentHash": value.ContentHash}); err != nil {
		return value, err
	}
	if err = tx.Commit(); err != nil {
		return value, err
	}
	return s.Get(ctx, id)
}

// Activate uses the head revision to make publication/rollback race-safe. Old
// snapshots remain readable for interviews/submissions that already froze them.
func (s *Service) Activate(ctx context.Context, actor, id string, expected int) (Version, error) {
	value, err := s.Get(ctx, id)
	if err != nil {
		return value, err
	}
	if _, err = Validate(value.Kind, value.Payload); err != nil {
		return value, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return value, err
	}
	defer tx.Rollback()
	if err = account.RequireActiveTx(ctx, tx, actor); err != nil {
		return value, err
	}
	var active sql.NullString
	var revision int
	if err = tx.QueryRowContext(ctx, `SELECT active_version_id,revision FROM catalog_heads WHERE kind=? FOR UPDATE`, value.Kind).Scan(&active, &revision); err != nil {
		return value, err
	}
	if revision != expected {
		return value, fail(409, "CATALOG_HEAD_CONFLICT", "当前发布版本已变化，请刷新后重试")
	}
	value, err = load(ctx, tx, id, true)
	if err != nil {
		return value, err
	}
	if value.State != "VALIDATED" && value.State != "PUBLISHED" && value.State != "RETIRED" {
		return value, fail(409, "CATALOG_VALIDATION_REQUIRED", "需先通过服务端校验才能发布")
	}
	if active.Valid && active.String != id {
		if _, err = tx.ExecContext(ctx, `UPDATE catalog_versions SET state='RETIRED' WHERE id=?`, active.String); err != nil {
			return value, err
		}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE catalog_versions SET state='PUBLISHED',published_at=COALESCE(published_at,UTC_TIMESTAMP(6)) WHERE id=?`, id); err != nil {
		return value, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE catalog_heads SET active_version_id=?,revision=revision+1 WHERE kind=?`, id, value.Kind); err != nil {
		return value, err
	}
	if err = s.Audit(ctx, tx, actor, "catalog.activated", id, map[string]any{"kind": value.Kind, "previousVersionId": active.String, "contentHash": value.ContentHash}); err != nil {
		return value, err
	}
	if err = tx.Commit(); err != nil {
		return value, err
	}
	return s.Get(ctx, id)
}
func (s *Service) Deactivate(ctx context.Context, actor, kind string, expected int) error {
	if !knownKind(kind) {
		return fail(400, "INVALID_CATALOG_KIND", "配置类型无效")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = account.RequireActiveTx(ctx, tx, actor); err != nil {
		return err
	}
	var current sql.NullString
	var revision int
	if err = tx.QueryRowContext(ctx, `SELECT active_version_id,revision FROM catalog_heads WHERE kind=? FOR UPDATE`, kind).Scan(&current, &revision); err != nil {
		return err
	}
	if revision != expected {
		return fail(409, "CATALOG_HEAD_CONFLICT", "当前发布版本已变化，请刷新")
	}
	if current.Valid {
		if _, err = tx.ExecContext(ctx, `UPDATE catalog_versions SET state='RETIRED' WHERE id=?`, current.String); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE catalog_heads SET active_version_id=NULL,revision=revision+1 WHERE kind=?`, kind); err != nil {
		return err
	}
	if err = s.Audit(ctx, tx, actor, "catalog.deactivated", current.String, map[string]any{"kind": kind}); err != nil {
		return err
	}
	return tx.Commit()
}
func active(ctx context.Context, q queryer, kind string) (Version, error) {
	var id string
	err := q.QueryRowContext(ctx, `SELECT active_version_id FROM catalog_heads WHERE kind=? AND active_version_id IS NOT NULL`, kind).Scan(&id)
	if err == sql.ErrNoRows {
		return Version{}, nil
	}
	if err != nil {
		return Version{}, err
	}
	return load(ctx, q, id, false)
}
func FreezePlan(ctx context.Context, db *sql.DB, plan planmodule.Plan) (planmodule.Plan, error) {
	if db == nil {
		return plan, nil
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return plan, err
	}
	defer tx.Rollback()
	frozen, err := FreezePlanTx(ctx, tx, plan)
	if err != nil {
		return plan, err
	}
	return frozen, tx.Commit()
}

// FreezePlanTx reuses the caller's business transaction, so no second pool
// connection is needed while the caller holds the core serialization lock.
func FreezePlanTx(ctx context.Context, tx *sql.Tx, plan planmodule.Plan) (planmodule.Plan, error) {
	if tx == nil {
		return plan, nil
	}
	template, err := active(ctx, tx, TemplateKind)
	if err != nil {
		return plan, err
	}
	rubric, err := active(ctx, tx, RubricKind)
	if err != nil {
		return plan, err
	}
	if template.ID != "" {
		if _, err = Validate(template.Kind, template.Payload); err != nil {
			return plan, err
		}
		var config Template
		json.Unmarshal(template.Payload, &config)
		plan.TemplateVersion = template.ID
		plan.FollowUpLimit = config.FollowUpLimit
		for n := range plan.Slots {
			if plan.Slots[n].Stage == "FOUNDATION" {
				plan.Slots[n].Target = config.FoundationTarget
			} else {
				plan.Slots[n].Target = config.ExperienceTarget
			}
		}
	}
	if rubric.ID != "" {
		if _, err = Validate(rubric.Kind, rubric.Payload); err != nil {
			return plan, err
		}
		var config Rubric
		json.Unmarshal(rubric.Payload, &config)
		plan.RubricVersion = rubric.ID
		plan.RubricDimensions = planmodule.CloneRubricDimensions(config.Dimensions)
		plan.StageWeights = config.TextStageWeights
		if plan.CodingEnabled {
			plan.StageWeights = config.CodingStageWeights
		}
	}
	plan.Hash = planmodule.Rehash(plan)
	return plan, nil
}
func ActiveProblem(ctx context.Context, db *sql.DB) (Version, error) {
	if db == nil {
		return Version{}, nil
	}
	return active(ctx, db, ProblemKind)
}
func ActiveProblemTx(ctx context.Context, tx *sql.Tx) (Version, error) {
	if tx == nil {
		return Version{}, nil
	}
	return active(ctx, tx, ProblemKind)
}
func ResolveProblem(ctx context.Context, db *sql.DB, id string) (Problem, error) {
	return resolveProblem(ctx, db, id)
}
func ResolveProblemByID(ctx context.Context, db *sql.DB, versionID, problemID string) (Problem, error) {
	problems, err := resolveProblems(ctx, db, versionID)
	if err != nil {
		return Problem{}, err
	}
	for _, problem := range problems {
		if problem.ProblemID == problemID {
			return problem, nil
		}
	}
	return Problem{}, fail(404, "PROBLEM_VERSION_UNAVAILABLE", "冻结题目不在目录版本中")
}
func ResolveProblemByIDTx(ctx context.Context, tx *sql.Tx, versionID, problemID string) (Problem, error) {
	problems, err := ResolveProblemsTx(ctx, tx, versionID)
	if err != nil {
		return Problem{}, err
	}
	for _, problem := range problems {
		if problem.ProblemID == problemID {
			return problem, nil
		}
	}
	return Problem{}, fail(404, "PROBLEM_VERSION_UNAVAILABLE", "冻结题目不在目录版本中")
}
func ResolveProblemsTx(ctx context.Context, tx *sql.Tx, versionID string) ([]Problem, error) {
	if tx == nil {
		return nil, nil
	}
	return resolveProblems(ctx, tx, versionID)
}

func BuiltInProblems() ([]Problem, error) {
	body, err := json.Marshal(Defaults()[ProblemKind])
	if err != nil {
		return nil, err
	}
	return DecodeProblems(body)
}
func ResolveProblemTx(ctx context.Context, tx *sql.Tx, id string) (Problem, error) {
	return resolveProblem(ctx, tx, id)
}
func resolveProblem(ctx context.Context, db queryer, id string) (Problem, error) {
	problems, err := resolveProblems(ctx, db, id)
	if err != nil {
		return Problem{}, err
	}
	return problems[0], nil
}
func resolveProblems(ctx context.Context, db queryer, id string) ([]Problem, error) {
	value, err := load(ctx, db, id, false)
	if err != nil {
		return nil, err
	}
	if value.Kind != ProblemKind || (value.State != "PUBLISHED" && value.State != "RETIRED") {
		return nil, fail(409, "PROBLEM_VERSION_UNAVAILABLE", "题目版本尚未发布")
	}
	if _, err = Validate(ProblemKind, value.Payload); err != nil {
		return nil, err
	}
	problems, err := DecodeProblems(value.Payload)
	return problems, err
}
