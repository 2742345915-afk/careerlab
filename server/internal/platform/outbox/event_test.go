package outbox

import (
	"context"
	"testing"

	oteltrace "go.opentelemetry.io/otel/trace"
)

func TestEffectiveTraceIDPrefersExplicitValue(t *testing.T) {
	if got := effectiveTraceID(context.Background(), "explicit-trace"); got != "explicit-trace" {
		t.Fatalf("effectiveTraceID = %q, want explicit value", got)
	}
}

func TestEffectiveTraceIDFallsBackToSpan(t *testing.T) {
	want := "4bf92f3577b34da6a3ce929d0e0e4736"
	traceID, err := oteltrace.TraceIDFromHex(want)
	if err != nil {
		t.Fatal(err)
	}
	spanID, err := oteltrace.SpanIDFromHex("00f067aa0ba902b7")
	if err != nil {
		t.Fatal(err)
	}
	ctx := oteltrace.ContextWithSpanContext(context.Background(), oteltrace.NewSpanContext(oteltrace.SpanContextConfig{TraceID: traceID, SpanID: spanID}))
	if got := effectiveTraceID(ctx, ""); got != want {
		t.Fatalf("effectiveTraceID = %q, want span trace ID", got)
	}
}
