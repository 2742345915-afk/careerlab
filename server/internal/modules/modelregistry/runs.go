// Package modelregistry records content-free provenance for actual model calls.
// It does not store prompts, outputs, API keys, resume text, or answer content.
package modelregistry

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"careerlab/server/internal/modules/account"
	"careerlab/server/internal/modules/knowledge"
	"github.com/go-sql-driver/mysql"
)

type Input struct {
	RequestID     string  `json:"requestId"`
	Role          string  `json:"role"`
	Model         string  `json:"model"`
	PromptVersion string  `json:"promptVersion"`
	ParameterHash string  `json:"parameterHash"`
	InputTokens   *int64  `json:"inputTokens"`
	OutputTokens  *int64  `json:"outputTokens"`
	DurationMS    int64   `json:"durationMs"`
	ErrorCode     string  `json:"errorCode"`
	Cost          *string `json:"cost"`
	Currency      string  `json:"currency"`
}
type Run struct {
	Input
	ID        string    `json:"id"`
	OwnerRef  string    `json:"ownerRef"`
	CreatedAt time.Time `json:"createdAt"`
}
type Service struct{ DB *sql.DB }

var digestPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)
var errorPattern = regexp.MustCompile(`^[A-Z0-9_]{1,80}$`)
var costPattern = regexp.MustCompile(`^(0|[1-9][0-9]{0,7})(\.[0-9]{1,8})?$`)
var currencyPattern = regexp.MustCompile(`^[A-Z]{3}$`)

