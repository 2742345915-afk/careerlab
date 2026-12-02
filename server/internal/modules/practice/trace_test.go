package practice

import (
	"context"
	"testing"

	oteltrace "go.opentelemetry.io/otel/trace"
)

func TestOutboxTraceIDComesFromCurrentSpan(t *testing.T) {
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
	if got := trace(ctx); got != want {
		t.Fatalf("trace(ctx) = %q, want %q", got, want)
	}
}

func TestOutboxTraceIDIsEmptyWithoutSpan(t *testing.T) {
	if got := trace(context.Background()); got != "" {
		t.Fatalf("trace(background) = %q, want empty", got)
	}
}
