// Package outbox keeps business events in the same MySQL transaction as
// the originating fact. The worker supplies at-least-once delivery, not exactly once.
package outbox

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"

	"careerlab/server/internal/platform/telemetry"
)

type Event struct {
	ID          string          `json:"eventId"`
	Aggregate   string          `json:"aggregateId"`
	Version     int             `json:"version"`
	Type        string          `json:"type"`
	Recipient   string          `json:"recipientId"`
	TraceID     string          `json:"traceId"`
	Traceparent string          `json:"traceparent"`
	Payload     json.RawMessage `json:"payload"`
	CreatedAt   time.Time       `json:"createdAt"`
}

func NewID(prefix string) string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return prefix + "_" + hex.EncodeToString(b)
}

func Enqueue(ctx context.Context, tx *sql.Tx, recipient, kind, aggregate string, version int, traceID string) error {
	if recipient == "" || aggregate == "" || version < 1 {
		return fmt.Errorf("invalid outbox envelope")
	}
	traceID = effectiveTraceID(ctx, traceID)
	traceparent := telemetry.Traceparent(ctx)
	_, err := tx.ExecContext(ctx, `INSERT INTO platform_outbox(event_id, aggregate_id, aggregate_version, event_type, recipient_id, trace_id, traceparent, payload) VALUES(?,?,?,?,?,?,?,'{}')`, NewID("evt"), aggregate, version, kind, recipient, traceID, traceparent)
	return err
}

func effectiveTraceID(ctx context.Context, supplied string) string {
	if supplied != "" {
		return supplied
	}
	return telemetry.TraceID(ctx)
}
