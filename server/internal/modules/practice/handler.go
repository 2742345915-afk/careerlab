package practice

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"careerlab/server/internal/modules/notification"
)

type Authenticate func(*http.Request) (string, error)

// New supplies real MySQL-backed practice routes. Identity is resolved by
// the account module; JSON userId/organizerId fields are never accepted.
func New(pool *sql.DB, authenticate func(*http.Request) (string, error), sources ...SourceAccess) http.Handler {
	mux := http.NewServeMux()
	s := &Service{Pool: pool}
	if len(sources) > 0 {
		s.Sources = sources[0]
	}
	type endpoint func(context.Context, string, *http.Request) (any, error)
	wrap := func(fn endpoint) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			if pool == nil {
				writeError(w, fail(503, "DATABASE_REQUIRED", "共练需配置MySQL数据库"))
				return
			}
			actor, err := authenticate(r)
			if err != nil || actor == "" {
				writeError(w, fail(401, "UNAUTHENTICATED", "请先登录"))
				return
			}
			ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
			defer cancel()
			result, err := fn(ctx, actor, r)
			if err != nil {
				writeError(w, err)
				return
			}
			json.NewEncoder(w).Encode(result)
		}
	}
	decode := func(r *http.Request, dst any) error {
		d := json.NewDecoder(io.LimitReader(r.Body, 32*1024+1))
		d.DisallowUnknownFields()
		if err := d.Decode(dst); err != nil {
			return fail(400, "INVALID_JSON", "请求字段或JSON格式无效")
		}
		if err := d.Decode(new(any)); err != io.EOF {
			return fail(400, "INVALID_JSON", "请求包含多余内容")
		}
		return nil
	}
	mux.HandleFunc("GET /api/v1/practices", wrap(func(ctx context.Context, actor string, r *http.Request) (any, error) {
		limit, cursor, paged, err := parseSessionPage(r)
		if err != nil {
			return nil, err
		}
		items, more, err := s.ListPage(ctx, actor, cursor, limit)
		if err != nil || !paged {
			return map[string]any{"items": items}, err
		}
		nextCursor := ""
		if more && len(items) > 0 {
			last := items[len(items)-1]
			nextCursor = encodeSessionCursor(last.StartsAt, last.ID)
		}
		return map[string]any{"items": items, "nextCursor": nextCursor}, nil
	}))
	mux.HandleFunc("POST /api/v1/practices", wrap(func(ctx context.Context, actor string, r *http.Request) (any, error) {
		var in CreateInput
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		return s.Create(ctx, actor, in)
	}))
	mux.HandleFunc("GET /api/v1/practices/{id}", wrap(func(ctx context.Context, actor string, r *http.Request) (any, error) {
		return s.Get(ctx, actor, r.PathValue("id"))
	}))
	mux.HandleFunc("PUT /api/v1/practices/{id}", wrap(func(ctx context.Context, actor string, r *http.Request) (any, error) {
		var in UpdateInput
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		return s.Update(ctx, actor, r.PathValue("id"), in)
	}))
	mutations := map[string]func(context.Context, string, string, Command) (json.RawMessage, error){"publish": s.Publish, "cancel": s.Cancel, "register": s.Register, "cancel-registration": s.CancelRegistration, "finish": s.Finish}
	for path, operation := range mutations {
		op := operation
		mux.HandleFunc("POST /api/v1/practices/{id}/"+path, wrap(func(ctx context.Context, actor string, r *http.Request) (any, error) {
			var in Command
			if err := decode(r, &in); err != nil {
				return nil, err
			}
			return op(ctx, actor, r.PathValue("id"), in)
		}))
	}
	mux.HandleFunc("POST /api/v1/practices/{id}/reopen", wrap(func(ctx context.Context, actor string, r *http.Request) (any, error) {
		var in ReopenInput
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		return s.Reopen(ctx, actor, r.PathValue("id"), in)
	}))
	mux.HandleFunc("POST /api/v1/practices/{id}/attendance", wrap(func(ctx context.Context, actor string, r *http.Request) (any, error) {
		var in AttendanceInput
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		return s.Attendance(ctx, actor, r.PathValue("id"), in)
	}))
	mux.HandleFunc("GET /api/v1/practices/{id}/participants", wrap(func(ctx context.Context, actor string, r *http.Request) (any, error) {
		items, err := s.Participants(ctx, actor, r.PathValue("id"))
		return map[string]any{"items": items}, err
	}))
	mux.HandleFunc("GET /api/v1/practices/{id}/feedback", wrap(func(ctx context.Context, actor string, r *http.Request) (any, error) {
		items, err := s.Feedbacks(ctx, actor, r.PathValue("id"))
		return map[string]any{"items": items}, err
	}))
	mux.HandleFunc("PUT /api/v1/practices/{id}/feedback", wrap(func(ctx context.Context, actor string, r *http.Request) (any, error) {
		var in FeedbackInput
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		return s.SaveFeedback(ctx, actor, r.PathValue("id"), in)
	}))
	for _, action := range []string{"submit", "withdraw"} {
		a := action
		mux.HandleFunc("POST /api/v1/practices/{id}/feedback/{feedbackId}/"+action, wrap(func(ctx context.Context, actor string, r *http.Request) (any, error) {
			var in Command
			if err := decode(r, &in); err != nil {
				return nil, err
			}
			return s.FeedbackCommand(ctx, actor, r.PathValue("id"), r.PathValue("feedbackId"), a, in)
		}))
	}
	mux.HandleFunc("GET /api/v1/practices/{id}/shares", wrap(func(ctx context.Context, actor string, r *http.Request) (any, error) {
		items, err := s.Shares(ctx, actor, r.PathValue("id"))
		return map[string]any{"items": items}, err
	}))
	mux.HandleFunc("POST /api/v1/practices/{id}/shares", wrap(func(ctx context.Context, actor string, r *http.Request) (any, error) {
		var in ShareInput
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		return s.SetShare(ctx, actor, r.PathValue("id"), in)
	}))
	mux.HandleFunc("POST /api/v1/practices/{id}/shares/{shareId}/revoke", wrap(func(ctx context.Context, actor string, r *http.Request) (any, error) {
		var in Command
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		return s.RevokeShare(ctx, actor, r.PathValue("id"), r.PathValue("shareId"), in)
	}))
	mux.HandleFunc("GET /api/v1/practices/{id}/shares/{shareId}/content", wrap(func(ctx context.Context, actor string, r *http.Request) (any, error) {
		return s.SharedContent(ctx, actor, r.PathValue("id"), r.PathValue("shareId"))
	}))
	mux.Handle("/api/v1/notifications", notification.New(pool, authenticate))
	mux.Handle("/api/v1/notifications/", notification.New(pool, authenticate))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// All mutation origins are checked by the parent application middleware.
		if !strings.HasPrefix(r.URL.Path, "/api/v1/") {
			http.NotFound(w, r)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func writeError(w http.ResponseWriter, err error) {
	e := &Error{503, "DATABASE_UNAVAILABLE", "操作未确认保存，请稍后重试"}
	var typed *Error
	if errors.As(err, &typed) {
		e = typed
	}
	w.WriteHeader(e.Status)
	json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": e.Code, "message": e.Message}})
}
