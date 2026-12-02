// Package telemetry records request metadata only. It never logs request bodies,
// cookies, DSNs, model prompts, or candidate source code.
package telemetry

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"time"

	"github.com/gin-gonic/gin"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

func Setup(ctx context.Context, endpoint string) (func(context.Context) error, error) {
	options := []sdktrace.TracerProviderOption{
		sdktrace.WithResource(resource.NewWithAttributes("", attribute.String("service.name", "careerlab-api"))),
		sdktrace.WithSampler(sdktrace.ParentBased(sdktrace.TraceIDRatioBased(0.1))),
	}
	if endpoint != "" {
		exporter, err := otlptracehttp.New(ctx, otlptracehttp.WithEndpointURL(endpoint), otlptracehttp.WithTimeout(3*time.Second))
		if err != nil {
			return nil, errors.New("cannot configure OTLP exporter")
		}
		options = append(options, sdktrace.WithBatcher(exporter, sdktrace.WithMaxQueueSize(256), sdktrace.WithBatchTimeout(time.Second)))
	}
	provider := sdktrace.NewTracerProvider(options...)
	otel.SetTracerProvider(provider)
	otel.SetTextMapPropagator(propagation.TraceContext{})
	return provider.Shutdown, nil
}

func Middleware(logger *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		started := time.Now()
		ctx := otel.GetTextMapPropagator().Extract(c.Request.Context(), propagation.HeaderCarrier(c.Request.Header))
		// Use the method as the initial low-cardinality span name. Gin's NoRoute
		// compatibility handler has no route template; never attach raw IDs/queries.
		ctx, span := otel.Tracer("careerlab/http").Start(ctx, c.Request.Method, trace.WithSpanKind(trace.SpanKindServer))
		defer span.End()
		c.Request = c.Request.WithContext(ctx)
		traceID := span.SpanContext().TraceID().String()
		c.Header("X-Trace-ID", traceID)
		c.Next()
		status := c.Writer.Status()
		span.SetAttributes(attribute.String("http.request.method", c.Request.Method), attribute.Int("http.response.status_code", status))
		if status >= http.StatusInternalServerError {
			span.SetStatus(codes.Error, "server error")
		}
		logger.InfoContext(ctx, "http_request", "method", c.Request.Method, "status", status, "duration_ms", time.Since(started).Milliseconds(), "trace_id", traceID)
	}
}

func HTTPMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := otel.GetTextMapPropagator().Extract(r.Context(), propagation.HeaderCarrier(r.Header))
		ctx, span := otel.Tracer("careerlab/http").Start(ctx, r.Method, trace.WithSpanKind(trace.SpanKindServer))
		defer span.End()
		w.Header().Set("X-Trace-ID", span.SpanContext().TraceID().String())
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func TraceID(ctx context.Context) string {
	spanContext := trace.SpanFromContext(ctx).SpanContext()
	if !spanContext.IsValid() {
		return ""
	}
	return spanContext.TraceID().String()
}

var traceparentPattern = regexp.MustCompile(`^00-([0-9a-f]{32})-([0-9a-f]{16})-([0-9a-f]{2})$`)

// ValidTraceparent accepts only canonical W3C version 00 values with nonzero
// trace and parent IDs. Persisted or broker-carried context is untrusted input.
func ValidTraceparent(value string) bool {
	match := traceparentPattern.FindStringSubmatch(value)
	return len(match) == 4 && match[1] != "00000000000000000000000000000000" && match[2] != "0000000000000000"
}

// Traceparent serializes the active span context for durable async work.
func Traceparent(ctx context.Context) string {
	spanContext := trace.SpanFromContext(ctx).SpanContext()
	if !spanContext.IsValid() {
		return ""
	}
	value := fmt.Sprintf("00-%s-%s-%02x", spanContext.TraceID(), spanContext.SpanID(), byte(spanContext.TraceFlags()))
	if !ValidTraceparent(value) {
		return ""
	}
	return value
}

// StartRemote creates a span whose parent is a validated remote traceparent.
// Invalid or absent values start from the caller context and report valid=false.
func StartRemote(ctx context.Context, value, name string, kind trace.SpanKind) (context.Context, trace.Span, bool) {
	parent := ctx
	valid := ValidTraceparent(value)
	if valid {
		headers := http.Header{"Traceparent": []string{value}}
		parent = (propagation.TraceContext{}).Extract(ctx, propagation.HeaderCarrier(headers))
		valid = trace.SpanContextFromContext(parent).IsValid()
	}
	if !valid {
		parent = ctx
	}
	started, span := otel.Tracer("careerlab/async").Start(parent, name, trace.WithSpanKind(kind))
	return started, span, valid
}
