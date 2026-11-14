package memory

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"
)

func New(db *sql.DB, authenticate func(*http.Request) (string, error), sourcePort SourceAccess) http.Handler {
	mux := http.NewServeMux()
	s := &Service{DB: db, Sources: sourcePort}
	type endpoint func(context.Context, string, *http.Request) (any, error)
	wrap := func(fn endpoint) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			if db == nil {
				problem(w, fail(503, "DATABASE_REQUIRED", "记忆需配置MySQL数据库"))
				return
			}
			owner, err := authenticate(r)
			if err != nil || owner == "" {
				problem(w, fail(401, "UNAUTHENTICATED", "请先登录"))
				return
			}
			ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
			defer cancel()
			value, err := fn(ctx, owner, r)
			if err != nil {
				problem(w, err)
				return
			}
			json.NewEncoder(w).Encode(value)
		}
	}
	decode := func(r *http.Request, dst any) error {
		d := json.NewDecoder(io.LimitReader(r.Body, 65537))
		d.DisallowUnknownFields()
		if err := d.Decode(dst); err != nil {
			return fail(400, "INVALID_JSON", "请求字段或JSON格式无效")
		}
		if err := d.Decode(new(any)); err != io.EOF {
			return fail(400, "INVALID_JSON", "请求包含多余内容")
		}
		return nil
	}
	mux.HandleFunc("GET /api/v1/memory", wrap(func(ctx context.Context, owner string, r *http.Request) (any, error) {
		items, err := s.List(ctx, owner, false)
		return map[string]any{"items": items}, err
	}))
	mux.HandleFunc("GET /api/v1/memory/proposals", wrap(func(ctx context.Context, owner string, r *http.Request) (any, error) {
		items, err := s.List(ctx, owner, true)
		return map[string]any{"items": items}, err
	}))
	for _, path := range []string{"/api/v1/memory", "/api/v1/memory/proposals"} {
		proposal := path == "/api/v1/memory/proposals"
		mux.HandleFunc("POST "+path, wrap(func(ctx context.Context, owner string, r *http.Request) (any, error) {
			var in Input
			if err := decode(r, &in); err != nil {
				return nil, err
			}
			return s.Create(ctx, owner, in, proposal)
		}))
	}
	mux.HandleFunc("GET /api/v1/memory/{id}", wrap(func(ctx context.Context, owner string, r *http.Request) (any, error) {
		return s.Get(ctx, owner, r.PathValue("id"))
	}))
	mux.HandleFunc("PUT /api/v1/memory/{id}", wrap(func(ctx context.Context, owner string, r *http.Request) (any, error) {
		var in Input
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		return s.Update(ctx, owner, r.PathValue("id"), in)
	}))
	for _, action := range []string{"accept", "reject", "delete"} {
		a := action
		mux.HandleFunc("POST /api/v1/memory/{id}/"+action, wrap(func(ctx context.Context, owner string, r *http.Request) (any, error) {
			var in Command
			if err := decode(r, &in); err != nil {
				return nil, err
			}
			return s.Transition(ctx, owner, r.PathValue("id"), a, in)
		}))
	}
	mux.HandleFunc("PUT /api/v1/memory/summaries/{interviewId}", wrap(func(ctx context.Context, owner string, r *http.Request) (any, error) {
		var in SummaryInput
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		return s.SaveSummary(ctx, owner, r.PathValue("interviewId"), in)
	}))
	mux.HandleFunc("GET /api/v1/memory/summaries/{interviewId}", wrap(func(ctx context.Context, owner string, r *http.Request) (any, error) {
		return s.Summary(ctx, owner, r.PathValue("interviewId"))
	}))
	return mux
}
func problem(w http.ResponseWriter, err error) {
	e := &Error{503, "DATABASE_UNAVAILABLE", "操作未确认保存，请稍后重试"}
	var typed *Error
	if errors.As(err, &typed) {
		e = typed
	}
	w.WriteHeader(e.Status)
	json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": e.Code, "message": e.Message}})
}
