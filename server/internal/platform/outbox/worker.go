package outbox

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"careerlab/server/internal/platform/message"
	"careerlab/server/internal/platform/telemetry"
	amqp "github.com/rabbitmq/amqp091-go"
	"go.opentelemetry.io/otel/trace"
)

const maxPublishAttempts = 8
const maxConsumeAttempts = 5

type Worker struct {
	Pool      *sql.DB
	RabbitURL string
	Logger    *slog.Logger
}

func NewWorker(pool *sql.DB, rabbitURL string) *Worker {
	return &Worker{pool, rabbitURL, slog.Default()}
}

// Run hosts one bounded publisher and one bounded consumer within cmd/api.
// Connection errors retain durable outbox work and reconnect at a capped rate.
func (w *Worker) Run(ctx context.Context) error {
	if w.Pool == nil || w.RabbitURL == "" {
		return errors.New("MySQL and RabbitMQ configuration required")
	}
	for {
		if ctx.Err() != nil {
			return nil
		}
		connectCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		broker, err := message.Connect(connectCtx, w.RabbitURL)
		cancel()
		if err == nil {
			err = w.runConnection(ctx, broker)
			broker.Close()
		}
		if ctx.Err() != nil {
			return nil
		}
		w.Logger.Warn("message worker reconnecting", "component", "outbox", "errorKind", "broker_or_database_unavailable")
		if !pause(ctx, 3*time.Second) {
			return nil
		}
	}
}

func (w *Worker) runConnection(ctx context.Context, b *message.Broker) error {
	stopWatch := context.AfterFunc(ctx, b.Abort)
	defer stopWatch()
	deliveries, err := b.Consumer.Consume(message.Queue, "", false, false, false, false, nil)
	if err != nil {
		return err
	}
	// Publishing and redelivery use the same channel serially in this loop.
	// At most QoS(4) unacked broker deliveries and 4 claimed DB events exist.
	timer := time.NewTicker(300 * time.Millisecond)
	defer timer.Stop()
	closed := b.Connection.NotifyClose(make(chan *amqp.Error, 1))
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-closed:
			return errors.New("RabbitMQ connection closed")
		case delivery, ok := <-deliveries:
			if !ok {
				return errors.New("RabbitMQ consumer closed")
			}
			if err = w.consumeDelivery(ctx, b, delivery); err != nil {
				return err
			}
		case <-timer.C:
			if err = w.publishBatch(ctx, b); err != nil {
				return err
			}
		}
	}
}

type claimed struct {
	Event   Event
	Token   string
	Attempt int
}

