package memory

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"careerlab/server/internal/platform/outbox"
	driver "github.com/go-sql-driver/mysql"
)

type sourceFixture struct {
	mu    sync.Mutex
	owner string
	valid bool
}

func (p *sourceFixture) ValidateMemorySource(_ context.Context, owner string, ref SourceRef) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.valid || owner != p.owner || ref.Kind != "INTERVIEW" || ref.ID != "interview-fixture" || ref.Version != 1 || ref.TurnID != "" && ref.TurnID != "turn-fixture" {
		return errors.New("source not authorized")
	}
	return nil
}

func TestExplicitConfirmationAndHistoricalConsent(t *testing.T) {
	in := Input{Category: "GOAL", Content: "练习Go事务"}
	if err := validateInput(in, false); err == nil {
		t.Fatal("unconfirmed long-term memory accepted")
	}
	if err := validateInput(in, true); err != nil {
		t.Fatal(err)
	}
	in.Confirmed = true
	if err := validateInput(in, true); err == nil {
		t.Fatal("proposal auto-confirmed")
	}
	in.Category = "HISTORICAL_FEEDBACK"
	if err := validateInput(in, false); err == nil {
		t.Fatal("historical reuse without source/consent accepted")
	}
	in.AllowHistoryReuse = true
	in.Sources = []SourceRef{{Kind: "INTERVIEW", ID: "session", Version: 1}}
	if err := validateInput(in, false); err != nil {
		t.Fatal(err)
	}
}

