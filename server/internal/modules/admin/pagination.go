package admin

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"careerlab/server/internal/modules/knowledge"
)

const (
	defaultPageLimit = 50
	maxPageLimit     = 100
)

// pageCursor is shared by operator lists. Time/id is used for descending
// audit-like tables; user/capability is used for the grants table.
type pageCursor struct {
	Time       time.Time `json:"time,omitempty"`
	ID         string    `json:"id,omitempty"`
	User       string    `json:"user,omitempty"`
	Capability string    `json:"capability,omitempty"`
}

func parsePage(r *http.Request, grantList bool) (limit int, cursor *pageCursor, paged bool, err error) {
	if _, decodeErr := url.QueryUnescape(r.URL.RawQuery); decodeErr != nil {
		return 0, nil, true, pageError("分页参数编码无效")
	}
	query := r.URL.Query()
	limitValues, hasLimit := query["limit"]
	cursorValues, hasCursor := query["cursor"]
	if !hasLimit && !hasCursor {
		return 0, nil, false, nil
	}
	limit = defaultPageLimit
	if hasLimit {
		if len(limitValues) != 1 || strings.TrimSpace(limitValues[0]) == "" {
			return 0, nil, true, pageError("limit必须是1至100的整数")
		}
		limit, err = strconv.Atoi(limitValues[0])
		if err != nil || limit < 1 || limit > maxPageLimit {
			return 0, nil, true, pageError("limit必须是1至100的整数")
		}
	}
	if hasCursor {
		if len(cursorValues) != 1 || cursorValues[0] == "" || len(cursorValues[0]) > 2048 {
			return 0, nil, true, pageError("cursor无效")
		}
		decoded, decodeErr := base64.RawURLEncoding.DecodeString(cursorValues[0])
		if decodeErr != nil {
			return 0, nil, true, pageError("cursor无效")
		}
		var value pageCursor
		if json.Unmarshal(decoded, &value) != nil {
			return 0, nil, true, pageError("cursor无效")
		}
		validTime := !value.Time.IsZero() && value.ID != "" && len(value.ID) <= 128 && value.User == "" && value.Capability == ""
		validGrant := value.Time.IsZero() && value.ID == "" && value.User != "" && len(value.User) <= 96 && value.Capability != "" && len(value.Capability) <= 64
		if (grantList && !validGrant) || (!grantList && !validTime) {
			return 0, nil, true, pageError("cursor无效")
		}
		cursor = &value
	}
	return limit, cursor, true, nil
}

func pageError(message string) error {
	return &knowledge.Error{Status: 400, Code: "INVALID_PAGE", Message: message}
}

func encodeTimeCursor(value time.Time, id string) string {
	data, _ := json.Marshal(pageCursor{Time: value.UTC(), ID: id})
	return base64.RawURLEncoding.EncodeToString(data)
}

func encodeGrantCursor(user, capability string) string {
	data, _ := json.Marshal(pageCursor{User: user, Capability: capability})
	return base64.RawURLEncoding.EncodeToString(data)
}
