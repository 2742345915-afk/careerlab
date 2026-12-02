package admin

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"careerlab/server/internal/modules/account"
	"careerlab/server/internal/modules/catalog"
	"careerlab/server/internal/modules/knowledge"
	"careerlab/server/internal/modules/modelregistry"
	"careerlab/server/internal/modules/retrieval"
)

func New(db *sql.DB, authenticate func(*http.Request) (string, error), pipelines ...*retrieval.Pipeline) http.Handler {
	mux := http.NewServeMux()
	service := &Service{DB: db}
	content := knowledge.New(db, service.Require, Audit)
	search := &retrieval.Service{DB: db}
	if len(pipelines) > 0 {
		search.Pipeline = pipelines[0]
	}
	catalogService := &catalog.Service{DB: db, Audit: Audit}
	type endpoint func(context.Context, string, *http.Request) (any, error)
	wrap := func(capability string, fn endpoint) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			if db == nil {
				writeError(w, &knowledge.Error{Status: 503, Code: "DATABASE_REQUIRED", Message: "后台需配置MySQL"})
				return
			}
			actor, err := authenticate(r)
			if err != nil || actor == "" {
				writeError(w, &knowledge.Error{Status: 401, Code: "UNAUTHENTICATED", Message: "请先登录"})
				return
			}
			ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
			defer cancel()
			if capability != "" {
				if err = service.Require(ctx, actor, capability); err != nil {
					writeError(w, err)
					return
				}
			}
			r.Body = http.MaxBytesReader(w, r.Body, 20<<20)
			result, err := fn(ctx, actor, r)
			if err != nil {
				writeError(w, err)
				return
			}
			json.NewEncoder(w).Encode(result)
		}
	}
	mux.HandleFunc("GET /api/v1/admin/capabilities", wrap("", func(ctx context.Context, actor string, r *http.Request) (any, error) {
		rows, err := db.QueryContext(ctx, `SELECT capability FROM admin_grants WHERE user_id=? ORDER BY capability`, actor)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		items := []string{}
		for rows.Next() {
			var cap string
			if err = rows.Scan(&cap); err != nil {
				return nil, err
			}
			items = append(items, cap)
		}
		return map[string]any{"items": items}, rows.Err()
	}))
	mux.HandleFunc("GET /api/v1/admin/catalog", wrap(KnowledgeRead, func(ctx context.Context, actor string, r *http.Request) (any, error) {
		kind := r.URL.Query().Get("kind")
		limit, cursor, paged, err := parsePage(r, false)
		if err != nil {
			return nil, err
		}
		var items []catalog.Version
		nextCursor := ""
		if !paged {
			items, err = catalogService.List(ctx, kind)
		} else {
			var before time.Time
			var beforeID string
			if cursor != nil {
				before, beforeID = cursor.Time, cursor.ID
			}
			var hasMore bool
			items, hasMore, err = catalogService.ListPage(ctx, kind, limit, before, beforeID)
			if err == nil && hasMore && len(items) > 0 {
				last := items[len(items)-1]
				nextCursor = encodeTimeCursor(last.CreatedAt, last.ID)
			}
		}
		if err != nil {
			return nil, err
		}
		heads, err := catalogService.Heads(ctx)
		if err != nil {
			return nil, err
		}
		result := map[string]any{"items": items, "heads": heads, "defaults": catalog.Defaults()}
		if paged {
			result["nextCursor"] = nextCursor
		}
		return result, nil
	}))
	mux.HandleFunc("POST /api/v1/admin/catalog", wrap(CatalogWrite, func(ctx context.Context, actor string, r *http.Request) (any, error) {
		var input catalog.Input
		if err := decode(r, &input); err != nil {
			return nil, err
		}
		return catalogService.Create(ctx, actor, input)
	}))
	mux.HandleFunc("POST /api/v1/admin/catalog/{id}/validate", wrap(CatalogWrite, func(ctx context.Context, actor string, r *http.Request) (any, error) {
		return catalogService.Validate(ctx, actor, r.PathValue("id"))
	}))
	mux.HandleFunc("POST /api/v1/admin/catalog/{id}/activate", wrap(CatalogPublish, func(ctx context.Context, actor string, r *http.Request) (any, error) {
		var input struct {
			ExpectedRevision int `json:"expectedRevision"`
		}
		if err := decode(r, &input); err != nil {
			return nil, err
		}
		return catalogService.Activate(ctx, actor, r.PathValue("id"), input.ExpectedRevision)
	}))
	mux.HandleFunc("POST /api/v1/admin/catalog/reset", wrap(CatalogPublish, func(ctx context.Context, actor string, r *http.Request) (any, error) {
		var input struct {
			Kind             string `json:"kind"`
			ExpectedRevision int    `json:"expectedRevision"`
		}
		if err := decode(r, &input); err != nil {
			return nil, err
		}
		if err := catalogService.Deactivate(ctx, actor, input.Kind, input.ExpectedRevision); err != nil {
			return nil, err
		}
		return map[string]bool{"ok": true}, nil
	}))
	mux.HandleFunc("GET /api/v1/admin/overview", wrap(KnowledgeRead, func(ctx context.Context, actor string, r *http.Request) (any, error) {
		values := map[string]int{}
		for key, query := range map[string]string{"activeSources": `SELECT COUNT(*) FROM knowledge_sources WHERE state='ACTIVE'`, "pendingReview": `SELECT COUNT(*) FROM knowledge_versions WHERE review_status='IN_REVIEW'`, "readyVersions": `SELECT COUNT(*) FROM knowledge_versions v JOIN knowledge_documents d ON d.id=v.document_id JOIN knowledge_sources s ON s.id=d.source_id WHERE d.current_version=v.version AND d.state='ACTIVE' AND s.state='ACTIVE' AND s.allow_storage=TRUE AND (s.valid_from IS NULL OR s.valid_from<=UTC_TIMESTAMP(6)) AND (s.valid_until IS NULL OR s.valid_until>UTC_TIMESTAMP(6)) AND v.review_status='APPROVED' AND v.index_status='READY'`, "failedIndexJobs": `SELECT COUNT(*) FROM knowledge_index_jobs WHERE state='FAILED'`} {
			var count int
			if err := db.QueryRowContext(ctx, query).Scan(&count); err != nil {
				return nil, err
			}
			values[key] = count
		}
		return values, nil
	}))
	mux.HandleFunc("GET /api/v1/admin/model-runs", wrap(AuditRead, func(ctx context.Context, actor string, r *http.Request) (any, error) {
		limit, cursor, paged, err := parsePage(r, false)
		if err != nil {
			return nil, err
		}
		if !paged {
			items, listErr := (&modelregistry.Service{DB: db}).List(ctx)
			return map[string]any{"items": items}, listErr
		}
		var before time.Time
		var beforeID string
		if cursor != nil {
			before, beforeID = cursor.Time, cursor.ID
		}
		items, next, err := (&modelregistry.Service{DB: db}).ListPage(ctx, limit, before, beforeID)
		if err != nil {
			return nil, err
		}
		nextCursor := ""
		if next {
			last := items[len(items)-1]
			nextCursor = encodeTimeCursor(last.CreatedAt, last.ID)
		}
		return map[string]any{"items": items, "nextCursor": nextCursor}, nil
	}))
	mux.HandleFunc("GET /api/v1/admin/sources", wrap(KnowledgeRead, func(ctx context.Context, actor string, r *http.Request) (any, error) {
		limit, cursor, paged, err := parsePage(r, false)
		if err != nil {
			return nil, err
		}
		if !paged {
			items, listErr := content.ListSources(ctx)
			return map[string]any{"items": items}, listErr
		}
		var before time.Time
		var beforeID string
		if cursor != nil {
			before, beforeID = cursor.Time, cursor.ID
		}
		items, hasMore, lastCreatedAt, lastID, err := content.ListSourcesPage(ctx, limit, before, beforeID)
		if err != nil {
			return nil, err
		}
		nextCursor := ""
		if hasMore {
			nextCursor = encodeTimeCursor(lastCreatedAt, lastID)
		}
		return map[string]any{"items": items, "nextCursor": nextCursor}, nil
	}))
	mux.HandleFunc("GET /api/v1/admin/sources/{id}/parse-context", wrap(KnowledgeImport, func(ctx context.Context, actor string, r *http.Request) (any, error) {
		var version int
		var allowModel bool
		err := db.QueryRowContext(ctx, `SELECT version,allow_model FROM knowledge_sources WHERE id=? AND state='ACTIVE' AND allow_storage=TRUE AND (valid_from IS NULL OR valid_from<=UTC_TIMESTAMP(6)) AND (valid_until IS NULL OR valid_until>UTC_TIMESTAMP(6))`, r.PathValue("id")).Scan(&version, &allowModel)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, &knowledge.Error{Status: 403, Code: "SOURCE_UNAVAILABLE", Message: "来源已失效或不允许处理"}
		}
		if err != nil {
			return nil, err
		}
		return map[string]any{"version": version, "allowModel": allowModel}, nil
	}))
	mux.HandleFunc("POST /api/v1/admin/sources", wrap(SourceWrite, func(ctx context.Context, actor string, r *http.Request) (any, error) {
		var input knowledge.SourceInput
		if err := decode(r, &input); err != nil {
			return nil, err
		}
		return content.CreateSource(ctx, actor, input)
	}))
	mux.HandleFunc("PUT /api/v1/admin/sources/{id}", wrap(SourceWrite, func(ctx context.Context, actor string, r *http.Request) (any, error) {
		var input struct {
			knowledge.SourceInput
			ExpectedVersion int `json:"expectedVersion"`
		}
		if err := decode(r, &input); err != nil {
			return nil, err
		}
		return content.UpdateSource(ctx, actor, r.PathValue("id"), input.ExpectedVersion, input.SourceInput)
	}))
	mux.HandleFunc("POST /api/v1/admin/sources/{id}/withdraw", wrap(SourceWrite, func(ctx context.Context, actor string, r *http.Request) (any, error) {
		var input struct {
			ExpectedVersion int `json:"expectedVersion"`
		}
		if err := decode(r, &input); err != nil {
			return nil, err
		}
		return content.WithdrawSource(ctx, actor, r.PathValue("id"), input.ExpectedVersion)
	}))
	mux.HandleFunc("POST /api/v1/admin/imports/preflight", wrap(KnowledgeImport, func(ctx context.Context, actor string, r *http.Request) (any, error) {
		var input struct {
			Format  string `json:"format"`
			Content string `json:"content"`
		}
		if err := decode(r, &input); err != nil {
			return nil, err
		}
		return content.Preflight(ctx, actor, input.Format, input.Content)
	}))
	mux.HandleFunc("GET /api/v1/admin/imports", wrap(KnowledgeImport, func(ctx context.Context, actor string, r *http.Request) (any, error) {
		limit, cursor, paged, err := parsePage(r, false)
		if err != nil {
			return nil, err
		}
		if !paged {
			limit = 100
		}
		query := `SELECT id,format,state,created_at FROM knowledge_imports`
		args := []any{}
		if cursor != nil {
			query += ` WHERE (created_at < ? OR (created_at = ? AND id < ?))`
			args = append(args, cursor.Time, cursor.Time, cursor.ID)
		}
		query += ` ORDER BY created_at DESC,id DESC LIMIT ?`
		args = append(args, limit+1)
		rows, err := db.QueryContext(ctx, query, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		items := []map[string]any{}
		createdAt := []time.Time{}
		for rows.Next() {
			var id, format, state string
			var created time.Time
			if err = rows.Scan(&id, &format, &state, &created); err != nil {
				return nil, err
			}
			items = append(items, map[string]any{"id": id, "format": format, "state": state, "createdAt": created})
			createdAt = append(createdAt, created)
		}
		if err = rows.Err(); err != nil {
			return nil, err
		}
		hasMore := len(items) > limit
		if hasMore {
			items = items[:limit]
			createdAt = createdAt[:limit]
		}
		if !paged {
			return map[string]any{"items": items}, nil
		}
		nextCursor := ""
		if hasMore {
			last := items[len(items)-1]
			nextCursor = encodeTimeCursor(createdAt[len(createdAt)-1], last["id"].(string))
		}
		return map[string]any{"items": items, "nextCursor": nextCursor}, nil
	}))
	mux.HandleFunc("GET /api/v1/admin/imports/{id}", wrap(KnowledgeImport, func(ctx context.Context, actor string, r *http.Request) (any, error) {
		return content.GetImport(ctx, r.PathValue("id"))
	}))
	mux.HandleFunc("POST /api/v1/admin/imports/{id}/accept", wrap(KnowledgeImport, func(ctx context.Context, actor string, r *http.Request) (any, error) {
		var input struct {
			Rows []int `json:"rows"`
		}
		if err := decode(r, &input); err != nil {
			return nil, err
		}
		return content.AcceptImport(ctx, actor, r.PathValue("id"), input.Rows)
	}))
	mux.HandleFunc("GET /api/v1/admin/knowledge", wrap(KnowledgeRead, func(ctx context.Context, actor string, r *http.Request) (any, error) {
		limit, cursor, paged, err := parsePage(r, false)
		if err != nil {
			return nil, err
		}
		if !paged {
			items, listErr := content.ListVersions(ctx)
			return map[string]any{"items": items}, listErr
		}
		var before time.Time
		var beforeID string
		if cursor != nil {
			before, beforeID = cursor.Time, cursor.ID
		}
		items, hasMore, lastCreatedAt, lastID, err := content.ListVersionsPage(ctx, limit, before, beforeID)
		if err != nil {
			return nil, err
		}
		nextCursor := ""
		if hasMore {
			nextCursor = encodeTimeCursor(lastCreatedAt, lastID)
		}
		return map[string]any{"items": items, "nextCursor": nextCursor}, nil
	}))
	mux.HandleFunc("GET /api/v1/admin/knowledge/{id}", wrap(KnowledgeRead, func(ctx context.Context, actor string, r *http.Request) (any, error) {
		return content.GetVersion(ctx, r.PathValue("id"))
	}))
	mux.HandleFunc("PUT /api/v1/admin/knowledge/{id}", wrap(KnowledgeReview, func(ctx context.Context, actor string, r *http.Request) (any, error) {
		var input struct {
			knowledge.RowInput
			ExpectedVersion int `json:"expectedVersion"`
		}
		if err := decode(r, &input); err != nil {
			return nil, err
		}
		return content.EditVersion(ctx, actor, r.PathValue("id"), input.ExpectedVersion, input.RowInput)
	}))
	mux.HandleFunc("POST /api/v1/admin/knowledge/{id}/review", wrap("", func(ctx context.Context, actor string, r *http.Request) (any, error) {
		var input struct {
			Action          string `json:"action"`
			Note            string `json:"note"`
			ExpectedVersion int    `json:"expectedVersion"`
		}
		if err := decode(r, &input); err != nil {
			return nil, err
		}
		cap := KnowledgeReview
		if input.Action == "APPROVE" || input.Action == "WITHDRAW" || input.Action == "RETRY_INDEX" {
			cap = KnowledgePublish
		}
		if err := service.Require(ctx, actor, cap); err != nil {
			return nil, err
		}
		return content.Review(ctx, actor, r.PathValue("id"), input.Action, input.Note, input.ExpectedVersion)
	}))
	mux.HandleFunc("GET /api/v1/admin/index-jobs", wrap(KnowledgeRead, func(ctx context.Context, actor string, r *http.Request) (any, error) {
		limit, cursor, paged, err := parsePage(r, false)
		if err != nil {
			return nil, err
		}
		if !paged {
			limit = 200
		}
		query := `SELECT version_id,state,attempts,last_error,available_at FROM knowledge_index_jobs`
		args := []any{}
		if cursor != nil {
			query += ` WHERE (available_at < ? OR (available_at = ? AND version_id < ?))`
			args = append(args, cursor.Time, cursor.Time, cursor.ID)
		}
		query += ` ORDER BY available_at DESC,version_id DESC LIMIT ?`
		args = append(args, limit+1)
		rows, err := db.QueryContext(ctx, query, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		items := []map[string]any{}
		availableAt := []time.Time{}
		for rows.Next() {
			var id, state, code string
			var count int
			var ready time.Time
			if err = rows.Scan(&id, &state, &count, &code, &ready); err != nil {
				return nil, err
			}
			items = append(items, map[string]any{"versionId": id, "state": state, "attempts": count, "errorCode": code})
			availableAt = append(availableAt, ready)
		}
		if err = rows.Err(); err != nil {
			return nil, err
		}
		hasMore := len(items) > limit
		if hasMore {
			items = items[:limit]
			availableAt = availableAt[:limit]
		}
		if !paged {
			return map[string]any{"items": items}, nil
		}
		nextCursor := ""
		if hasMore {
			last := items[len(items)-1]
			nextCursor = encodeTimeCursor(availableAt[len(availableAt)-1], last["versionId"].(string))
		}
		return map[string]any{"items": items, "nextCursor": nextCursor}, nil
	}))
	mux.HandleFunc("GET /api/v1/admin/cleanup-jobs", wrap(AuditRead, func(ctx context.Context, actor string, r *http.Request) (any, error) {
		limit, cursor, paged, err := parsePage(r, false)
		if err != nil {
			return nil, err
		}
		if !paged {
			limit = 200
		}
		query := `SELECT source_id,state,requested_at,completed_at,last_error FROM knowledge_cleanup_jobs`
		args := []any{}
		if cursor != nil {
			query += ` WHERE (requested_at < ? OR (requested_at = ? AND source_id < ?))`
			args = append(args, cursor.Time, cursor.Time, cursor.ID)
		}
		query += ` ORDER BY requested_at DESC,source_id DESC LIMIT ?`
		args = append(args, limit+1)
		rows, err := db.QueryContext(ctx, query, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		items := []map[string]any{}
		requestedAt := []time.Time{}
		for rows.Next() {
			var id, state, lastError string
			var requested time.Time
			var completed sql.NullTime
			if err = rows.Scan(&id, &state, &requested, &completed, &lastError); err != nil {
				return nil, err
			}
			var done any
			if completed.Valid {
				done = completed.Time
			}
			items = append(items, map[string]any{"sourceId": id, "state": state, "requestedAt": requested, "completedAt": done, "errorCode": lastError})
			requestedAt = append(requestedAt, requested)
		}
		if err = rows.Err(); err != nil {
			return nil, err
		}
		hasMore := len(items) > limit
		if hasMore {
			items = items[:limit]
			requestedAt = requestedAt[:limit]
		}
		if !paged {
			return map[string]any{"items": items}, nil
		}
		nextCursor := ""
		if hasMore {
			last := items[len(items)-1]
			nextCursor = encodeTimeCursor(requestedAt[len(requestedAt)-1], last["sourceId"].(string))
		}
		return map[string]any{"items": items, "nextCursor": nextCursor}, nil
	}))
	mux.HandleFunc("POST /api/v1/admin/cleanup-jobs/{id}/retry", wrap(SourceWrite, func(ctx context.Context, actor string, r *http.Request) (any, error) {
		if err := content.RetryCleanup(ctx, actor, r.PathValue("id")); err != nil {
			return nil, err
		}
		return map[string]bool{"ok": true}, nil
	}))
	mux.HandleFunc("GET /api/v1/admin/retrieval/search", wrap(KnowledgeRead, func(ctx context.Context, actor string, r *http.Request) (any, error) {
		purpose := r.URL.Query().Get("purpose")
		if purpose == "" {
			purpose = "DISPLAY"
		}
		return search.Search(ctx, r.URL.Query().Get("query"), purpose, r.URL.Query().Get("contentType"), 10)
	}))
	mux.HandleFunc("GET /api/v1/admin/audit", wrap(AuditRead, func(ctx context.Context, actor string, r *http.Request) (any, error) {
		limit, cursor, paged, err := parsePage(r, false)
		if err != nil {
			return nil, err
		}
		if !paged {
			limit = 200
		}
		query := `SELECT id,actor_id,action,target_id,metadata,created_at FROM admin_audit`
		args := []any{}
		if cursor != nil {
			query += ` WHERE (created_at < ? OR (created_at = ? AND id < ?))`
			args = append(args, cursor.Time, cursor.Time, cursor.ID)
		}
		query += ` ORDER BY created_at DESC,id DESC LIMIT ?`
		args = append(args, limit+1)
		rows, err := db.QueryContext(ctx, query, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		items := []map[string]any{}
		createdAt := []time.Time{}
		for rows.Next() {
			var id, actor, action, target string
			var metadata json.RawMessage
			var created time.Time
			if err = rows.Scan(&id, &actor, &action, &target, &metadata, &created); err != nil {
				return nil, err
			}
			items = append(items, map[string]any{"id": id, "actorId": actor, "action": action, "targetId": target, "metadata": metadata, "createdAt": created})
			createdAt = append(createdAt, created)
		}
		if err = rows.Err(); err != nil {
			return nil, err
		}
		hasMore := len(items) > limit
		if hasMore {
			items = items[:limit]
			createdAt = createdAt[:limit]
		}
		if !paged {
			return map[string]any{"items": items}, nil
		}
		nextCursor := ""
		if hasMore {
			last := items[len(items)-1]
			nextCursor = encodeTimeCursor(createdAt[len(createdAt)-1], last["id"].(string))
		}
		return map[string]any{"items": items, "nextCursor": nextCursor}, nil
	}))
	mux.HandleFunc("GET /api/v1/admin/grants", wrap(GrantWrite, func(ctx context.Context, actor string, r *http.Request) (any, error) {
		limit, cursor, paged, err := parsePage(r, true)
		if err != nil {
			return nil, err
		}
		if !paged {
			limit = 1000
		}
		query := `SELECT user_id,capability,granted_by FROM admin_grants`
		args := []any{}
		if cursor != nil {
			query += ` WHERE (user_id > ? OR (user_id = ? AND capability > ?))`
			args = append(args, cursor.User, cursor.User, cursor.Capability)
		}
		query += ` ORDER BY user_id,capability LIMIT ?`
		args = append(args, limit+1)
		rows, err := db.QueryContext(ctx, query, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		items := []map[string]string{}
		for rows.Next() {
			var user, cap, by string
			if err = rows.Scan(&user, &cap, &by); err != nil {
				return nil, err
			}
			items = append(items, map[string]string{"userId": user, "capability": cap, "grantedBy": by})
		}
		if err = rows.Err(); err != nil {
			return nil, err
		}
		hasMore := len(items) > limit
		if hasMore {
			items = items[:limit]
		}
		if !paged {
			return map[string]any{"items": items}, nil
		}
		nextCursor := ""
		if hasMore {
			last := items[len(items)-1]
			nextCursor = encodeGrantCursor(last["userId"], last["capability"])
		}
		return map[string]any{"items": items, "nextCursor": nextCursor}, nil
	}))
	mux.HandleFunc("POST /api/v1/admin/grants", wrap(GrantWrite, func(ctx context.Context, actor string, r *http.Request) (any, error) {
		var input struct {
			UserID     string `json:"userId"`
			Capability string `json:"capability"`
			Allow      bool   `json:"allow"`
		}
		if err := decode(r, &input); err != nil {
			return nil, err
		}
		if err := service.Grant(ctx, actor, input.UserID, input.Capability, input.Allow); err != nil {
			return nil, err
		}
		return map[string]bool{"ok": true}, nil
	}))
	return mux
}
func decode(r *http.Request, dst any) error {
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(dst); err != nil {
		return &knowledge.Error{Status: 400, Code: "INVALID_JSON", Message: "请求字段或JSON格式无效"}
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return &knowledge.Error{Status: 400, Code: "INVALID_JSON", Message: "请求包含多余内容"}
	}
	return nil
}
func writeError(w http.ResponseWriter, err error) {
	e := &knowledge.Error{Status: 503, Code: "DATABASE_UNAVAILABLE", Message: "操作未确认保存，请稍后重试"}
	if errors.Is(err, account.ErrUnauthenticated) {
		e = &knowledge.Error{Status: 401, Code: "UNAUTHENTICATED", Message: "账号已失效，请重新登录"}
	}
	var typed *knowledge.Error
	if errors.As(err, &typed) {
		e = typed
	}
	var retrievalError *retrieval.Error
	if errors.As(err, &retrievalError) {
		e = &knowledge.Error{Status: retrievalError.Status, Code: retrievalError.Code, Message: retrievalError.Message}
	}
	var catalogError *catalog.Error
	if errors.As(err, &catalogError) {
		e = &knowledge.Error{Status: catalogError.Status, Code: catalogError.Code, Message: catalogError.Message}
	}
	w.WriteHeader(e.Status)
	json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": e.Code, "message": e.Message}})
}
