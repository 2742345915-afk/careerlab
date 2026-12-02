package telemetry

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

func TestMiddlewareExtractsAndReturnsTraceID(t *testing.T) {
	gin.SetMode(gin.TestMode)
	provider := sdktrace.NewTracerProvider()
	previousProvider := otel.GetTracerProvider()
	previousPropagator := otel.GetTextMapPropagator()
	otel.SetTracerProvider(provider)
	otel.SetTextMapPropagator(propagation.TraceContext{})
	t.Cleanup(func() {
		_ = provider.Shutdown(context.Background())
		otel.SetTracerProvider(previousProvider)
		otel.SetTextMapPropagator(previousPropagator)
	})

	const want = "4bf92f3577b34da6a3ce929d0e0e4736"
	router := gin.New()
	router.Use(Middleware(slog.New(slog.NewTextHandler(io.Discard, nil))))
	router.GET("/trace", func(c *gin.Context) {
		c.String(http.StatusOK, TraceID(c.Request.Context()))
	})
	request := httptest.NewRequest(http.MethodGet, "/trace", nil)
	request.Header.Set("traceparent", "00-"+want+"-00f067aa0ba902b7-01")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusOK)
	}
	if got := response.Header().Get("X-Trace-ID"); got != want {
		t.Fatalf("X-Trace-ID = %q, want %q", got, want)
	}
	if got := response.Body.String(); got != want {
		t.Fatalf("request context trace ID = %q, want %q", got, want)
	}
}

func TestTraceIDUsesValidSpanContext(t *testing.T) {
	want := "4bf92f3577b34da6a3ce929d0e0e4736"
	traceID, err := trace.TraceIDFromHex(want)
	if err != nil {
		t.Fatal(err)
	}
	spanID, err := trace.SpanIDFromHex("00f067aa0ba902b7")
	if err != nil {
		t.Fatal(err)
	}
	spanContext := trace.NewSpanContext(trace.SpanContextConfig{TraceID: traceID, SpanID: spanID, TraceFlags: trace.FlagsSampled})
	ctx := trace.ContextWithSpanContext(context.Background(), spanContext)
	if got := TraceID(ctx); got != want {
		t.Fatalf("TraceID(ctx) = %q, want %q", got, want)
	}
}

func TestTraceIDIsEmptyWithoutValidSpan(t *testing.T) {
	if got := TraceID(context.Background()); got != "" {
		t.Fatalf("TraceID(background) = %q, want empty", got)
	}
}

func TestTraceparentValidationAndRemoteSpan(t *testing.T) {
	valid := "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"
	for _, value := range []string{valid, "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-00"} {
		if !ValidTraceparent(value) {
			t.Fatalf("ValidTraceparent(%q) = false", value)
		}
	}
	for _, value := range []string{"", "00-00000000000000000000000000000000-00f067aa0ba902b7-01", "00-4bf92f3577b34da6a3ce929d0e0e4736-0000000000000000-01", "00-4BF92F3577B34DA6A3CE929D0E0E4736-00f067aa0ba902b7-01", "01-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01", "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-zz"} {
		if ValidTraceparent(value) {
			t.Fatalf("ValidTraceparent(%q) = true", value)
		}
	}

	provider := sdktrace.NewTracerProvider()
	previousProvider := otel.GetTracerProvider()
	previousPropagator := otel.GetTextMapPropagator()
	otel.SetTracerProvider(provider)
	otel.SetTextMapPropagator(propagation.TraceContext{})
	t.Cleanup(func() {
		_ = provider.Shutdown(context.Background())
		otel.SetTracerProvider(previousProvider)
		otel.SetTextMapPropagator(previousPropagator)
	})
	ctx, span, ok := StartRemote(context.Background(), valid, "async", trace.SpanKindConsumer)
	defer span.End()
	if !ok || TraceID(ctx) != "4bf92f3577b34da6a3ce929d0e0e4736" {
		t.Fatal("remote span did not preserve validated trace ID")
	}
	if got := Traceparent(ctx); got == "" || got == valid {
		t.Fatalf("child traceparent = %q, expected a distinct child span", got)
	}
}