func valid(in Input) bool {
	role := false
	for _, value := range []string{"RESUME", "JOB", "PLAN", "QUESTION", "ASSESSMENT", "PRACTICE"} {
		if in.Role == value {
			role = true
		}
	}
	if !role || len(in.RequestID) < 8 || len(in.RequestID) > 128 || strings.TrimSpace(in.Model) == "" || len(in.Model) > 200 || strings.TrimSpace(in.PromptVersion) == "" || len(in.PromptVersion) > 128 || !digestPattern.MatchString(in.ParameterHash) || in.DurationMS < 0 || in.DurationMS > 3600000 || (in.ErrorCode != "" && !errorPattern.MatchString(in.ErrorCode)) {
		return false
	}
	for _, value := range []*int64{in.InputTokens, in.OutputTokens} {
		if value != nil && (*value < 0 || *value > 10000000000) {
			return false
		}
	}
	if in.Cost == nil {
		return in.Currency == ""
	}
	return costPattern.MatchString(*in.Cost) && currencyPattern.MatchString(in.Currency)
}
func (s *Service) Record(ctx context.Context, owner string, input Input) (Run, bool, error) {
	if owner == "" || !valid(input) {
		return Run{}, false, &knowledge.Error{Status: 400, Code: "INVALID_MODEL_RUN", Message: "模型运行元数据无效；未知用量与费用请留null，不能推算或填写正文"}
	}
	body, err := json.Marshal(input)
	if err != nil {
		return Run{}, false, err
	}
	digest := sha256.Sum256(body)
	hash := hex.EncodeToString(digest[:])
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Run{}, false, err
	}
	defer tx.Rollback()
	if err = account.RequireActiveTx(ctx, tx, owner); err != nil {
		return Run{}, false, err
	}
	id := knowledge.ID("mr")
	_, err = tx.ExecContext(ctx, `INSERT INTO model_runs(id,owner_id,request_id,role,input_hash,payload) VALUES(?,?,?,?,?,?)`, id, owner, input.RequestID, input.Role, hash, body)
	replayed := false
	if err != nil {
		var mysqlError *mysql.MySQLError
		if !errors.As(err, &mysqlError) || mysqlError.Number != 1062 {
			return Run{}, false, err
		}
		var oldHash string
		if err = tx.QueryRowContext(ctx, `SELECT id,input_hash FROM model_runs WHERE owner_id=? AND request_id=? AND role=?`, owner, input.RequestID, input.Role).Scan(&id, &oldHash); err != nil {
			return Run{}, false, err
		}
		if oldHash != hash {
			return Run{}, false, &knowledge.Error{Status: 409, Code: "MODEL_RUN_CONFLICT", Message: "此模型运行标识已记录其他元数据"}
		}
		replayed = true
	}
	var created time.Time
	if err = tx.QueryRowContext(ctx, `SELECT created_at FROM model_runs WHERE id=?`, id).Scan(&created); err != nil {
		return Run{}, false, err
	}
	return Run{Input: input, ID: id, OwnerRef: opaque(owner), CreatedAt: created}, replayed, tx.Commit()
}
func opaque(owner string) string {
	digest := sha256.Sum256([]byte(owner))
	return hex.EncodeToString(digest[:])[:20]
}
func (s *Service) List(ctx context.Context) ([]Run, error) {
	items, _, err := s.ListPage(ctx, 200, time.Time{}, "")
	return items, err
}
func (s *Service) ListPage(ctx context.Context, limit int, before time.Time, beforeID string) ([]Run, bool, error) {
	if limit < 1 || limit > 200 {
		limit = 50
	}
	query := `SELECT id,owner_id,payload,created_at FROM model_runs`
	args := []any{}
	if !before.IsZero() && beforeID != "" {
		query += ` WHERE (created_at < ? OR (created_at = ? AND id < ?))`
		args = append(args, before.UTC(), before.UTC(), beforeID)
	}
	query += ` ORDER BY created_at DESC,id DESC LIMIT ?`
	args = append(args, limit+1)
	rows, err := s.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	items := []Run{}
	for rows.Next() {
		var value Run
		var owner string
		var body []byte
		if err = rows.Scan(&value.ID, &owner, &body, &value.CreatedAt); err != nil {
			return nil, false, err
		}
		if err = json.Unmarshal(body, &value.Input); err != nil {
			return nil, false, err
		}
		value.OwnerRef = opaque(owner)
		items = append(items, value)
	}
	if err = rows.Err(); err != nil {
		return nil, false, err
	}
	hasMore := len(items) > limit
	if hasMore {
		items = items[:limit]
	}
	return items, hasMore, nil
}
func New(db *sql.DB, authenticate func(*http.Request) (string, error), token string) http.Handler {
	mux := http.NewServeMux()
	service := &Service{DB: db}
	mux.HandleFunc("POST /api/v1/internal/model-runs", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		fail := func(status int, code, message string) {
			w.WriteHeader(status)
			json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": code, "message": message}})
		}
		if token == "" || subtle.ConstantTimeCompare([]byte(token), []byte(r.Header.Get("X-Service-Token"))) != 1 {
			fail(403, "SERVICE_AUTH_REQUIRED", "内部服务身份无效")
			return
		}
		owner, err := authenticate(r)
		if err != nil || owner == "" {
			fail(401, "UNAUTHENTICATED", "请先登录")
			return
		}
		if db == nil {
			fail(503, "DATABASE_REQUIRED", "需配置MySQL")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 16384)
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		var input Input
		if err = decoder.Decode(&input); err != nil {
			fail(400, "INVALID_MODEL_RUN", "元数据JSON格式无效")
			return
		}
		if err = decoder.Decode(new(any)); err != io.EOF {
			fail(400, "INVALID_MODEL_RUN", "元数据包含多余内容")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		run, replayed, err := service.Record(ctx, owner, input)
		if err != nil {
			var typed *knowledge.Error
			if errors.Is(err, account.ErrUnauthenticated) {
				fail(401, "UNAUTHENTICATED", "账号已失效，请重新登录")
			} else if errors.As(err, &typed) {
				fail(typed.Status, typed.Code, typed.Message)
			} else {
				fail(503, "MODEL_RUN_UNAVAILABLE", "运行元数据未确认保存")
			}
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"run": run, "replayed": replayed})
	})
	return mux
}
