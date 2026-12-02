package outbox

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"testing"
	"time"

	"careerlab/server/internal/platform/message"
	_ "github.com/go-sql-driver/mysql"
	"go.opentelemetry.io/otel/trace"
)

func TestMySQLRabbitMQPublishConsumeAndDuplicateDelivery(t *testing.T) {
	dsn, rabbitURL := os.Getenv("MYSQL_TEST_DSN"), os.Getenv("RABBITMQ_TEST_URL")
	if dsn == "" || rabbitURL == "" {
		t.Skip("MYSQL_TEST_DSN and RABBITMQ_TEST_URL required; no real RabbitMQ publish/consume was executed")
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	owner, eventID, aggregate := NewID("mq_test_user"), NewID("mq_test_event"), NewID("mq_test_practice")
	t.Cleanup(func() {
		clean, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		for _, statement := range []string{`DELETE FROM notification_notifications WHERE event_id=?`, `DELETE FROM platform_inbox WHERE event_id=?`, `DELETE FROM platform_consumer_failures WHERE event_id=?`, `DELETE FROM platform_outbox WHERE event_id=?`} {
			if _, err := db.ExecContext(clean, statement, eventID); err != nil {
				t.Errorf("owned event cleanup: %v", err)
			}
		}
		if _, err := db.ExecContext(clean, `DELETE FROM account_users WHERE id=?`, owner); err != nil {
			t.Errorf("owned account cleanup: %v", err)
		}
	})
	user, _ := json.Marshal(map[string]string{"id": owner})
	if _, err = db.ExecContext(ctx, `INSERT INTO account_users(id,email,payload) VALUES(?,?,?)`, owner, owner+"@integration.test", user); err != nil {
		t.Fatal(err)
	}
	event := Event{ID: eventID, Aggregate: aggregate, Version: 1, Type: "PRACTICE_CONFIRMED", Recipient: owner, Payload: json.RawMessage(`{}`), CreatedAt: time.Now().UTC()}
	traceID, _ := trace.TraceIDFromHex("4bf92f3577b34da6a3ce929d0e0e4736")
	spanID, _ := trace.SpanIDFromHex("00f067aa0ba902b7")
	traceCtx := trace.ContextWithSpanContext(ctx, trace.NewSpanContext(trace.SpanContextConfig{TraceID: traceID, SpanID: spanID, TraceFlags: trace.FlagsSampled}))
	event.Traceparent = "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = Enqueue(traceCtx, tx, owner, event.Type, aggregate, event.Version, ""); err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	if err = tx.QueryRowContext(ctx, `SELECT event_id FROM platform_outbox WHERE aggregate_id=?`, aggregate).Scan(&eventID); err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	event.ID = eventID
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	var storedTraceparent string
	if err = db.QueryRowContext(ctx, `SELECT traceparent FROM platform_outbox WHERE event_id=?`, eventID).Scan(&storedTraceparent); err != nil || storedTraceparent != event.Traceparent {
		t.Fatalf("outbox did not persist full traceparent %q: %v", storedTraceparent, err)
	}
	workerCtx, stopWorker := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- NewWorker(db, rabbitURL).Run(workerCtx) }()
	defer func() {
		stopWorker()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("worker exit: %v", err)
			}
		case <-time.After(3 * time.Second):
			t.Error("worker did not stop")
		}
	}()
	wait := func(check func() bool) {
		t.Helper()
		ticker := time.NewTicker(50 * time.Millisecond)
		defer ticker.Stop()
		for {
			if check() {
				return
			}
			select {
			case <-ctx.Done():
				t.Fatal("real broker delivery timed out")
			case <-ticker.C:
			}
		}
	}
	wait(func() bool {
		var count int
		err := db.QueryRowContext(ctx, `SELECT count(*) FROM platform_outbox o JOIN platform_inbox i ON i.event_id=o.event_id JOIN notification_notifications n ON n.event_id=o.event_id WHERE o.event_id=? AND o.state='PUBLISHED' AND n.recipient_id=?`, eventID, owner).Scan(&count)
		return err == nil && count == 1
	})
	broker, err := message.Connect(ctx, rabbitURL)
	if err != nil {
		t.Fatal("real RabbitMQ duplicate publisher unavailable")
	}
	defer broker.Close()
	body, _ := json.Marshal(event)
	if err = broker.Publish(ctx, message.Exchange, "notification", eventID, body, 0); err != nil {
		t.Fatal("real RabbitMQ duplicate publication failed")
	}
	// A subsequent marker in the same FIFO queue demonstrates the duplicate
	// was actually consumed before checking the unique effective notification.
	markerID := NewID("mq_test_marker")
	marker := event
	marker.ID = markerID
	marker.Aggregate = NewID("mq_test_marker_practice")
	t.Cleanup(func() {
		clean, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		for _, statement := range []string{`DELETE FROM notification_notifications WHERE event_id=?`, `DELETE FROM platform_inbox WHERE event_id=?`, `DELETE FROM platform_outbox WHERE event_id=?`} {
			_, _ = db.ExecContext(clean, statement, markerID)
		}
	})
	tx, err = db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = Enqueue(ctx, tx, owner, marker.Type, marker.Aggregate, marker.Version, ""); err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	if err = tx.QueryRowContext(ctx, `SELECT event_id FROM platform_outbox WHERE aggregate_id=?`, marker.Aggregate).Scan(&markerID); err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	wait(func() bool {
		var count int
		err := db.QueryRowContext(ctx, `SELECT count(*) FROM notification_notifications WHERE event_id=?`, markerID).Scan(&count)
		return err == nil && count == 1
	})
	var count int
	if err = db.QueryRowContext(ctx, `SELECT count(*) FROM notification_notifications WHERE event_id=?`, eventID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("duplicate real RabbitMQ event produced %d effective notifications: %v", count, err)
	}
}
