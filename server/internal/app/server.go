package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	codingmodule "careerlab/server/internal/modules/coding"
	"careerlab/server/internal/modules/retrieval"
	"careerlab/server/internal/platform/store"
)

type APIError struct {
	Status  int    `json:"-"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *APIError) Error() string             { return e.Code + ": " + e.Message }
func fail(status int, code, msg string) error { return &APIError{status, code, msg} }

type Config struct {
	DataPath, ServiceToken  string
	DatabaseDSN             string
	MigrationDSN            string
	RegistrationInviteCode  string
	RegistrationInviteCodes []string
	EmailMailer             EmailMailer
	EmailPublicURL          string
	RunMigrations           bool
	AllowedOrigins          []string
	SecureCookies           bool
	Retrieval               *retrieval.Pipeline
}

func (c Config) registrationInvites() []string {
	values := make([]string, 0, len(c.RegistrationInviteCodes)+1)
	if code := strings.TrimSpace(c.RegistrationInviteCode); code != "" {
		values = append(values, code)
	}
	for _, code := range c.RegistrationInviteCodes {
		if code = strings.TrimSpace(code); code != "" {
			values = append(values, code)
		}
	}
	return values
}

type EmailMailer interface {
	Send(context.Context, string, string, string) error
}
type Server struct {
	judge  *codingmodule.Service
	db     stateStore
	cfg    Config
	mux    *http.ServeMux
	rateMu sync.Mutex
	rates  map[string]rateWindow
}
type stateStore interface {
	View(func(Data) error) error
	Update(func(*Data) error) error
}
type rateWindow struct {
	Start time.Time
	Count int
}
type handler func(http.ResponseWriter, *http.Request, *Data, userRecord) (any, error)
type statusResult struct {
	status int
	body   any
}

func withStatus(status int, body any) statusResult { return statusResult{status: status, body: body} }
func New(cfg Config) (*Server, error) {
	var db stateStore
	var err error
	if cfg.DatabaseDSN != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		db, err = openMySQLStore(ctx, cfg.DatabaseDSN, cfg.MigrationDSN, cfg.RunMigrations)
	} else if cfg.DataPath != "" {
		db, err = store.Open(cfg.DataPath, NewData())
	} else {
		return nil, errors.New("MYSQL_DSN is required; file storage is available only to explicitly configured unit tests")
	}
	if err != nil {
		return nil, err
	}
	s := &Server{db: db, cfg: cfg, mux: http.NewServeMux(), rates: map[string]rateWindow{}}
	s.routes()
	return s, nil
}
func (s *Server) Close() {
	if pg, ok := s.db.(*mysqlStore); ok {
		pg.pool.Close()
	}
}
func (s *Server) Pool() *sql.DB {
	if pg, ok := s.db.(*mysqlStore); ok {
		return pg.pool
	}
	return nil
}
func (s *Server) StorageName() string {
	if s.Pool() != nil {
		return "mysql"
	}
	return "atomic-json-development"
}
func (s *Server) view(ctx context.Context, fn func(Data) error) error {
	checked := func(d Data) error {
		if err := maskRetrievalDependencies(ctx, &d); err != nil {
			return err
		}
		return fn(d)
	}
	if pg, ok := s.db.(*mysqlStore); ok {
		return pg.ViewContext(ctx, checked)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return s.db.View(checked)
}
func (s *Server) update(ctx context.Context, fn func(*Data) error) error {
	checked := func(d *Data) error {
		if err := maskRetrievalDependencies(ctx, d); err != nil {
			return err
		}
		return fn(d)
	}
	if pg, ok := s.db.(*mysqlStore); ok {
		return pg.UpdateContext(ctx, checked)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return s.db.Update(checked)
}
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != "GET" && r.Method != "HEAD" {
		if origin := r.Header.Get("Origin"); origin != "" {
			allowed := false
			for _, v := range s.cfg.AllowedOrigins {
				if origin == v {
					allowed = true
				}
			}
			if !allowed {
				writeError(w, fail(403, "ORIGIN_DENIED", "请求来源未获准"))
				return
			}
		}
	}
	s.mux.ServeHTTP(w, r)
}
func (s *Server) route(pattern string, write, internal bool, fn handler) {
	s.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		r = r.WithContext(retrieval.WithPipeline(r.Context(), s.cfg.Retrieval))
		var result any
		action := func(d *Data) error {
			u, err := s.user(r, d)
			if err != nil {
				return err
			}
			if internal && (s.cfg.ServiceToken == "" || !constantEqual(r.Header.Get("X-Service-Token"), s.cfg.ServiceToken)) {
				return fail(403, "SERVICE_AUTH_REQUIRED", "内部服务身份无效")
			}
			result, err = fn(w, r, d, u)
			return err
		}
		var err error
		if write {
			err = s.update(r.Context(), action)
		} else {
			err = s.view(r.Context(), func(d Data) error { return action(&d) })
		}
		if err != nil {
			writeError(w, err)
			return
		}
		status := http.StatusOK
		if wrapped, ok := result.(statusResult); ok {
			status = wrapped.status
			result = wrapped.body
		}
		if result == nil {
			result = map[string]bool{"ok": true}
		}
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(result)
	})
}
func writeError(w http.ResponseWriter, err error) {
	e := &APIError{Status: 500, Code: "STORAGE_ERROR", Message: "存储操作失败，未确认保存"}
	var ae *APIError
	if errors.As(err, &ae) {
		e = ae
	}
	w.WriteHeader(e.Status)
	json.NewEncoder(w).Encode(map[string]any{"error": e})
}
func decode(w http.ResponseWriter, r *http.Request, v any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 10<<20)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(v); err != nil {
		var mb *http.MaxBytesError
		if errors.As(err, &mb) {
			return fail(413, "FILE_TOO_LARGE", "请求最多 10 MiB")
		}
		return fail(400, "INVALID_JSON", "请求必须为有效 JSON")
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return fail(400, "INVALID_JSON", "不允许多个 JSON 对象")
	}
	return nil
}
func (s *Server) allowAuth(r *http.Request) bool {
	s.rateMu.Lock()
	defer s.rateMu.Unlock()
	key := r.RemoteAddr
	if i := strings.LastIndex(key, ":"); i >= 0 {
		key = key[:i]
	}
	bucket := s.rates[key]
	if time.Since(bucket.Start) > time.Minute {
		bucket = rateWindow{Start: time.Now()}
	}
	bucket.Count++
	s.rates[key] = bucket
	return bucket.Count <= 30
}
func (s *Server) routes() {
	s.mux.HandleFunc("GET /api/v1/auth/options", func(w http.ResponseWriter, _ *http.Request) {
		json.NewEncoder(w).Encode(map[string]bool{"emailVerificationEnabled": s.cfg.EmailMailer != nil, "emailPasswordRecoveryEnabled": s.cfg.EmailMailer != nil, "registrationInviteRequired": len(s.cfg.registrationInvites()) > 0})
	})
	s.mux.HandleFunc("GET /api/v1/health", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"status": "ok", "storage": s.StorageName(), "modelConfigured": false, "judgeConfigured": s.JudgeConfigured(), "version": "0.2.0"})
	})
	s.mux.HandleFunc("POST /api/v1/auth/register", s.register)
	s.mux.HandleFunc("POST /api/v1/auth/login", s.login)
	s.mux.HandleFunc("POST /api/v1/auth/recover", s.recoverAccount)
	s.mux.HandleFunc("POST /api/v1/auth/email-verification/request", s.requestEmailVerification)
	s.mux.HandleFunc("POST /api/v1/auth/email-verification/confirm", s.verifyEmail)
	s.mux.HandleFunc("POST /api/v1/auth/password-reset/request", s.requestPasswordReset)
	s.mux.HandleFunc("POST /api/v1/auth/password-reset/confirm", s.resetPasswordWithEmail)
	s.mux.HandleFunc("POST /api/v1/auth/logout", s.logout)
	s.mux.HandleFunc("POST /api/v1/account/recovery-code", s.createRecoveryCode)
	s.mux.HandleFunc("DELETE /api/v1/account", s.deleteAccount)
	s.route("GET /api/v1/me", false, false, func(w http.ResponseWriter, r *http.Request, d *Data, u userRecord) (any, error) {
		return map[string]any{"user": publicUser(u)}, nil
	})
	s.dashboardRoutes()
	s.resumeRoutes()
	s.jobRoutes()
	s.interviewRoutes()
	s.codingRoutes()
	s.taskRoutes()
}
func ownedInterview(d *Data, uid, id string) (*Interview, error) {
	i, ok := d.Interviews[id]
	if !ok || i.OwnerID != uid || i.Deleted {
		return nil, fail(404, "NOT_FOUND", "记录不存在或无权访问")
	}
	return i, nil
}
func expected(i *Interview, v int) error {
	if v != i.Version {
		return fail(409, "VERSION_CONFLICT", fmt.Sprintf("当前版本为 %d，请刷新后重试", i.Version))
	}
	return nil
}
func requestID(v string) error {
	if len(v) < 8 || len(v) > 128 {
		return fail(400, "INVALID_REQUEST_ID", "requestId 需要8至128字符")
	}
	return nil
}
