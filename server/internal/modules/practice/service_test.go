package practice

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"careerlab/server/internal/platform/outbox"
	driver "github.com/go-sql-driver/mysql"
)

func TestValidationRejectsPastAndUnsafeMeetingURL(t *testing.T) {
	valid := CreateInput{Title: "Go事务共练", StartsAt: time.Now().Add(2 * time.Hour), EndsAt: time.Now().Add(3 * time.Hour), RegistrationDeadline: time.Now().Add(time.Hour), Capacity: 1, Visibility: "PUBLIC"}
	if err := validate(&valid); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*CreateInput){func(v *CreateInput) { v.Capacity = 0 }, func(v *CreateInput) { v.MeetingURL = "http://untrusted.test" }, func(v *CreateInput) { v.MeetingURL = "https://user:pass@example.test" }, func(v *CreateInput) { v.RegistrationDeadline = v.StartsAt.Add(time.Minute) }, func(v *CreateInput) { v.StartsAt = time.Now().Add(-time.Hour) }} {
		v := valid
		change(&v)
		if err := validate(&v); err == nil {
			t.Fatal("invalid practice input accepted")
		}
	}
}

// This test requires a separate, already migrated MySQL test database. It never
// creates a database, launches a local daemon or falls back to a local file.
func TestMySQLLastSeatConcurrencyAndTransactionalNotifications(t *testing.T) {
	dsn := os.Getenv("MYSQL_TEST_DSN")
	if dsn == "" {
		t.Skip("MYSQL_TEST_DSN absent; real MySQL concurrency not executed")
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
	db.SetMaxOpenConns(20)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	if err = db.PingContext(ctx); err != nil {
		t.Fatal(err)
	}
	prefix := outbox.NewID("practice_test")
	users := make([]string, 102)

	var practiceID string
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if practiceID != "" {
			_, _ = db.ExecContext(cleanupCtx, `DELETE n FROM notification_notifications n JOIN platform_outbox o ON o.event_id=n.event_id WHERE o.aggregate_id=?`, practiceID)
			_, _ = db.ExecContext(cleanupCtx, `DELETE i FROM platform_inbox i JOIN platform_outbox o ON o.event_id=i.event_id WHERE o.aggregate_id=?`, practiceID)
			_, _ = db.ExecContext(cleanupCtx, `DELETE FROM platform_outbox WHERE aggregate_id=?`, practiceID)
			_, _ = db.ExecContext(cleanupCtx, `DELETE FROM practice_registrations WHERE session_id=?`, practiceID)
			_, _ = db.ExecContext(cleanupCtx, `DELETE FROM practice_sessions WHERE id=?`, practiceID)
		}
		for _, uid := range users {
			if uid == "" {
				continue
			}
			_, _ = db.ExecContext(cleanupCtx, `DELETE FROM practice_requests WHERE actor_id=?`, uid)
			_, _ = db.ExecContext(cleanupCtx, `DELETE FROM account_users WHERE id=?`, uid)
		}
	})
	for index := range users {
		users[index] = fmt.Sprintf("%s_%03d", prefix, index)
		payload, _ := json.Marshal(map[string]string{"id": users[index]})
		if _, err = db.ExecContext(ctx, `INSERT INTO account_users(id,email,payload) VALUES(?,?,?)`, users[index], users[index]+"@example.test", payload); err != nil {
			t.Fatal(err)
		}
	}
	s := &Service{Pool: db}
	in := CreateInput{RequestID: prefix + "_create", Title: "最后一席并发测试", StartsAt: time.Now().UTC().Add(2 * time.Hour), EndsAt: time.Now().UTC().Add(3 * time.Hour), RegistrationDeadline: time.Now().UTC().Add(time.Hour), Capacity: 1, Visibility: "PUBLIC"}
	created, err := s.Create(ctx, users[0], in)
	if err != nil {
		t.Fatal(err)
	}
	var p Session
	if err = json.Unmarshal(created, &p); err != nil {
		t.Fatal(err)
	}
	practiceID = p.ID
	if p.ConfirmedCount != 0 {
		t.Fatal("organizer automatically occupied a seat")
	}
	if _, err = s.Publish(ctx, users[0], p.ID, Command{RequestID: prefix + "_publish", ExpectedVersion: p.Version}); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	results := make(chan Registration, 100)
	failures := make(chan error, 100)
	for index := 1; index <= 100; index++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			raw, err := s.Register(ctx, users[index], p.ID, Command{RequestID: fmt.Sprintf("%s_reg_%d", prefix, index), AutoPromote: true})
			if err != nil {
				failures <- err
				return
			}
			var r Registration
			if err = json.Unmarshal(raw, &r); err != nil {
				failures <- err
				return
			}
			results <- r
		}(index)
	}
	wg.Wait()
	close(results)
	close(failures)
	for err := range failures {
		t.Error(err)
	}
	if t.Failed() {
		return
	}
	confirmed, waitlisted := 0, 0
	var winner Registration
	for result := range results {
		if result.Status == "CONFIRMED" {
			confirmed++
			winner = result
		} else if result.Status == "WAITLISTED" {
			waitlisted++
		} else {
			t.Fatalf("unexpected registration status %s", result.Status)
		}
	}
	if confirmed != 1 || waitlisted != 99 {
		t.Fatalf("oversold or lost registrations: confirmed=%d waitlisted=%d", confirmed, waitlisted)
	}
	var firstWaiting string
	if err = db.QueryRowContext(ctx, `SELECT user_id FROM practice_registrations WHERE session_id=? AND status='WAITLISTED' ORDER BY queue_order LIMIT 1`, p.ID).Scan(&firstWaiting); err != nil {
		t.Fatal(err)
	}
	if _, err = s.CancelRegistration(ctx, winner.UserID, p.ID, Command{RequestID: prefix + "_cancel_winner"}); err != nil {
		t.Fatal(err)
	}
	var promoted string
	if err = db.QueryRowContext(ctx, `SELECT user_id FROM practice_registrations WHERE session_id=? AND status='CONFIRMED'`, p.ID).Scan(&promoted); err != nil {
		t.Fatal(err)
	}
	if promoted != firstWaiting {
		t.Fatal("promotion did not follow server queue order")
	}
	// A completed request can be retried; it neither adds an outbox event nor
	// overwrites the durable cancellation response with the newer aggregate.
	var before, after int
	_ = db.QueryRowContext(ctx, `SELECT count(*) FROM platform_outbox WHERE aggregate_id=?`, p.ID).Scan(&before)
	if _, err = s.CancelRegistration(ctx, winner.UserID, p.ID, Command{RequestID: prefix + "_cancel_winner"}); err != nil {
		t.Fatal(err)
	}
	_ = db.QueryRowContext(ctx, `SELECT count(*) FROM platform_outbox WHERE aggregate_id=?`, p.ID).Scan(&after)
	if after != before {
		t.Fatal("replayed request repeated outbox event")
	}
	var envelope outbox.Event
	if err = db.QueryRowContext(ctx, `SELECT event_id,aggregate_id,aggregate_version,event_type,recipient_id,trace_id,payload,created_at FROM platform_outbox WHERE aggregate_id=? ORDER BY created_at LIMIT 1`, p.ID).Scan(&envelope.ID, &envelope.Aggregate, &envelope.Version, &envelope.Type, &envelope.Recipient, &envelope.TraceID, &envelope.Payload, &envelope.CreatedAt); err != nil {
		t.Fatal(err)
	}
	for index := 0; index < 2; index++ {
		if err = outbox.Deliver(ctx, db, envelope); err != nil {
			t.Fatal(err)
		}
	}
	var messages int
	if err = db.QueryRowContext(ctx, `SELECT count(*) FROM notification_notifications WHERE event_id=?`, envelope.ID).Scan(&messages); err != nil {
		t.Fatal(err)
	}
	if messages != 1 {
		t.Fatal("duplicate delivery created duplicate notifications")
	}
	forged := envelope
	forged.Recipient = users[101]
	if err = outbox.Deliver(ctx, db, forged); err == nil {
		t.Fatal("forged event recipient accepted")
	}
	// Exhausted requests and broker absence do not roll back registrations.
	got, err := s.Get(ctx, users[0], p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.ConfirmedCount != 1 {
		t.Fatalf("invalid final occupancy %d", got.ConfirmedCount)
	}
}
