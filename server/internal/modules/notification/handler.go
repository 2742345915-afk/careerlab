// Package notification owns recipient-only in-app messages. It never treats
// delivery as proof that a user has read an event.
package notification

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"time"
)

type Message struct {
	ID               string     `json:"id"`
	EventID          string     `json:"eventId"`
	Kind             string     `json:"kind"`
	AggregateID      string     `json:"aggregateId"`
	AggregateVersion int        `json:"aggregateVersion"`
	ReadAt           *time.Time `json:"readAt"`
	CreatedAt        time.Time  `json:"createdAt"`
}

func New(pool *sql.DB, authenticate func(*http.Request) (string, error)) http.Handler {
	mux := http.NewServeMux()
	wrap := func(fn func(http.ResponseWriter, *http.Request, string)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			if pool == nil {
				problem(w, 503, "DATABASE_REQUIRED", "通知需配置MySQL数据库")
				return
			}
			uid, err := authenticate(r)
			if err != nil || uid == "" {
				problem(w, 401, "UNAUTHENTICATED", "请先登录")
				return
			}
			ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
			defer cancel()
			fn(w, r.WithContext(ctx), uid)
		}
	}
	mux.HandleFunc("GET /api/v1/notifications", wrap(func(w http.ResponseWriter, r *http.Request, uid string) {
		rows, err := pool.QueryContext(r.Context(), `SELECT id,event_id,kind,aggregate_id,aggregate_version,read_at,created_at FROM notification_notifications WHERE recipient_id=? ORDER BY created_at DESC,id DESC LIMIT 100`, uid)
		if err != nil {
			problem(w, 503, "DATABASE_UNAVAILABLE", "通知暂时不可用")
			return
		}
		defer rows.Close()
		items := []Message{}
		for rows.Next() {
			var m Message
			if err = rows.Scan(&m.ID, &m.EventID, &m.Kind, &m.AggregateID, &m.AggregateVersion, &m.ReadAt, &m.CreatedAt); err != nil {
				problem(w, 503, "DATABASE_UNAVAILABLE", "通知暂时不可用")
				return
			}
			items = append(items, m)
		}
		if rows.Err() != nil {
			problem(w, 503, "DATABASE_UNAVAILABLE", "通知暂时不可用")
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"items": items})
	}))
	mux.HandleFunc("POST /api/v1/notifications/{id}/read", wrap(func(w http.ResponseWriter, r *http.Request, uid string) {
		tag, err := pool.ExecContext(r.Context(), `UPDATE notification_notifications SET read_at=coalesce(read_at,now()) WHERE id=? AND recipient_id=?`, r.PathValue("id"), uid)
		if err != nil {
			problem(w, 503, "DATABASE_UNAVAILABLE", "通知状态未确认保存")
			return
		}
		count, countErr := tag.RowsAffected()
		if countErr != nil {
			problem(w, 503, "DATABASE_UNAVAILABLE", "通知状态未确认保存")
			return
		}
		if count == 0 {
			var exists int
			if err = pool.QueryRowContext(r.Context(), `SELECT 1 FROM notification_notifications WHERE id=? AND recipient_id=?`, r.PathValue("id"), uid).Scan(&exists); err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					problem(w, 404, "NOT_FOUND", "通知不存在或无权访问")
				} else {
					problem(w, 503, "DATABASE_UNAVAILABLE", "通知状态未确认保存")
				}
				return
			}
		}
		json.NewEncoder(w).Encode(map[string]bool{"ok": true})
	}))
	mux.HandleFunc("POST /api/v1/notifications/read-all", wrap(func(w http.ResponseWriter, r *http.Request, uid string) {
		_, err := pool.ExecContext(r.Context(), `UPDATE notification_notifications SET read_at=coalesce(read_at,now()) WHERE recipient_id=?`, uid)
		if err != nil {
			problem(w, 503, "DATABASE_UNAVAILABLE", "通知状态未确认保存")
			return
		}
		json.NewEncoder(w).Encode(map[string]bool{"ok": true})
	}))
	return mux
}

func problem(w http.ResponseWriter, status int, code, message string) {
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": code, "message": message}})
}
