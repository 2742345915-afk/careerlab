package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestMySQLIsRequiredWithoutExplicitTestAdapter(t *testing.T) {
	s, err := New(Config{})
	if s != nil || err == nil || !strings.Contains(err.Error(), "MYSQL_DSN") {
		t.Fatalf("default startup must not create local business data: server=%v err=%v", s, err)
	}
}

func mysqlTestServers(t *testing.T) (*Server, *Server) {
	t.Helper()
	url := os.Getenv("MYSQL_TEST_DSN")
	if url == "" {
		t.Skip("set MYSQL_TEST_DSN to a disposable MySQL database for real integration tests")
	}
	cfg := Config{DatabaseDSN: url, RunMigrations: true, ServiceToken: "test-service-token", AllowedOrigins: []string{"http://localhost:3001"}}
	a, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	cfg.RunMigrations = false
	b, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.Close)
	return a, b
}

func TestMySQLCommitRollbackAndConstraints(t *testing.T) {
	a, b := mysqlTestServers(t)
	ctx := context.Background()
	uid := id("mysqluser")
	email := uid + "@integration.test"
	want := errors.New("intentional callback rollback")
	err := a.update(ctx, func(d *Data) error {
		d.Users[uid] = userRecord{ID: uid, Email: email, Name: "rollback", Hash: "hash", Salt: "salt"}
		return want
	})
	if !errors.Is(err, want) {
		t.Fatalf("callback rollback: %v", err)
	}
	var count int
	if err := b.Pool().QueryRowContext(ctx, `SELECT count(*) FROM account_users WHERE id=?`, uid).Scan(&count); err != nil || count != 0 {
		t.Fatalf("rollback persisted: count=%d err=%v", count, err)
	}
	err = a.update(ctx, func(d *Data) error {
		d.Users[uid] = userRecord{ID: uid, Email: email, Name: "committed", Hash: "hash", Salt: "salt"}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	uid2 := id("mysqluser")
	err = b.update(ctx, func(d *Data) error {
		d.Users[uid2] = userRecord{ID: uid2, Email: email, Name: "duplicate", Hash: "hash", Salt: "salt"}
		return nil
	})
	if err == nil {
		t.Fatal("SQL unique email constraint did not reject duplicate")
	}
	if err := a.Pool().QueryRowContext(ctx, `SELECT count(*) FROM account_users WHERE id=?`, uid2).Scan(&count); err != nil || count != 0 {
		t.Fatalf("constraint failure partially persisted: count=%d err=%v", count, err)
	}
	if err := b.view(ctx, func(d Data) error {
		if d.Users[uid].Name != "committed" {
			return errors.New("second pool did not observe commit")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// Cancellation is passed to a real lock wait and aborts without any mutation.
	tx, err := a.Pool().BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `SELECT id FROM platform_core_lock WHERE id=1 FOR UPDATE`); err != nil {
		t.Fatal(err)
	}
	blocked, cancel := context.WithTimeout(ctx, 75*time.Millisecond)
	defer cancel()
	called := false
	err = b.update(blocked, func(d *Data) error { called = true; return nil })
	if err == nil || called {
		t.Fatalf("cancelled database lock wait ran mutation: called=%v err=%v", called, err)
	}
}

func TestMySQLCrossInstanceRunAndCancel(t *testing.T) {
	a, b := mysqlTestServers(t)
	email := fmt.Sprintf("mysql-%d@integration.test", time.Now().UnixNano())
	c := account(t, a, email)
	first := interview(t, a, c, false)
	second := interview(t, b, c, false)
	type result struct {
		code        int
		body        string
		interviewID string
	}
	results := make(chan result, 2)
	var wg sync.WaitGroup
	for index, item := range []*Interview{first, second} {
		wg.Add(1)
		go func(index int, item *Interview) {
			defer wg.Done()
			server := a
			if index == 1 {
				server = b
			}
			w := call(t, server, "POST", "/api/v1/interviews/"+item.ID+"/start", map[string]any{"requestId": fmt.Sprintf("mysql-start-request-%d", index), "expectedVersion": item.Version}, c, false)
			results <- result{w.Code, w.Body.String(), item.ID}
		}(index, item)
	}
	wg.Wait()
	close(results)
	var winner result
	wins, conflicts := 0, 0
	for result := range results {
		if result.code == http.StatusOK {
			winner = result
			wins++
		} else if result.code == http.StatusConflict && strings.Contains(result.body, "RUN_IN_PROGRESS") {
			conflicts++
		} else {
			t.Fatalf("unexpected concurrent result: %+v", result)
		}
	}
	if wins != 1 || conflicts != 1 {
		t.Fatalf("active run race wins=%d conflicts=%d", wins, conflicts)
	}
	w := call(t, b, "GET", "/api/v1/interviews/"+winner.interviewID, nil, c, false)
	mustStatus(t, w, 200)
	i := value[Interview](t, w)
	var run *Run
	for _, candidate := range i.Runs {
		if candidate.Status == "RUNNING" {
			run = candidate
		}
	}
	if run == nil {
		t.Fatal("committed active run absent from second instance")
	}
	w = call(t, b, "POST", "/api/v1/interviews/"+i.ID+"/control", map[string]any{"action": "CANCEL", "expectedVersion": i.Version, "requestId": run.RequestID}, c, false)
	mustStatus(t, w, 200)
	w = call(t, a, "POST", "/api/v1/interviews/"+i.ID+"/runs/"+run.ID+"/result", map[string]any{"question": "late result must be refused", "stage": "FOUNDATION", "kind": "MAIN", "evidenceIds": []string{}}, c, true)
	mustStatus(t, w, 409)
	w = call(t, a, "GET", "/api/v1/interviews/"+i.ID, nil, c, false)
	mustStatus(t, w, 200)
	i = value[Interview](t, w)
	if i.Runs[run.ID].Status != "CANCELLED" || len(i.Questions) != 0 {
		t.Fatal("late result overwrote cancelled transaction")
	}
	var active int
	if err := a.Pool().QueryRowContext(context.Background(), `SELECT count(*) FROM interview_generation_runs WHERE owner_id=(SELECT id FROM account_users WHERE email=?) AND status IN ('CREATED','RUNNING')`, email).Scan(&active); err != nil || active != 0 {
		t.Fatalf("active constraints not cleared active=%d err=%v", active, err)
	}
}
