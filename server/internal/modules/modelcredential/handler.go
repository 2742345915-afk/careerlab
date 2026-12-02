package modelcredential

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"time"

	"careerlab/server/internal/modules/account"
)

func New(db *sql.DB, authenticate func(*http.Request) (string, error), options Options) http.Handler {
	s := NewService(db, options)
	mux := http.NewServeMux()
	wrap := func(internal bool, fn func(context.Context, string, http.ResponseWriter, *http.Request) error) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Pragma", "no-cache")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			if internal && (options.ServiceToken == "" || subtle.ConstantTimeCompare([]byte(options.ServiceToken), []byte(r.Header.Get("X-Service-Token"))) != 1) {
				writeError(w, fail(403, "SERVICE_AUTH_REQUIRED", "内部服务身份无效"))
				return
			}
			owner, err := authenticate(r)
			if err != nil || owner == "" {
				writeError(w, account.ErrUnauthenticated)
				return
			}
			ctx, stop := context.WithTimeout(r.Context(), 10*time.Second)
			defer stop()
			if err = fn(ctx, owner, w, r); err != nil {
				writeError(w, err)
			}
		}
	}
	mux.HandleFunc("GET /api/v1/me/model-config", wrap(false, func(ctx context.Context, owner string, w http.ResponseWriter, r *http.Request) error {
		out, err := s.Get(ctx, owner)
		if err != nil {
			return err
		}
		return json.NewEncoder(w).Encode(out)
	}))
	mux.HandleFunc("PUT /api/v1/me/model-config", wrap(false, func(ctx context.Context, owner string, w http.ResponseWriter, r *http.Request) error {
		kind, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if kind != "application/json" {
			return fail(415, "INVALID_CONTENT_TYPE", "请使用application/json")
		}
		r.Body = http.MaxBytesReader(w, r.Body, 16*1024)
		defer r.Body.Close()
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		var in PutInput
		if err := decoder.Decode(&in); err != nil {
			return fail(400, "INVALID_INPUT", "密钥配置格式或字段无效")
		}
		if err := decoder.Decode(new(any)); err != io.EOF {
			return fail(400, "INVALID_INPUT", "密钥配置包含多余内容")
		}
		out, err := s.Put(ctx, owner, in)
		if err != nil {
			return err
		}
		return json.NewEncoder(w).Encode(out)
	}))
	mux.HandleFunc("DELETE /api/v1/me/model-config", wrap(false, func(ctx context.Context, owner string, w http.ResponseWriter, r *http.Request) error {
		out, err := s.Delete(ctx, owner)
		if err != nil {
			return err
		}
		return json.NewEncoder(w).Encode(out)
	}))
	mux.HandleFunc("GET /api/v1/internal/me/model-credential", wrap(true, func(ctx context.Context, owner string, w http.ResponseWriter, r *http.Request) error {
		var expected *int64
		if raw, exists := r.URL.Query()["expectedVersion"]; exists {
			if len(raw) != 1 {
				return fail(400, "INVALID_MODEL_VERSION", "密钥版本无效")
			}
			n, err := strconv.ParseInt(raw[0], 10, 64)
			if err != nil || n < 0 || n > maxVersion {
				return fail(400, "INVALID_MODEL_VERSION", "密钥版本无效")
			}
			expected = &n
		}
		out, err := s.Resolve(ctx, owner, expected)
		if err != nil {
			return err
		}
		return json.NewEncoder(w).Encode(out)
	}))
	return mux
}
func writeError(w http.ResponseWriter, err error) {
	e := &Error{503, "MODEL_CONFIG_UNAVAILABLE", "模型密钥存储暂不可用"}
	var known *Error
	if errors.As(err, &known) {
		e = known
	} else if errors.Is(err, account.ErrUnauthenticated) {
		e = &Error{401, "UNAUTHENTICATED", "请先登录"}
	}
	w.WriteHeader(e.Status)
	json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": e.Code, "message": e.Message}})
}
