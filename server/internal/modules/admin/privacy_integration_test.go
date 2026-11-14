package admin_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"careerlab/server/internal/modules/account"
	"careerlab/server/internal/modules/admin"
	"careerlab/server/internal/modules/catalog"
	"careerlab/server/internal/modules/knowledge"
	"careerlab/server/internal/modules/modelregistry"
	mysqlplatform "careerlab/server/internal/platform/mysql"
)

func TestMySQLAccountErasesOperatorDraftsWithoutRevokingPublicRights(t *testing.T) {
	dsn := os.Getenv("MYSQL_TEST_DSN")
	if dsn == "" {
		t.Skip("MYSQL_TEST_DSN absent; real account cleanup transaction not executed")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	db, err := mysqlplatform.Open(ctx, dsn, "", true)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	owner, other := knowledge.ID("privacy_admin"), knowledge.ID("privacy_other")
	for _, id := range []string{owner, other} {
		payload, _ := json.Marshal(map[string]string{"id": id, "email": id + "@test.invalid"})
		if _, err = db.ExecContext(ctx, `INSERT INTO account_users(id,email,payload) VALUES(?,?,?)`, id, id+"@test.invalid", payload); err != nil {
			t.Fatal(err)
		}
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		for _, query := range []string{
			`DELETE c FROM knowledge_chunks c JOIN knowledge_versions v ON v.id=c.version_id WHERE v.created_by IN (?,?)`,
			`DELETE j FROM knowledge_index_jobs j JOIN knowledge_versions v ON v.id=j.version_id WHERE v.created_by IN (?,?)`,
			`DELETE r FROM knowledge_import_rows r JOIN knowledge_imports i ON i.id=r.import_id WHERE i.created_by IN (?,?)`,
			`DELETE FROM knowledge_imports WHERE created_by IN (?,?)`,
			`DELETE FROM knowledge_versions WHERE created_by IN (?,?)`,
			`DELETE d FROM knowledge_documents d JOIN knowledge_sources s ON s.id=d.source_id WHERE s.created_by IN (?,?)`,
			`DELETE FROM knowledge_sources WHERE created_by IN (?,?)`,
			`DELETE FROM catalog_versions WHERE created_by IN (?,?)`,
			`DELETE FROM model_runs WHERE owner_id IN (?,?)`,
			`DELETE FROM admin_audit WHERE actor_id IN (?,?)`,
			`DELETE FROM admin_grants WHERE user_id IN (?,?)`,
			`DELETE FROM account_users WHERE id IN (?,?)`,
		} {
			if _, e := db.ExecContext(cleanup, query, owner, other); e != nil {
				t.Error(e)
			}
		}
	}()
	guard := &admin.Service{DB: db}
	if err = admin.Bootstrap(ctx, db, owner+"@test.invalid"); err != nil {
		t.Fatal(err)
	}
	service := knowledge.New(db, guard.Require, admin.Audit)
	sourceInput := knowledge.SourceInput{Name: "其他权利人已许可资料", Kind: "LICENSED_DATASET", RightsHolder: "独立权利作者", LicenseEvidence: "测试许可不因操作员注销终止", Contact: "rights@test.invalid", AllowStorage: true, AllowModel: true}
	source, err := service.CreateSource(ctx, owner, sourceInput)
	if err != nil {
		t.Fatal(err)
	}
	model, display := true, false
	row := knowledge.RowInput{SourceID: source.ID, ContentType: "TECHNICAL", Title: "私人待审稿", Body: "这是待审个人输入而非公共许可真值", RightsStatement: "测试原创", JobDirection: "Go", AllowModel: &model, AllowDisplay: &display}
	create := func(actor, text string) (knowledge.Import, string) {
		row.Body = text
		body, _ := json.Marshal(row)
		pre, e := service.Preflight(ctx, actor, "JSONL", string(body))
		if e != nil {
			t.Fatal(e)
		}
		accepted, e := service.AcceptImport(ctx, actor, pre.ID, []int{1})
		if e != nil {
			t.Fatal(e)
		}
		return accepted, accepted.Rows[0].VersionID
	}
	privateImport, privateID := create(owner, row.Body)
	_, publicID := create(owner, "这段已批准公共资料属于独立许可作者")
	public, err := service.Review(ctx, owner, publicID, "SUBMIT", "", 1)
	if err != nil {
		t.Fatal(err)
	}
	public, err = service.Review(ctx, owner, publicID, "APPROVE", "", public.Revision)
	if err != nil {
		t.Fatal(err)
	}
	_, otherID := create(other, "其他操作员的未发布输入不属于被删除账号")
	registry := &modelregistry.Service{DB: db}
	input := modelregistry.Input{RequestID: "privacy-model-request", Role: "PLAN", Model: "test-fixture", PromptVersion: "v1", ParameterHash: strings.Repeat("a", 64), DurationMS: 1}
	if _, _, err = registry.Record(ctx, owner, input); err != nil {
		t.Fatal(err)
	}
	catalogs := &catalog.Service{DB: db, Audit: admin.Audit}
	payload, _ := json.Marshal(catalog.Defaults()[catalog.TemplateKind])
	draft, err := catalogs.Create(ctx, owner, catalog.Input{Kind: catalog.TemplateKind, Name: "私人配置草稿", Payload: payload})
	if err != nil {
		t.Fatal(err)
	}
	// A failure in any later account-deletion hook rolls all cleanup back.
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = admin.DeleteAccountTx(ctx, tx, owner); err != nil {
		tx.Rollback()
		t.Fatal(err)
	}
	if err = tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if err = guard.Require(ctx, owner, admin.SourceWrite); err != nil {
		t.Fatal("rolled-back cleanup removed grants", err)
	}
	tx, err = db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	var lock int
	if err = tx.QueryRowContext(ctx, `SELECT id FROM platform_core_lock WHERE id=1 FOR UPDATE`).Scan(&lock); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.ExecContext(ctx, `UPDATE account_users SET payload=JSON_SET(payload,'$.deleted',true,'$.email','') WHERE id=?`, owner); err != nil {
		t.Fatal(err)
	}
	if err = admin.DeleteAccountTx(ctx, tx, owner); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	private, err := service.GetVersion(ctx, privateID)
	if err != nil || private.Body != "[账号已删除]" || private.ReviewStatus != "WITHDRAWN" {
		t.Fatal("personal unpublished body survived", err)
	}
	retained, err := service.GetVersion(ctx, publicID)
	if err != nil || retained.Body != public.Body || retained.ReviewStatus != "APPROVED" {
		t.Fatal("operator deletion revoked somebody else's public license", err)
	}
	untouched, err := service.GetVersion(ctx, otherID)
	if err != nil || untouched.Body == "[账号已删除]" {
		t.Fatal("other operator draft changed", err)
	}
	var copies int
	if err = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM knowledge_import_rows WHERE import_id=? AND input_data IS NOT NULL`, privateImport.ID).Scan(&copies); err != nil || copies != 0 {
		t.Fatal("personal import copy survived", err)
	}
	deletedDraft, err := catalogs.Get(ctx, draft.ID)
	if err != nil || deletedDraft.State != "DELETED" || string(deletedDraft.Payload) != "{}" {
		t.Fatal("unpublished configuration survived", err)
	}
	if _, err = service.CreateSource(ctx, owner, sourceInput); !errors.Is(err, account.ErrUnauthenticated) {
		t.Fatal("late source creation accepted", err)
	}
	if _, _, err = registry.Record(ctx, owner, input); !errors.Is(err, account.ErrUnauthenticated) {
		t.Fatal("late model metadata accepted", err)
	}
	if _, err = catalogs.Create(ctx, owner, catalog.Input{Kind: catalog.TemplateKind, Name: "late", Payload: payload}); !errors.Is(err, account.ErrUnauthenticated) {
		t.Fatal("late configuration accepted", err)
	}
	if err = guard.Require(ctx, owner, admin.SourceWrite); err == nil {
		t.Fatal("deleted operator retained management capability")
	}
}
