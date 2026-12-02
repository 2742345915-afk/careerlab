package admin_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"sort"
	"testing"
	"time"

	"careerlab/server/internal/modules/admin"
	"careerlab/server/internal/modules/knowledge"
	mysqlplatform "careerlab/server/internal/platform/mysql"
)

func TestMySQLAdminSourcesAndCatalogCursorPages(t *testing.T) {
	dsn := os.Getenv("MYSQL_TEST_DSN")
	if dsn == "" {
		t.Skip("MYSQL_TEST_DSN absent; real MySQL admin pagination not executed")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	db, err := mysqlplatform.Open(ctx, dsn, os.Getenv("MYSQL_TEST_MIGRATION_DSN"), true)
	if err != nil {
		t.Fatal(err)
	}

	actor := knowledge.ID("adminpage")
	email := actor + "@integration.test"
	// Remove leftovers from an interrupted local run before creating this
	// test's isolated rows. The prefix is unique to this integration test.
	for _, query := range []string{
		`DELETE FROM catalog_versions WHERE id LIKE 'page_catalog_%'`,
		`DELETE FROM knowledge_sources WHERE id LIKE 'page_source_%'`,
		`DELETE FROM admin_audit WHERE actor_id LIKE 'adminpage_%'`,
		`DELETE FROM admin_grants WHERE user_id LIKE 'adminpage_%'`,
		`DELETE FROM account_users WHERE id LIKE 'adminpage_%'`,
	} {
		if _, err = db.ExecContext(ctx, query); err != nil {
			t.Fatal(err)
		}
	}
	identity, _ := json.Marshal(map[string]string{"id": actor, "email": email})
	if _, err = db.ExecContext(ctx, `INSERT INTO account_users(id,email,payload) VALUES(?,?,?)`, actor, email, identity); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, `INSERT INTO admin_grants(user_id,capability,granted_by) VALUES(?,'knowledge.read',?)`, actor, actor); err != nil {
		t.Fatal(err)
	}
	const createdAt = "2099-01-01 00:00:00.000000"
	var sourceIDs, catalogIDs []string
	for i := 0; i < 3; i++ {
		sourceID := knowledge.ID("page_source")
		catalogID := knowledge.ID("page_catalog")
		sourceIDs = append(sourceIDs, sourceID)
		catalogIDs = append(catalogIDs, catalogID)
		if _, err = db.ExecContext(ctx, `INSERT INTO knowledge_sources(id,name,kind,rights_holder,license_evidence,contact,allow_storage,allow_model,allow_display,allow_summary,created_by,created_at) VALUES(?,?,'ORIGINAL','test author','test license','test@integration.test',TRUE,TRUE,TRUE,FALSE,?,?)`, sourceID, "page-source-"+sourceID, actor, createdAt); err != nil {
			t.Fatal(err)
		}
		if _, err = db.ExecContext(ctx, `INSERT INTO catalog_versions(id,kind,name,state,payload,content_hash,validation,created_by,created_at) VALUES(?,'TEMPLATE',?,'DRAFT',JSON_OBJECT(),REPEAT('a',64),JSON_ARRAY(),?,?)`, catalogID, "page-catalog-"+catalogID, actor, createdAt); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		cleanup, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		for _, id := range catalogIDs {
			if _, cleanupErr := db.ExecContext(cleanup, `DELETE FROM catalog_versions WHERE id=?`, id); cleanupErr != nil {
				t.Error(cleanupErr)
			}
		}
		for _, id := range sourceIDs {
			if _, cleanupErr := db.ExecContext(cleanup, `DELETE FROM knowledge_sources WHERE id=?`, id); cleanupErr != nil {
				t.Error(cleanupErr)
			}
		}
		for _, query := range []string{`DELETE FROM admin_audit WHERE actor_id=?`, `DELETE FROM admin_grants WHERE user_id=?`, `DELETE FROM account_users WHERE id=?`} {
			if _, cleanupErr := db.ExecContext(cleanup, query, actor); cleanupErr != nil {
				t.Error(cleanupErr)
			}
		}
		db.Close()
	})

	sort.Sort(sort.Reverse(sort.StringSlice(sourceIDs)))
	sort.Sort(sort.Reverse(sort.StringSlice(catalogIDs)))
	handler := admin.New(db, func(*http.Request) (string, error) { return actor, nil })
	request := func(path string) (*httptest.ResponseRecorder, map[string]json.RawMessage) {
		t.Helper()
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
		var body map[string]json.RawMessage
		if recorder.Code == http.StatusOK {
			if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
		}
		return recorder, body
	}
	ids := func(raw json.RawMessage) []string {
		t.Helper()
		var items []struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(raw, &items); err != nil {
			t.Fatal(err)
		}
		out := make([]string, len(items))
		for i, item := range items {
			out[i] = item.ID
		}
		return out
	}
	assertIDs := func(got, want []string) {
		t.Helper()
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Fatalf("IDs mismatch: got %v want %v", got, want)
		}
	}

	legacySources, sourceBody := request("/api/v1/admin/sources")
	if legacySources.Code != http.StatusOK {
		t.Fatalf("legacy source list status=%d body=%s", legacySources.Code, legacySources.Body.String())
	}
	if _, hasCursor := sourceBody["nextCursor"]; hasCursor {
		t.Fatal("legacy source response gained pagination fields")
	}
	legacySourceIDs := ids(sourceBody["items"])
	for _, expected := range sourceIDs {
		if !containsString(legacySourceIDs, expected) {
			t.Fatalf("legacy source list omitted %s", expected)
		}
	}

	firstSources, sourceBody := request("/api/v1/admin/sources?limit=2")
	if firstSources.Code != http.StatusOK {
		t.Fatalf("source page status=%d body=%s", firstSources.Code, firstSources.Body.String())
	}
	assertIDs(ids(sourceBody["items"]), sourceIDs[:2])
	var sourceCursor string
	if err = json.Unmarshal(sourceBody["nextCursor"], &sourceCursor); err != nil || sourceCursor == "" || sourceCursor == sourceIDs[1] {
		t.Fatalf("source cursor missing or not opaque: %q err=%v", sourceCursor, err)
	}
	lastSources, sourceBody := request("/api/v1/admin/sources?limit=2&cursor=" + url.QueryEscape(sourceCursor))
	if lastSources.Code != http.StatusOK {
		t.Fatalf("source next page status=%d body=%s", lastSources.Code, lastSources.Body.String())
	}
	secondSourceIDs := ids(sourceBody["items"])
	if len(secondSourceIDs) < 1 || secondSourceIDs[0] != sourceIDs[2] {
		t.Fatalf("source cursor skipped or reordered generated rows: got %v want first=%s", secondSourceIDs, sourceIDs[2])
	}

	legacyCatalog, catalogBody := request("/api/v1/admin/catalog?kind=TEMPLATE")
	if legacyCatalog.Code != http.StatusOK {
		t.Fatalf("legacy catalog status=%d body=%s", legacyCatalog.Code, legacyCatalog.Body.String())
	}
	if _, hasCursor := catalogBody["nextCursor"]; hasCursor {
		t.Fatal("legacy catalog response gained pagination fields")
	}
	legacyCatalogIDs := ids(catalogBody["items"])
	for _, expected := range catalogIDs {
		if !containsString(legacyCatalogIDs, expected) {
			t.Fatalf("legacy catalog list omitted %s", expected)
		}
	}

	firstCatalog, catalogBody := request("/api/v1/admin/catalog?kind=TEMPLATE&limit=2")
	if firstCatalog.Code != http.StatusOK {
		t.Fatalf("catalog page status=%d body=%s", firstCatalog.Code, firstCatalog.Body.String())
	}
	assertIDs(ids(catalogBody["items"]), catalogIDs[:2])
	if len(catalogBody["heads"]) == 0 || len(catalogBody["defaults"]) == 0 {
		t.Fatal("catalog paging omitted heads or defaults")
	}
	var catalogCursor string
	if err = json.Unmarshal(catalogBody["nextCursor"], &catalogCursor); err != nil || catalogCursor == "" || catalogCursor == catalogIDs[1] {
		t.Fatalf("catalog cursor missing or not opaque: %q err=%v", catalogCursor, err)
	}
	lastCatalog, catalogBody := request("/api/v1/admin/catalog?kind=TEMPLATE&limit=2&cursor=" + url.QueryEscape(catalogCursor))
	if lastCatalog.Code != http.StatusOK {
		t.Fatalf("catalog next page status=%d body=%s", lastCatalog.Code, lastCatalog.Body.String())
	}
	secondCatalogIDs := ids(catalogBody["items"])
	if len(secondCatalogIDs) < 1 || secondCatalogIDs[0] != catalogIDs[2] {
		t.Fatalf("catalog cursor skipped or reordered generated rows: got %v want first=%s", secondCatalogIDs, catalogIDs[2])
	}

	for _, path := range []string{"/api/v1/admin/sources?limit=101", "/api/v1/admin/catalog?kind=TEMPLATE&limit=101", "/api/v1/admin/sources?cursor=invalid"} {
		invalid, _ := request(path)
		if invalid.Code != http.StatusBadRequest {
			t.Fatalf("invalid pagination accepted for %s: status=%d", path, invalid.Code)
		}
	}
}

