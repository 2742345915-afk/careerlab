package catalog_test

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"careerlab/server/internal/modules/admin"
	"careerlab/server/internal/modules/catalog"
	planmodule "careerlab/server/internal/modules/interview"
	mysqlplatform "careerlab/server/internal/platform/mysql"
)

func TestSupportedCatalogValidation(t *testing.T) {
	for kind, value := range catalog.Defaults() {
		body, _ := json.Marshal(value)
		if _, err := catalog.Validate(kind, body); err != nil {
			t.Fatalf("default%s:%v", kind, err)
		}
	}
	if _, err := catalog.Validate(catalog.ProblemKind, json.RawMessage(`{"problemId":"arbitrary-new-algorithm","protocolVersion":"new-v1","title":"unsupported","rightsHolder":"author","licenseEvidence":"original"}`)); err == nil {
		t.Fatal("unregistered executable protocol accepted")
	}
	if _, err := catalog.Validate(catalog.RubricKind, json.RawMessage(`{"dimensions":{},"textStageWeights":{},"codingStageWeights":{}}`)); err == nil {
		t.Fatal("missing rubric dimensions accepted")
	}
}
func TestMySQLCatalogPublicationRollbackAndFrozenPlans(t *testing.T) {
	dsn := os.Getenv("MYSQL_TEST_DSN")
	if dsn == "" {
		t.Skip("set MYSQL_TEST_DSN for actual MySQL catalog integration")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	db, err := mysqlplatform.Open(ctx, dsn, "", true)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	service := &catalog.Service{DB: db, Audit: admin.Audit}
	heads, err := service.Heads(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var original catalog.Head
	for _, head := range heads {
		if head.Kind == catalog.TemplateKind {
			original = head
		}
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		current, e := service.Heads(cleanup)
		if e != nil {
			t.Error(e)
			return
		}
		for _, head := range current {
			if head.Kind != catalog.TemplateKind {
				continue
			}
			if original.ActiveVersionID != nil {
				_, e = service.Activate(cleanup, "catalog-test", *original.ActiveVersionID, head.Revision)
			} else {
				e = service.Deactivate(cleanup, "catalog-test", catalog.TemplateKind, head.Revision)
			}
			if e != nil {
				t.Error(e)
			}
		}
	}()
	config := catalog.Template{FoundationTarget: "服务端模板冻结测试", ExperienceTarget: "原始经历核对测试", FollowUpLimit: 1}
	body, _ := json.Marshal(config)
	created, err := service.Create(ctx, "catalog-test", catalog.Input{Kind: catalog.TemplateKind, Name: "版本发布集成测试", Payload: body})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = service.Activate(ctx, "catalog-test", created.ID, original.Revision); err == nil {
		t.Fatal("unvalidated draft published")
	}
	validated, err := service.Validate(ctx, "catalog-test", created.ID)
	if err != nil || validated.State != "VALIDATED" {
		t.Fatal(err, validated.State)
	}
	published, err := service.Activate(ctx, "catalog-test", created.ID, original.Revision)
	if err != nil || !published.Active {
		t.Fatal(err)
	}
	frozen, err := catalog.FreezePlan(ctx, db, planmodule.DefaultPlan("catalog-interview", 3, false))
	if err != nil {
		t.Fatal(err)
	}
	if frozen.TemplateVersion != created.ID || frozen.FollowUpLimit != 1 || frozen.Slots[0].Target != config.FoundationTarget || frozen.Hash != planmodule.Rehash(frozen) {
		t.Fatal("active template did not enter actual frozen plan", frozen)
	}
	if _, err = service.Activate(ctx, "catalog-test", created.ID, original.Revision); err == nil {
		t.Fatal("stale head revision published")
	}
	if _, err = service.Validate(ctx, "catalog-test", created.ID); err == nil {
		t.Fatal("published immutable config revalidated in place")
	}
	if err = service.Deactivate(ctx, "catalog-test", catalog.TemplateKind, original.Revision+1); err != nil {
		t.Fatal(err)
	}
	if frozen.Slots[0].Target != config.FoundationTarget || frozen.TemplateVersion != created.ID {
		t.Fatal("old plan changed after catalog reset")
	}
	next, err := catalog.FreezePlan(ctx, db, planmodule.DefaultPlan("next-interview", 3, false))
	if err != nil || next.TemplateVersion == created.ID {
		t.Fatal("reset failed for new interviews", err)
	}
}
