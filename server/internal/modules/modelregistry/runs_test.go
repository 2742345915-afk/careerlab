package modelregistry

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	mysqlplatform "careerlab/server/internal/platform/mysql"
)

func TestModelRunRejectsBodyAndUntrustedCallers(t *testing.T) {
	handler := New(nil, func(*http.Request) (string, error) { return "test-account", nil }, "internal-test-token")
	for _, input := range []struct {
		body, token string
		want        int
	}{{`{}`, "", 403}, {`{"prompt":"private text"}`, "internal-test-token", 503}} {
		req := httptest.NewRequest("POST", "/api/v1/internal/model-runs", strings.NewReader(input.body))
		req.Header.Set("X-Service-Token", input.token)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != input.want {
			t.Fatalf("status=%d want%d", rec.Code, input.want)
		}
	}
	input := Input{RequestID: "request-123", Role: "QUESTION", Model: "test-model", PromptVersion: "question-v1", ParameterHash: strings.Repeat("a", 64), DurationMS: 20}
	if !valid(input) {
		t.Fatal("null unknown usage invalid")
	}
	negative := int64(-1)
	input.InputTokens = &negative
	if valid(input) {
		t.Fatal("negative tokens accepted")
	}
	input.InputTokens = nil
	cost := "0.001"
	input.Cost = &cost
	if valid(input) {
		t.Fatal("cost without currency accepted")
	}
	input.Currency = "USD"
	if !valid(input) {
		t.Fatal("exact known decimal cost rejected")
	}
}
func TestMySQLModelRunIdempotencyAndOpaqueList(t *testing.T) {
	dsn := os.Getenv("MYSQL_TEST_DSN")
	if dsn == "" {
		t.Skip("set MYSQL_TEST_DSN for actual MySQL metadata persistence")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	db, err := mysqlplatform.Open(ctx, dsn, "", true)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	service := &Service{DB: db}
	owner := "metadata-owner-" + time.Now().Format("150405.000000000")
	input := Input{RequestID: "metadata-request-" + time.Now().Format("150405.000000000"), Role: "PLAN", Model: "explicit-test-double", PromptVersion: "plan-v1", ParameterHash: strings.Repeat("a", 64), DurationMS: 12}
	first, replayed, err := service.Record(ctx, owner, input)
	if err != nil || replayed {
		t.Fatal(err)
	}
	defer db.ExecContext(context.Background(), `DELETE FROM model_runs WHERE id=?`, first.ID)
	second, replayed, err := service.Record(ctx, owner, input)
	if err != nil || !replayed || second.ID != first.ID {
		t.Fatal("metadata replay changed durable identity", err)
	}
	input.DurationMS++
	if _, _, err = service.Record(ctx, owner, input); err == nil {
		t.Fatal("changed metadata silently overwrote first record")
	}
	items, err := service.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, item := range items {
		if item.ID != first.ID {
			continue
		}
		found = true
		body, _ := json.Marshal(item)
		if strings.Contains(string(body), owner) || item.InputTokens != nil || item.Cost != nil {
			t.Fatal("metadata exposed account id or invented usage")
		}
	}
	if !found {
		t.Fatal("durable metadata not listed")
	}
	handler := New(db, func(*http.Request) (string, error) { return owner, nil }, "internal-test-token")
	req := httptest.NewRequest("POST", "/api/v1/internal/model-runs", strings.NewReader(`{"prompt":"private text"}`))
	req.Header.Set("X-Service-Token", "internal-test-token")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != 400 {
		t.Fatal("arbitrary prompt field accepted")
	}
}