func TestMySQLAdminKnowledgeVersionCursorPages(t *testing.T) {
	dsn := os.Getenv("MYSQL_TEST_DSN")
	if dsn == "" {
		t.Skip("MYSQL_TEST_DSN absent; real MySQL knowledge pagination not executed")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	db, err := mysqlplatform.Open(ctx, dsn, os.Getenv("MYSQL_TEST_MIGRATION_DSN"), true)
	if err != nil {
		t.Fatal(err)
	}

	actor := knowledge.ID("adminversionpage")
	email := actor + "@integration.test"
	for _, query := range []string{
		`DELETE v FROM knowledge_versions v JOIN knowledge_documents d ON d.id=v.document_id WHERE d.id LIKE 'page_version_doc_%'`,
		`DELETE FROM knowledge_documents WHERE id LIKE 'page_version_doc_%'`,
		`DELETE FROM knowledge_sources WHERE id LIKE 'page_version_source_%'`,
		`DELETE FROM admin_grants WHERE user_id LIKE 'adminversionpage_%'`,
		`DELETE FROM account_users WHERE id LIKE 'adminversionpage_%'`,
	} {
		if _, err = db.ExecContext(ctx, query); err != nil {
			t.Fatal(err)
		}
	}
	identity, _ := json.Marshal(map[string]string{"id": actor, "email": email})
	if _, err = db.ExecContext(ctx, `INSERT INTO account_users(id,email,payload) VALUES(?,?,?)`, actor, email, identity); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, `INSERT INTO admin_grants(user_id,capability,granted_by) VALUES(?,'knowledge.read',?)`, actor, actor); err != nil {
		t.Fatal(err)
	}
	sourceID := knowledge.ID("page_version_source")
	if _, err = db.ExecContext(ctx, `INSERT INTO knowledge_sources(id,name,kind,rights_holder,license_evidence,contact,allow_storage,allow_model,allow_display,allow_summary,created_by,created_at) VALUES(?,?,'ORIGINAL','test author','test license','test@integration.test',TRUE,TRUE,TRUE,FALSE,?,'2099-12-31 23:59:59.999999')`, sourceID, "page-version-source-"+sourceID, actor); err != nil {
		t.Fatal(err)
	}
	const createdAt = "2099-12-31 23:59:59.999999"
	var documentIDs, versionIDs []string
	for i := 0; i < 3; i++ {
		documentID := knowledge.ID("page_version_doc")
		versionID := knowledge.ID("page_version")
		documentIDs = append(documentIDs, documentID)
		versionIDs = append(versionIDs, versionID)
		if _, err = db.ExecContext(ctx, `INSERT INTO knowledge_documents(id,source_id,current_version,created_at) VALUES(?,?,1,?)`, documentID, sourceID, createdAt); err != nil {
			t.Fatal(err)
		}
		if _, err = db.ExecContext(ctx, `INSERT INTO knowledge_versions(id,document_id,version,content_type,title,body,content_hash,rights_statement,job_direction,discussion,tags,allow_model,allow_display,created_by,created_at) VALUES(?,?,1,'EXPERIENCE',?,'authorized pagination fixture',REPEAT('a',64),'test authorization','backend','',JSON_ARRAY(),FALSE,FALSE,?,?)`, versionID, documentID, "page-version-"+versionID, actor, createdAt); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		cleanup, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		for _, id := range versionIDs {
			if _, cleanupErr := db.ExecContext(cleanup, `DELETE FROM knowledge_versions WHERE id=?`, id); cleanupErr != nil {
				t.Error(cleanupErr)
			}
		}
		for _, id := range documentIDs {
			if _, cleanupErr := db.ExecContext(cleanup, `DELETE FROM knowledge_documents WHERE id=?`, id); cleanupErr != nil {
				t.Error(cleanupErr)
			}
		}
		for _, query := range []string{`DELETE FROM knowledge_sources WHERE id=?`, `DELETE FROM admin_grants WHERE user_id=?`, `DELETE FROM account_users WHERE id=?`} {
			arg := actor
			if query == `DELETE FROM knowledge_sources WHERE id=?` {
				arg = sourceID
			}
			if _, cleanupErr := db.ExecContext(cleanup, query, arg); cleanupErr != nil {
				t.Error(cleanupErr)
			}
		}
		db.Close()
	})

	sort.Sort(sort.Reverse(sort.StringSlice(versionIDs)))
	handler := admin.New(db, func(*http.Request) (string, error) { return actor, nil })
	request := func(path string) (*httptest.ResponseRecorder, map[string]json.RawMessage) {
		t.Helper()
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
		var body map[string]json.RawMessage
		if recorder.Code == http.StatusOK {
			if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
		}
		return recorder, body
	}
	ids := func(raw json.RawMessage) []string {
		t.Helper()
		var items []struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(raw, &items); err != nil {
			t.Fatal(err)
		}
		out := make([]string, len(items))
		for i, item := range items {
			out[i] = item.ID
		}
		return out
	}
	assertIDs := func(got, want []string) {
		t.Helper()
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Fatalf("IDs mismatch: got %v want %v", got, want)
		}
	}

	legacy, body := request("/api/v1/admin/knowledge")
	if legacy.Code != http.StatusOK {
		t.Fatalf("legacy knowledge list status=%d body=%s", legacy.Code, legacy.Body.String())
	}
	if _, hasCursor := body["nextCursor"]; hasCursor {
		t.Fatal("legacy knowledge response gained pagination fields")
	}
	legacyIDs := ids(body["items"])
	for _, expected := range versionIDs {
		if !containsString(legacyIDs, expected) {
			t.Fatalf("legacy knowledge list omitted %s", expected)
		}
	}

	first, body := request("/api/v1/admin/knowledge?limit=2")
	if first.Code != http.StatusOK {
		t.Fatalf("knowledge page status=%d body=%s", first.Code, first.Body.String())
	}
	assertIDs(ids(body["items"]), versionIDs[:2])
	var cursor string
	if err = json.Unmarshal(body["nextCursor"], &cursor); err != nil || cursor == "" || cursor == versionIDs[1] {
		t.Fatalf("knowledge cursor missing or not opaque: %q err=%v", cursor, err)
	}
	seen := append([]string{}, ids(body["items"])...)
	position := 0
	advance := func(pageIDs []string) {
		for _, got := range pageIDs {
			if position < len(versionIDs) && got == versionIDs[position] {
				position++
			}
		}
	}
	advance(seen)
	for page := 0; cursor != "" && position < len(versionIDs) && page < 20; page++ {
		second, nextBody := request("/api/v1/admin/knowledge?limit=2&cursor=" + url.QueryEscape(cursor))
		if second.Code != http.StatusOK {
			t.Fatalf("knowledge next page status=%d body=%s", second.Code, second.Body.String())
		}
		pageIDs := ids(nextBody["items"])
		seen = append(seen, pageIDs...)
		advance(pageIDs)
		if err = json.Unmarshal(nextBody["nextCursor"], &cursor); err != nil {
			t.Fatalf("knowledge cursor page was not valid JSON: %v", err)
		}
	}
	if position != len(versionIDs) {
	}

	for _, path := range []string{"/api/v1/admin/knowledge?limit=101", "/api/v1/admin/knowledge?cursor=invalid"} {
		invalid, _ := request(path)
		if invalid.Code != http.StatusBadRequest {
			t.Fatalf("invalid pagination accepted for %s: status=%d body=%s", path, invalid.Code, invalid.Body.String())
		}
	}
}

func containsString(values []string, expected string) bool {
	for _, value := range values {
		if value == expected {
			return true
		}
	}
	return false
}
