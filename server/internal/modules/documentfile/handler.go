package documentfile

import (
	"context"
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

// The runtime owns Origin/CSRF checks. No admin capability or service token can
// replace the authenticated source owner. At most two bounded uploads decode
// at once in this process; no multipart spill-to-disk or temporary public URL.
func New(db *sql.DB, authenticate func(*http.Request) (string, error)) http.Handler {
	s := &Service{DB: db}
	mux := http.NewServeMux()
	uploads := make(chan struct{}, 2)
	downloads := make(chan struct{}, 4)
	wrap := func(fn func(context.Context, string, http.ResponseWriter, *http.Request) error) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			owner, err := authenticate(r)
			if err != nil || owner == "" {
				writeError(w, fail(401, "UNAUTHENTICATED", "请先登录"))
				return
			}
			ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
			defer cancel()
			if err = fn(ctx, owner, w, r); err != nil {
				writeError(w, err)
			}
		}
	}
	mux.HandleFunc("POST /api/v1/resumes/{id}/file", wrap(func(ctx context.Context, owner string, w http.ResponseWriter, r *http.Request) error {
		select {
		case uploads <- struct{}{}:
			defer func() { <-uploads }()
		default:
			return fail(429, "FILE_STORE_BUSY", "原文件上传繁忙，请稍后重试")
		}
		kind, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if kind != "application/json" {
			return fail(415, "INVALID_CONTENT_TYPE", "原文件上传需要application/json")
		}
		r.Body = http.MaxBytesReader(w, r.Body, MaxJSONBytes)
		defer r.Body.Close()
		d := json.NewDecoder(r.Body)
		d.DisallowUnknownFields()
		var in UploadInput
		if err := d.Decode(&in); err != nil {
			var limit *http.MaxBytesError
			if errors.As(err, &limit) {
				return fail(413, "FILE_TOO_LARGE", "原文件请求最多14 MiB，文件最多10 MiB")
			}
			return fail(400, "INVALID_JSON", "请求字段或JSON格式无效")
		}
		if err := d.Decode(new(any)); err != io.EOF {
			var limit *http.MaxBytesError
			if errors.As(err, &limit) {
				return fail(413, "FILE_TOO_LARGE", "原文件请求过大")
			}
			return fail(400, "INVALID_JSON", "请求包含多余内容")
		}
		m, replayed, err := s.Put(ctx, owner, r.PathValue("id"), in)
		if err != nil {
			return err
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		if !replayed {
			w.WriteHeader(http.StatusCreated)
		}
		return json.NewEncoder(w).Encode(map[string]any{"file": m, "replayed": replayed})
	}))
	mux.HandleFunc("GET /api/v1/resumes/{id}/file", wrap(func(ctx context.Context, owner string, w http.ResponseWriter, r *http.Request) error {
		m, err := s.Get(ctx, owner, r.PathValue("id"))
		if err != nil {
			return err
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		return json.NewEncoder(w).Encode(m)
	}))
	mux.HandleFunc("GET /api/v1/resumes/{id}/file/content", wrap(func(ctx context.Context, owner string, w http.ResponseWriter, r *http.Request) error {
		select {
		case downloads <- struct{}{}:
			defer func() { <-downloads }()
		default:
			return fail(429, "FILE_STORE_BUSY", "原文件下载繁忙，请稍后重试")
		}
		m, body, err := s.Open(ctx, owner, r.PathValue("id"))
		if err != nil {
			return err
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": m.Filename}))
		w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
		w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		// Once bytes start, a disconnected client must not receive a second JSON
		// response appended to a partial download.
		_, _ = w.Write(body)
		return nil
	}))
	mux.HandleFunc("DELETE /api/v1/resumes/{id}/file", wrap(func(ctx context.Context, owner string, w http.ResponseWriter, r *http.Request) error {
		if err := s.Delete(ctx, owner, r.PathValue("id")); err != nil {
			return err
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		return json.NewEncoder(w).Encode(map[string]any{"status": "DELETED", "accessRevoked": true, "onlineFileCleared": true})
	}))
	return mux
}

func writeError(w http.ResponseWriter, err error) {
	e := &Error{503, "FILE_STORE_UNAVAILABLE", "原文件存储暂不可用"}
	var known *Error
	if errors.As(err, &known) {
		e = known
	} else if errors.Is(err, account.ErrUnauthenticated) {
		e = &Error{401, "UNAUTHENTICATED", "请先登录"}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(e.Status)
	json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": e.Code, "message": e.Message}})
}
