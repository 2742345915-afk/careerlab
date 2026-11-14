package knowledge_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"careerlab/server/internal/modules/admin"
	"careerlab/server/internal/modules/knowledge"
	"careerlab/server/internal/modules/retrieval"
	mysqlplatform "careerlab/server/internal/platform/mysql"
)

func TestMySQLKnowledgeImportApprovalPermissionAndWithdrawal(t *testing.T) {
	dsn := os.Getenv("MYSQL_TEST_DSN")
	if dsn == "" {
		t.Skip("set MYSQL_TEST_DSN for actual MySQL import/review/retrieval integration")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	db, err := mysqlplatform.Open(ctx, dsn, "", true)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	actor := knowledge.ID("knowledge_admin")
	email := actor + "@test.invalid"
	payload, _ := json.Marshal(map[string]string{"id": actor, "email": email})
	if _, err = db.ExecContext(ctx, `INSERT INTO account_users(id,email,payload) VALUES(?,?,?)`, actor, email, payload); err != nil {
		t.Fatal(err)
	}
	guard := &admin.Service{DB: db}
	adminHandler := admin.New(db, func(*http.Request) (string, error) { return actor, nil })
	denied := httptest.NewRecorder()
	adminHandler.ServeHTTP(denied, httptest.NewRequest("POST", "/api/v1/admin/grants", strings.NewReader(`{"userId":"self","capability":"grant.write","allow":true}`)))
	if denied.Code != 403 {
		t.Fatalf("ordinary account could self-grant admin: %d", denied.Code)
	}
	if err = guard.Require(ctx, actor, admin.SourceWrite); err == nil {
		t.Fatal("new user received admin implicitly")
	}
	if err = admin.Bootstrap(ctx, db, email); err != nil {
		t.Fatal(err)
	}
	if err = guard.Require(ctx, actor, admin.SourceWrite); err != nil {
		t.Fatal(err)
	}
	service := knowledge.New(db, guard.Require, admin.Audit)
	source, err := service.CreateSource(ctx, actor, knowledge.SourceInput{Name: "原创技术资料", Kind: "ORIGINAL", RightsHolder: "测试作者", LicenseEvidence: "本次测试原创许可", Contact: "author@test.invalid", AllowStorage: true, AllowModel: true, AllowDisplay: false})
	if err != nil {
		t.Fatal(err)
	}
	model, display := true, false
	row := knowledge.RowInput{SourceID: source.ID, ContentType: "TECHNICAL", Title: "事务幂等", Body: "事务幂等需要同库唯一约束与事务内提交，避免重复业务写入。", RightsStatement: "本次测试原创内容", JobDirection: "Go后端", AllowModel: &model, AllowDisplay: &display, Tags: []string{"事务"}}
	data, _ := json.Marshal(row)
	preflight, err := service.Preflight(ctx, actor, "JSONL", string(data)+"\n"+string(data)+"\n{}\n")
	if err != nil {
		t.Fatal(err)
	}
	if len(preflight.Rows) != 3 || preflight.Rows[0].Status != "VALID" || preflight.Rows[1].Status != "DUPLICATE" || preflight.Rows[2].Status != "INVALID" {
		t.Fatalf("unexpected rows %#v", preflight.Rows)
	}
	accepted, err := service.AcceptImport(ctx, actor, preflight.ID, []int{1})
	if err != nil {
		t.Fatal(err)
	}
	if accepted.Rows[0].Status != "IMPORTED" || accepted.State != "PARTIAL_FAILED" {
		t.Fatalf("accepted %#v", accepted)
	}
	replay, err := service.AcceptImport(ctx, actor, preflight.ID, []int{1})
	if err != nil || replay.Rows[0].VersionID != accepted.Rows[0].VersionID {
		t.Fatalf("accept replay changed version %v", err)
	}
	versionID := accepted.Rows[0].VersionID
	search := &retrieval.Service{DB: db}
	result, err := search.Search(ctx, "事务幂等", "MODEL", "", 8)
	if err != nil || containsVersion(result, versionID) {
		t.Fatalf("draft leaked into retrieval %v", err)
	}
	v, err := service.Review(ctx, actor, versionID, "SUBMIT", "人工核对来源与内容", 1)
	if err != nil {
		t.Fatal(err)
	}
	v, err = service.Review(ctx, actor, versionID, "APPROVE", "许可与内容已核对", v.Revision)
	if err != nil {
		t.Fatal(err)
	}
	worker := &knowledge.IndexWorker{DB: db}
	for i := 0; i < 20; i++ {
		if _, err = worker.ProcessOne(ctx); err != nil {
			t.Fatal(err)
		}
		v, err = service.GetVersion(ctx, versionID)
		if err != nil {
			t.Fatal(err)
		}
		if v.IndexStatus == "READY" {
			break
		}
	}
	if v.IndexStatus != "READY" {
		t.Fatal("approved version never indexed")
	}
	// A crash during the final leased attempt must surface a terminal failure,
	// rather than leaving a permanently unclaimable BUILDING version.
	if _, err = db.ExecContext(ctx, `UPDATE knowledge_index_jobs SET state='RUNNING',attempts=3,lease_until=DATE_SUB(UTC_TIMESTAMP(6),INTERVAL 1 SECOND) WHERE version_id=?`, versionID); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, `UPDATE knowledge_versions SET index_status='BUILDING' WHERE id=?`, versionID); err != nil {
		t.Fatal(err)
	}
	if _, err = worker.ProcessOne(ctx); err != nil {
		t.Fatal(err)
	}
	v, err = service.GetVersion(ctx, versionID)
	if err != nil || v.IndexStatus != "FAILED" {
		t.Fatal("exhausted expired index lease remained stuck", err)
	}
	v, err = service.Review(ctx, actor, versionID, "RETRY_INDEX", "explicit operator retry after crashed final attempt", v.Revision)
	if err != nil {
		t.Fatal(err)
	}
	for n := 0; n < 20; n++ {
		if _, err = worker.ProcessOne(ctx); err != nil {
			t.Fatal(err)
		}
		v, err = service.GetVersion(ctx, versionID)
		if err != nil {
			t.Fatal(err)
		}
		if v.IndexStatus == "READY" {
			break
		}
	}
	if v.IndexStatus != "READY" {
		t.Fatal("explicit index retry did not recover")
	}
	result, err = search.Search(ctx, "事务幂等", "MODEL", "TECHNICAL", 8)
	if err != nil || !containsVersion(result, versionID) {
		t.Fatalf("authorized model evidence missing: %v %#v", err, result)
	}
	result, err = search.Search(ctx, "事务幂等", "DISPLAY", "", 8)
	if err != nil || containsVersion(result, versionID) {
		t.Fatalf("model-only content displayed: %v %#v", err, result)
	}
	permission := knowledge.SourceInput{Name: source.Name, Kind: source.Kind, RightsHolder: source.RightsHolder, LicenseEvidence: source.LicenseEvidence, Contact: source.Contact, AllowStorage: true, AllowModel: false, AllowDisplay: false}
	source, err = service.UpdateSource(ctx, actor, source.ID, source.Version, permission)
	if err != nil {
		t.Fatal(err)
	}
	result, err = search.Search(ctx, "事务幂等", "MODEL", "", 8)
	if err != nil || containsVersion(result, versionID) {
		t.Fatal("source model revoke waited for index cleanup")
	}
	permission.AllowModel = true
	source, err = service.UpdateSource(ctx, actor, source.ID, source.Version, permission)
	if err != nil {
		t.Fatal(err)
	}
	handler := retrieval.New(db, func(*http.Request) (string, error) { return actor, nil }, "internal-test-token")
	request := httptest.NewRequest("GET", "/api/v1/knowledge/search?query=事务&purpose=MODEL", nil)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != 403 {
		t.Fatal("public caller selected model-only purpose")
	}
	// New current draft immediately supersedes the old published version.
	row.Body += "新版本补充边界。"
	next, err := service.EditVersion(ctx, actor, versionID, v.Revision, row)
	if err != nil {
		t.Fatal(err)
	}
	result, err = search.Search(ctx, "事务幂等", "MODEL", "", 8)
	if err != nil || containsVersion(result, versionID) {
		t.Fatal("old version remained searchable after explicit current-version change")
	}
	next, err = service.Review(ctx, actor, next.ID, "SUBMIT", "", next.Revision)
	if err != nil {
		t.Fatal(err)
	}
	next, err = service.Review(ctx, actor, next.ID, "APPROVE", "", next.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = service.WithdrawSource(ctx, actor, source.ID, source.Version); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 10; i++ {
		worked, e := worker.ProcessOne(ctx)
		if e != nil {
			t.Fatal(e)
		}
		if !worked {
			break
		}
	}
	result, err = search.Search(ctx, "事务幂等", "MODEL", "", 8)
	if err != nil || containsVersion(result, next.ID) {
		t.Fatal("late index job revived withdrawn source")
	}
	var cleaned knowledge.Version
	for n := 0; n < 30; n++ {
		if _, err = worker.CleanupOne(ctx); err != nil {
			t.Fatal(err)
		}
		cleaned, err = service.GetVersion(ctx, next.ID)
		if err != nil || cleaned.Body == "[来源已删除]" {
			break
		}
	}
	if err != nil || cleaned.Body != "[来源已删除]" || cleaned.ReviewStatus != "WITHDRAWN" {
		t.Fatalf("withdrawn content not cleaned: %v %#v", err, cleaned)
	}
	var copies int
	if err = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM knowledge_import_rows WHERE import_id=? AND input_data IS NOT NULL`, preflight.ID).Scan(&copies); err != nil || copies != 1 {
		t.Fatalf("withdrawn import copies not cleared (only invalid{} row may remain): count=%d err=%v", copies, err)
	}
	var audit string
	if err = db.QueryRowContext(ctx, `SELECT CAST(metadata AS CHAR) FROM admin_audit WHERE target_id=? AND action='import.accepted' ORDER BY created_at LIMIT 1`, preflight.ID).Scan(&audit); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(audit, "事务") || strings.Contains(audit, "正文") {
		t.Fatal("audit stored knowledge body")
	}
	storageSource, err := service.CreateSource(ctx, actor, knowledge.SourceInput{Name: "撤销存储许可测试", Kind: "ORIGINAL", RightsHolder: "测试作者", LicenseEvidence: "原创测试许可", Contact: "storage@test.invalid", AllowStorage: true})
	if err != nil {
		t.Fatal(err)
	}
	storageSource, err = service.UpdateSource(ctx, actor, storageSource.ID, storageSource.Version, knowledge.SourceInput{Name: storageSource.Name, Kind: storageSource.Kind, RightsHolder: storageSource.RightsHolder, LicenseEvidence: storageSource.LicenseEvidence, Contact: storageSource.Contact, AllowStorage: false})
	if err != nil || storageSource.State != "WITHDRAWN" {
		t.Fatal("storage revoke did not withdraw source", err)
	}
	if _, err = service.UpdateSource(ctx, actor, storageSource.ID, storageSource.Version, knowledge.SourceInput{Name: storageSource.Name, Kind: storageSource.Kind, RightsHolder: storageSource.RightsHolder, LicenseEvidence: storageSource.LicenseEvidence, Contact: storageSource.Contact, AllowStorage: true}); err == nil {
		t.Fatal("withdrawn source resurrected by toggling permission")
	}
	if err = guard.Grant(ctx, actor, actor, admin.SourceWrite, false); err != nil {
		t.Fatal(err)
	}
	denied = httptest.NewRecorder()
	adminHandler.ServeHTTP(denied, httptest.NewRequest("POST", "/api/v1/admin/sources", strings.NewReader(`{}`)))
	if denied.Code != 403 {
		t.Fatal("revoked admin capability remained effective")
	}
}
func containsVersion(result retrieval.Result, id string) bool {
	for _, e := range result.Items {
		if e.VersionID == id {
			return true
		}
	}
	return false
}
