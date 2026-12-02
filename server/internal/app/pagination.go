package app

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	defaultPageLimit = 50
	maxPageLimit     = 100
)

type pageCursor struct {
	CreatedAt time.Time `json:"createdAt"`
	ID        string    `json:"id"`
}

// parsePage keeps the legacy unbounded response when neither query parameter
// is present. Callers that opt into pagination receive a bounded page.
func parsePage(r *http.Request) (limit int, cursor *pageCursor, enabled bool, err error) {
	if _, decodeErr := url.QueryUnescape(r.URL.RawQuery); decodeErr != nil {
		return 0, nil, true, fail(400, "INVALID_PAGE", "分页参数编码无效")
	}
	query := r.URL.Query()
	limitValue, hasLimit := query["limit"]
	cursorValue, hasCursor := query["cursor"]
	if !hasLimit && !hasCursor {
		return 0, nil, false, nil
	}
	limit = defaultPageLimit
	if hasLimit {
		if len(limitValue) != 1 || strings.TrimSpace(limitValue[0]) == "" {
			return 0, nil, true, fail(400, "INVALID_PAGE", "limit必须是1至100的整数")
		}
		limit, err = strconv.Atoi(limitValue[0])
		if err != nil || limit < 1 || limit > maxPageLimit {
			return 0, nil, true, fail(400, "INVALID_PAGE", "limit必须是1至100的整数")
		}
	}
	if hasCursor {
		if len(cursorValue) != 1 || cursorValue[0] == "" {
			return 0, nil, true, fail(400, "INVALID_PAGE", "cursor无效")
		}
		decoded, decodeErr := base64.RawURLEncoding.DecodeString(cursorValue[0])
		if decodeErr != nil {
			return 0, nil, true, fail(400, "INVALID_PAGE", "cursor无效")
		}
		var value pageCursor
		if json.Unmarshal(decoded, &value) != nil || value.ID == "" || value.CreatedAt.IsZero() {
			return 0, nil, true, fail(400, "INVALID_PAGE", "cursor无效")
		}
		cursor = &value
	}
	return limit, cursor, true, nil
}

func encodePageCursor(createdAt time.Time, id string) string {
	b, _ := json.Marshal(pageCursor{CreatedAt: createdAt.UTC(), ID: id})
	return base64.RawURLEncoding.EncodeToString(b)
}

func isAfterPageCursor(createdAt time.Time, id string, cursor *pageCursor) bool {
	if cursor == nil {
		return true
	}
	createdAt = createdAt.UTC()
	if createdAt.Before(cursor.CreatedAt) {
		return true
	}
	return createdAt.Equal(cursor.CreatedAt) && id < cursor.ID
}