func (w *Worker) claim(ctx context.Context) ([]claimed, error) {
	tx, err := w.Pool.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	// A crashed eighth publish attempt becomes inspectable DEAD work; it is
	// never silently discarded or retried forever after lease expiry.
	if _, err = tx.ExecContext(ctx, `UPDATE platform_outbox SET state='DEAD',last_error='PUBLISH_ATTEMPTS_EXHAUSTED',lease_until=NULL WHERE state='PUBLISHING' AND lease_until<now() AND attempt_count>=?`, maxPublishAttempts); err != nil {
		return nil, err
	}
	token := NewID("lease")
	rows, err := tx.QueryContext(ctx, `SELECT event_id,aggregate_id,aggregate_version,event_type,recipient_id,trace_id,traceparent,payload,created_at,attempt_count FROM platform_outbox WHERE ((state='PENDING' AND available_at<=now()) OR (state='PUBLISHING' AND lease_until<now())) AND attempt_count<? ORDER BY created_at,event_id LIMIT 4 FOR UPDATE SKIP LOCKED`, maxPublishAttempts)
	if err != nil {
		return nil, err
	}
	items := []claimed{}
	for rows.Next() {
		var c claimed
		c.Token = token
		if err = rows.Scan(&c.Event.ID, &c.Event.Aggregate, &c.Event.Version, &c.Event.Type, &c.Event.Recipient, &c.Event.TraceID, &c.Event.Traceparent, &c.Event.Payload, &c.Event.CreatedAt, &c.Attempt); err != nil {
			rows.Close()
			return nil, err
		}
		items = append(items, c)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return nil, err
	}
	for index := range items {
		items[index].Attempt++
		if _, err = tx.ExecContext(ctx, `UPDATE platform_outbox SET state='PUBLISHING',attempt_count=?,lease_until=DATE_ADD(UTC_TIMESTAMP(6),INTERVAL 60 SECOND),lease_token=? WHERE event_id=?`, items[index].Attempt, token, items[index].Event.ID); err != nil {
			return nil, err
		}
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return items, nil
}

func (w *Worker) publishBatch(ctx context.Context, b *message.Broker) error {
	claimCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	items, err := w.claim(claimCtx)
	cancel()
	if err != nil {
		return err
	}
	for _, item := range items {
		body, err := json.Marshal(item.Event)
		if err != nil {
			return err
		}
		publishCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		err = b.Publish(publishCtx, message.Exchange, "notification", item.Event.ID, body, 0)
		cancel()
		finishCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		if err == nil {
			_, err = w.Pool.ExecContext(finishCtx, `UPDATE platform_outbox SET state='PUBLISHED',published_at=now(),lease_until=NULL,last_error='' WHERE event_id=? AND state='PUBLISHING' AND lease_token=?`, item.Event.ID, item.Token)
		} else {
			state := "PENDING"
			if item.Attempt >= maxPublishAttempts {
				state = "DEAD"
			}
			backoff := 1 << min(item.Attempt, 6)
			_, dbErr := w.Pool.ExecContext(finishCtx, `UPDATE platform_outbox SET state=?,available_at=DATE_ADD(UTC_TIMESTAMP(6),INTERVAL ? SECOND),lease_until=NULL,last_error='BROKER_PUBLISH_FAILED' WHERE event_id=? AND state='PUBLISHING' AND lease_token=?`, state, backoff, item.Event.ID, item.Token)
			if dbErr != nil {
				cancel()
				return dbErr
			}
		}
		cancel()
		if err != nil {
			return err
		}
	}
	return nil
}

func (w *Worker) consumeDelivery(ctx context.Context, b *message.Broker, d amqp.Delivery) error {
	var e Event
	var decodeErr error
	if len(d.Body) > 65536 {
		decodeErr = errors.New("event too large")
	} else {
		decodeErr = json.Unmarshal(d.Body, &e)
	}
	processCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	var err error
	if decodeErr != nil || e.ID == "" || e.ID != d.MessageId {
		err = ErrInvalidEvent
	} else {
		err = Deliver(processCtx, w.Pool, e)
	}
	cancel()
	if err == nil {
		return d.Ack(false)
	}
	attempt := int32(0)
	switch v := d.Headers["x-careerlab-attempt"].(type) {
	case int32:
		attempt = v
	case int64:
		attempt = int32(v)
	case int:
		attempt = int32(v)
	}
	exchange, key := message.RetryExchange, "retry"
	if decodeErr != nil || attempt >= maxConsumeAttempts || errors.Is(err, ErrInvalidEvent) {
		exchange, key = message.DeadExchange, "failed"
	}
	if exchange == message.DeadExchange {
		h := sha256.Sum256(d.Body)
		recordCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		_, _ = w.Pool.ExecContext(recordCtx, `INSERT INTO platform_consumer_failures(event_id,payload_hash,reason) VALUES(?,?,?) ON DUPLICATE KEY UPDATE event_id=VALUES(event_id)`, d.MessageId, hex.EncodeToString(h[:]), "DELIVERY_REJECTED_OR_EXHAUSTED")
		cancel()
	}
	publishCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	err = b.Publish(publishCtx, exchange, key, d.MessageId, d.Body, attempt+1)
	cancel()
	if err != nil {
		return err
	}
	return d.Ack(false)
}

var ErrInvalidEvent = errors.New("event does not match durable outbox envelope")

// Deliver persists the inbox marker and notification in one transaction before
// ACK. A repeated event cannot create a second effective notification. It also
// verifies the database envelope so arbitrary queue messages cannot forge users.
func Deliver(ctx context.Context, pool *sql.DB, e Event) error {
	tx, err := pool.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var coreLock int
	if err = tx.QueryRowContext(ctx, `SELECT id FROM platform_core_lock WHERE id=1 FOR SHARE`).Scan(&coreLock); err != nil {
		return err
	}
	var canonical Event
	err = tx.QueryRowContext(ctx, `SELECT event_id,aggregate_id,aggregate_version,event_type,recipient_id,trace_id,traceparent,payload,created_at FROM platform_outbox WHERE event_id=?`, e.ID).Scan(&canonical.ID, &canonical.Aggregate, &canonical.Version, &canonical.Type, &canonical.Recipient, &canonical.TraceID, &canonical.Traceparent, &canonical.Payload, &canonical.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrInvalidEvent
	}
	if err != nil {
		return err
	}
	if canonical.Aggregate != e.Aggregate || canonical.Version != e.Version || canonical.Type != e.Type || canonical.Recipient != e.Recipient || canonical.Traceparent != e.Traceparent {
		return ErrInvalidEvent
	}
	if canonical.Traceparent != "" && !telemetry.ValidTraceparent(canonical.Traceparent) {
		return ErrInvalidEvent
	}
	if canonical.Traceparent != "" {
		var spanCtx context.Context
		spanCtx, span, _ := telemetry.StartRemote(ctx, canonical.Traceparent, "outbox.deliver", trace.SpanKindConsumer)
		ctx = spanCtx
		defer span.End()
	}
	var deleted bool
	if err = tx.QueryRowContext(ctx, `SELECT COALESCE(JSON_EXTRACT(payload,'$.deleted')=true,false) FROM account_users WHERE id=? FOR SHARE`, canonical.Recipient).Scan(&deleted); err != nil {
		return err
	}
	if deleted {
		return tx.Commit()
	}
	// The durable outbox row serializes concurrent copies of the same event.
	var lockedID string
	if err = tx.QueryRowContext(ctx, `SELECT event_id FROM platform_outbox WHERE event_id=? FOR UPDATE`, e.ID).Scan(&lockedID); err != nil {
		return err
	}
	var exists int
	err = tx.QueryRowContext(ctx, `SELECT 1 FROM platform_inbox WHERE event_id=?`, e.ID).Scan(&exists)
	if err == nil {
		return tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO platform_inbox(event_id) VALUES(?)`, e.ID); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO notification_notifications(id,event_id,recipient_id,kind,aggregate_id,aggregate_version) VALUES(?,?,?,?,?,?)`, NewID("notification"), e.ID, canonical.Recipient, canonical.Type, canonical.Aggregate, canonical.Version)
	if err != nil {
		return err
	}
	return tx.Commit()
}

// RetryDead is an operator hook for an authenticated admin application, not a
// public route. Recipient authorization remains fixed; the operator explicitly
// reopens a finite retry budget after inspecting the failed record.
func (w *Worker) RetryDead(ctx context.Context, eventID string) error {
	tag, err := w.Pool.ExecContext(ctx, `UPDATE platform_outbox SET state='PENDING',attempt_count=0,available_at=now(),lease_until=NULL,last_error='' WHERE event_id=? AND state='DEAD'`, eventID)
	if err != nil {
		return err
	}
	count, err := tag.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return fmt.Errorf("dead event not found")
	}
	return nil
}

func pause(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
