package practice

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
	defaultSessionPageLimit = 50
	maxSessionPageLimit     = 100
)

type sessionCursor struct {
	StartsAt time.Time `json:"startsAt"`
	ID       string    `json:"id"`
}

func parseSessionPage(r *http.Request) (limit int, cursor *sessionCursor, paged bool, err error) {
	if _, decodeErr := url.QueryUnescape(r.URL.RawQuery); decodeErr != nil {
		return 0, nil, true, fail(400, "INVALID_PAGE", "分页参数编码无效")
	}
	query := r.URL.Query()
	limitValues, hasLimit := query["limit"]
	cursorValues, hasCursor := query["cursor"]
	if !hasLimit && !hasCursor {
		return 100, nil, false, nil
	}
	limit = defaultSessionPageLimit
	if hasLimit {
		if len(limitValues) != 1 || strings.TrimSpace(limitValues[0]) == "" {
			return 0, nil, true, fail(400, "INVALID_PAGE", "limit必须是1至100的整数")
		}
		limit, err = strconv.Atoi(limitValues[0])
		if err != nil || limit < 1 || limit > maxSessionPageLimit {
			return 0, nil, true, fail(400, "INVALID_PAGE", "limit必须是1至100的整数")
		}
	}
	if hasCursor {
		if len(cursorValues) != 1 || cursorValues[0] == "" {
			return 0, nil, true, fail(400, "INVALID_PAGE", "cursor无效")
		}
		decoded, decodeErr := base64.RawURLEncoding.DecodeString(cursorValues[0])
		if decodeErr != nil {
			return 0, nil, true, fail(400, "INVALID_PAGE", "cursor无效")
		}
		var value sessionCursor
		if json.Unmarshal(decoded, &value) != nil || value.ID == "" || value.StartsAt.IsZero() {
			return 0, nil, true, fail(400, "INVALID_PAGE", "cursor无效")
		}
		cursor = &value
	}
	return limit, cursor, true, nil
}

func encodeSessionCursor(startsAt time.Time, id string) string {
	data, _ := json.Marshal(sessionCursor{StartsAt: startsAt.UTC(), ID: id})
	return base64.RawURLEncoding.EncodeToString(data)
}
