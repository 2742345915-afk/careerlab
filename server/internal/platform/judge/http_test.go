package judge

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

func TestGatewayUsesPrivateCredentialAndRejectsRedirectsAndRawErrors(t *testing.T) {
	const secret = "judge-test-secret-for-unit-test"
	var redirected bool
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { redirected = true; w.WriteHeader(200) }))
	defer destination.Close()
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+secret {
			t.Error("missing private credential")
		}
		if r.Method == http.MethodPost {
			if r.Header.Get("Idempotency-Key") != "attempt-123" {
				t.Error("missing idempotency")
			}
			http.Redirect(w, r, destination.URL, http.StatusTemporaryRedirect)
			return
		}
		w.WriteHeader(http.StatusServiceUnavailable)
		w.Write([]byte("hidden-input private-code compiler-secret"))
	}))
	defer gateway.Close()
	client, err := NewHTTP(gateway.URL, secret, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.Submit(context.Background(), ExecutionSpec{AttemptID: "attempt-123", IdempotencyKey: "attempt-123"})
	var gatewayError *GatewayError
	if !errors.As(err, &gatewayError) || gatewayError.Status != http.StatusTemporaryRedirect || redirected {
		t.Fatalf("redirect followed or wrongly reported: %v", err)
	}
	_, err = client.Status(context.Background(), "execution-token")
	if !errors.As(err, &gatewayError) || !gatewayError.Retryable() || strings.Contains(err.Error(), "hidden-input") || strings.Contains(err.Error(), secret) {
		t.Fatal("raw gateway body leaked", err)
	}
	if _, err = NewHTTP("http://example.com", secret, nil); err == nil {
		t.Fatal("non-TLS remote accepted")
	}
	if _, err = client.Status(context.Background(), "../../private"); err == nil {
		t.Fatal("untrusted status path accepted")
	}
}

func TestHTTPClientInjectsChildTraceparent(t *testing.T) {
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

	var received string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received = r.Header.Get("traceparent")
		_ = json.NewEncoder(w).Encode(map[string]string{"token": "execution-token"})
	}))
	defer server.Close()
	client, err := NewHTTP(server.URL, "judge-test-secret-123", nil)
	if err != nil {
		t.Fatal(err)
	}
	traceID, _ := trace.TraceIDFromHex("4bf92f3577b34da6a3ce929d0e0e4736")
	spanID, _ := trace.SpanIDFromHex("00f067aa0ba902b7")
	parent := trace.ContextWithSpanContext(context.Background(), trace.NewSpanContext(trace.SpanContextConfig{TraceID: traceID, SpanID: spanID, TraceFlags: trace.FlagsSampled}))
	if _, err = client.Submit(parent, ExecutionSpec{AttemptID: "attempt-123", IdempotencyKey: "attempt-123"}); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(received, "00-4bf92f3577b34da6a3ce929d0e0e4736-") || received == "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01" {
		t.Fatalf("gateway traceparent = %q, expected child span in original trace", received)
	}
}

func TestOversizedGatewayResponsesAndCancellation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(strings.Repeat("x", 65537))) }))
	defer server.Close()
	client, err := NewHTTP(server.URL, "judge-test-secret-123", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = client.Status(context.Background(), "execution-token"); err == nil || !strings.Contains(err.Error(), "size limit") {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err = client.Submit(ctx, ExecutionSpec{}); !errors.Is(err, context.Canceled) {
		t.Fatal("network cancellation not propagated", err)
	}
}