func TestMySQLConfirmedMemoryLifecycleAndSourceInvalidation(t *testing.T) {
	dsn := os.Getenv("MYSQL_TEST_DSN")
	if dsn == "" {
		t.Skip("MYSQL_TEST_DSN absent; real MySQL memory lifecycle not executed")
	}
	cfg, err := driver.ParseDSN(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ParseTime = true
	cfg.Loc = time.UTC
	if cfg.Params == nil {
		cfg.Params = map[string]string{}
	}
	cfg.Params["time_zone"] = "'+00:00'"
	db, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	owner := outbox.NewID("memory_test")
	other := outbox.NewID("memory_other")
	users := []string{}
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		for _, uid := range users {
			_, _ = db.ExecContext(cleanup, `DELETE s FROM memory_sources s JOIN memory_entries m ON m.id=s.entry_id WHERE m.owner_id=?`, uid)
			_, _ = db.ExecContext(cleanup, `DELETE FROM memory_entries WHERE owner_id=?`, uid)
			_, _ = db.ExecContext(cleanup, `DELETE FROM memory_summaries WHERE owner_id=?`, uid)
			_, _ = db.ExecContext(cleanup, `DELETE FROM memory_requests WHERE actor_id=?`, uid)
			_, _ = db.ExecContext(cleanup, `DELETE FROM account_users WHERE id=?`, uid)
		}
	})
	for _, uid := range []string{owner, other} {
		payload, _ := json.Marshal(map[string]string{"id": uid})
		if _, err = db.ExecContext(ctx, `INSERT INTO account_users(id,email,payload)VALUES(?,?,?)`, uid, uid+"@example.test", payload); err != nil {
			t.Fatal(err)
		}
		users = append(users, uid)
	}
	port := &sourceFixture{owner: owner, valid: true}
	s := &Service{DB: db, Sources: port}
	in := Input{RequestID: owner + "_propose", Category: "HISTORICAL_FEEDBACK", Content: "下次说明事务重放与取消的处理边界", Sources: []SourceRef{{Kind: "INTERVIEW", ID: "interview-fixture", Version: 1, TurnID: "turn-fixture"}}}
	raw, err := s.Create(ctx, owner, in, true)
	if err != nil {
		t.Fatal(err)
	}
	var item Entry
	if err = json.Unmarshal(raw, &item); err != nil {
		t.Fatal(err)
	}
	if active, err := s.ActiveForModel(ctx, owner); err != nil || len(active) != 0 {
		t.Fatal("unconfirmed proposal entered model memory")
	}
	if _, err = s.Get(ctx, other, item.ID); err == nil {
		t.Fatal("cross-account memory read succeeded")
	}
	if _, err = s.Transition(ctx, owner, item.ID, "accept", Command{RequestID: owner + "_missing_consent", ExpectedVersion: item.Version, Confirmed: true}); err == nil {
		t.Fatal("historical feedback accepted without reuse consent")
	}
	raw, err = s.Transition(ctx, owner, item.ID, "accept", Command{RequestID: owner + "_accept", ExpectedVersion: item.Version, Confirmed: true, AllowHistoryReuse: true})
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(raw, &item); err != nil {
		t.Fatal(err)
	}
	if active, err := s.ActiveForModel(ctx, owner); err != nil || len(active) != 1 || active[0].ConfirmedAt == nil {
		t.Fatal("confirmed authorized memory unavailable")
	}
	if _, err = s.Update(ctx, owner, item.ID, Input{RequestID: owner + "_stale_edit", ExpectedVersion: item.Version - 1, Confirmed: true, AllowHistoryReuse: true, Content: "更新偏好"}); err == nil {
		t.Fatal("stale memory version overwrite accepted")
	}
	summaryRaw, err := s.SaveSummary(ctx, owner, "interview-fixture", SummaryInput{RequestID: owner + "_summary", SourceVersion: 1, Content: "保留原回答不变的派生摘要", TurnIDs: []string{"turn-fixture"}})
	if err != nil {
		t.Fatal(err)
	}
	var summary Summary
	if err = json.Unmarshal(summaryRaw, &summary); err != nil || summary.TurnIDs[0] != "turn-fixture" {
		t.Fatalf("summary lost source anchors: %v", err)
	}
	port.mu.Lock()
	port.valid = false
	port.mu.Unlock()
	if active, err := s.ActiveForModel(ctx, owner); err != nil || len(active) != 0 {
		t.Fatal("revoked source still entered model context")
	}
	if got, err := s.Summary(ctx, owner, "interview-fixture"); err != nil || got.Content != "" || got.State != "INVALIDATED" {
		t.Fatal("revoked source summary body remained readable")
	}
	if err = s.InvalidateSource(ctx, owner, "INTERVIEW", "interview-fixture"); err != nil {
		t.Fatal(err)
	}
	var body string
	if err = db.QueryRowContext(ctx, `SELECT content FROM memory_entries WHERE id=?`, item.ID).Scan(&body); err != nil || body != "" {
		t.Fatal("invalidation did not erase derived memory")
	}
	rows, err := db.QueryContext(ctx, `SELECT response FROM memory_requests WHERE actor_id=?`, owner)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var response []byte
		if err = rows.Scan(&response); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		if strings.Contains(string(response), "下次说明") || strings.Contains(string(response), "派生摘要") {
			rows.Close()
			t.Fatal("invalidated private text retained in request receipt")
		}
	}
	rows.Close()
	manualRaw, err := s.Create(ctx, owner, Input{RequestID: owner + "_manual", Category: "PREFERENCE", Content: "喜欢用Go写练习", Confirmed: true}, false)
	if err != nil {
		t.Fatal(err)
	}
	var manual Entry
	_ = json.Unmarshal(manualRaw, &manual)
	if _, err = s.Transition(ctx, owner, manual.ID, "delete", Command{RequestID: owner + "_delete", ExpectedVersion: manual.Version}); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Get(ctx, owner, manual.ID); err != nil || got.Content != "" || got.State != "DELETED" {
		t.Fatal("deleted memory retained usable content")
	}
	var receipt string
	if err = db.QueryRowContext(ctx, `SELECT response FROM memory_requests WHERE actor_id=? AND request_id=?`, owner, owner+"_manual").Scan(&receipt); err != nil || strings.Contains(receipt, "喜欢用Go") {
		t.Fatal("deleted memory retained private receipt body")
	}
}
