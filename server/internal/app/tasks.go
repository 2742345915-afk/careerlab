package app

import (
	"net/http"
	"sort"
	"strings"
	"time"
)

// Tasks are created only after the user explicitly accepts or writes an action.
// No model result can silently turn an observation into a long-term user label.
func (s *Server) taskRoutes() {
	s.route("GET /api/v1/tasks", false, false, func(w http.ResponseWriter, r *http.Request, d *Data, u userRecord) (any, error) {
		limit, cursor, paged, err := parsePage(r)
		if err != nil {
			return nil, err
		}
		items := []*Task{}
		for _, task := range d.Tasks {
			if task.OwnerID == u.ID && isAfterPageCursor(task.CreatedAt, task.ID, cursor) {
				items = append(items, task)
			}
		}
		sort.Slice(items, func(i, j int) bool {
			if items[i].CreatedAt.Equal(items[j].CreatedAt) {
				return items[i].ID > items[j].ID
			}
			return items[i].CreatedAt.After(items[j].CreatedAt)
		})
		if paged {
			var nextCursor string
			if len(items) > limit {
				last := items[limit-1]
				nextCursor = encodePageCursor(last.CreatedAt, last.ID)
				items = items[:limit]
			}
			return map[string]any{"items": items, "nextCursor": nextCursor}, nil
		}
		return map[string]any{"items": items}, nil
	})
	s.route("POST /api/v1/tasks", true, false, func(w http.ResponseWriter, r *http.Request, d *Data, u userRecord) (any, error) {
		var b struct{ Text, InterviewID string }
		if err := decode(w, r, &b); err != nil {
			return nil, err
		}
		if strings.TrimSpace(b.Text) == "" || len([]rune(b.Text)) > 500 {
			return nil, fail(400, "INVALID_TASK", "待办需要1至500字符的具体动作")
		}
		if b.InterviewID != "" {
			if _, err := ownedInterview(d, u.ID, b.InterviewID); err != nil {
				return nil, err
			}
		}
		task := &Task{ID: id("task"), OwnerID: u.ID, Text: strings.TrimSpace(b.Text), InterviewID: b.InterviewID, Version: 1, CreatedAt: time.Now().UTC()}
		d.Tasks[task.ID] = task
		return withStatus(http.StatusCreated, task), nil
	})
	s.route("POST /api/v1/tasks/{id}", true, false, func(w http.ResponseWriter, r *http.Request, d *Data, u userRecord) (any, error) {
		task := d.Tasks[r.PathValue("id")]
		if task == nil || task.OwnerID != u.ID {
			return nil, fail(404, "NOT_FOUND", "待办不存在或无权访问")
		}
		var b struct {
			Done            *bool
			Text            *string
			ExpectedVersion int
		}
		if err := decode(w, r, &b); err != nil {
			return nil, err
		}
		if b.ExpectedVersion != 0 && b.ExpectedVersion != task.Version {
			return nil, fail(409, "VERSION_CONFLICT", "待办已变更，请刷新后重试")
		}
		if b.Done == nil && b.Text == nil {
			return nil, fail(400, "INVALID_TASK", "需要待办内容或完成状态")
		}
		if b.Text != nil {
			if strings.TrimSpace(*b.Text) == "" || len([]rune(*b.Text)) > 500 {
				return nil, fail(400, "INVALID_TASK", "待办需要1至500字符")
			}
			task.Text = strings.TrimSpace(*b.Text)
		}
		if b.Done != nil {
			task.Done = *b.Done
		}
		task.Version++
		return task, nil
	})
	s.route("DELETE /api/v1/tasks/{id}", true, false, func(w http.ResponseWriter, r *http.Request, d *Data, u userRecord) (any, error) {
		task := d.Tasks[r.PathValue("id")]
		if task == nil || task.OwnerID != u.ID {
			return nil, fail(404, "NOT_FOUND", "待办不存在或无权访问")
		}
		delete(d.Tasks, task.ID)
		return nil, nil
	})
}
