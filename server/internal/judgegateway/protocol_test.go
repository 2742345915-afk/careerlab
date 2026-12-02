package judgegateway

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"careerlab/server/internal/modules/codingprotocol"
	"careerlab/server/internal/platform/judge"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

func fixtureSpec() judge.ExecutionSpec {
	code := "function missingInteger(nums) { return 1; }"
	return judge.ExecutionSpec{AttemptID: "attempt-fixture", IdempotencyKey: "attempt-fixture", ProblemID: "original-missing-integer", ProblemVersion: "problem-v1", Language: "JAVASCRIPT", Code: code, CodeHash: digest([]byte(code)), Kind: "SAMPLE", RuntimeVersion: "node-fixture", TestSetVersion: "missing-integer-sample-v1", ComparatorVersion: "json-integer-exact-v1", Driver: jsDriver, Tests: []judge.Test{{Input: []int{0, 2, 2, 4}, Expected: 1}, {Input: []int{1, 2, 3}, Expected: 0}, {Input: []int{}, Expected: 0}}, Limits: judge.Limits{CPUTimeMS: 2000, WallTimeMS: 5000, MemoryKiB: 262144, Processes: 16, FilesBytes: 1048576, OutputBytes: 4096}}
}

func TestGatewayAcceptsOnlyRegisteredProtocolVariants(t *testing.T) {
	cfg := Config{GoRuntime: "go-fixture", JavaScriptRuntime: "node-fixture"}
	for _, definition := range codingprotocol.All() {
		for _, language := range []string{"GO", "JAVASCRIPT"} {
			code, _ := definition.Template(language)
			driver, _ := definition.Driver(language)
			tests, testSet, _ := definition.Tests("FORMAL")
			runtime := cfg.GoRuntime
			if language == "JAVASCRIPT" { runtime = cfg.JavaScriptRuntime }
			spec := judge.ExecutionSpec{AttemptID: "attempt-" + definition.ID, IdempotencyKey: "attempt-" + definition.ID, ProblemID: definition.ID, ProblemVersion: "catalog-snapshot-123", ProtocolVersion: definition.Version, Language: language, Code: code, CodeHash: digest([]byte(code)), Kind: "FORMAL", RuntimeVersion: runtime, TestSetVersion: testSet, ComparatorVersion: definition.ComparatorVersion, Driver: driver, Tests: tests, Limits: definition.Limits}
			if err := validate(spec, cfg); err != nil { t.Fatalf("%s/%s: %v", definition.ID, language, err) }
			spec.Driver = spec.Driver + "\n"
			if err := validate(spec, cfg); err == nil { t.Fatalf("modified %s driver accepted", definition.ID) }
		}
	}
}
func TestRejectsModifiedLimitsDriverRuntimeAndTests(t *testing.T) {
	cfg := Config{GoRuntime: "go-fixture", JavaScriptRuntime: "node-fixture"}
	if err := validate(fixtureSpec(), cfg); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*judge.ExecutionSpec){
		"network":  func(s *judge.ExecutionSpec) { s.Limits.Network = true },
		"cpu":      func(s *judge.ExecutionSpec) { s.Limits.CPUTimeMS++ },
		"driver":   func(s *judge.ExecutionSpec) { s.Driver += ";process.exit(0)" },
		"runtime":  func(s *judge.ExecutionSpec) { s.RuntimeVersion = "invented-version" },
		"expected": func(s *judge.ExecutionSpec) { s.Tests[0].Expected = 123 },
		"hash":     func(s *judge.ExecutionSpec) { s.Code += " " },
	} {
		t.Run(name, func(t *testing.T) {
			s := fixtureSpec()
			mutate(&s)
			if validate(s, cfg) == nil {
				t.Fatal("changed frozen execution policy accepted")
			}
		})
	}
}
func TestJudge0RequestContainsOneInputAndEnforcesLimits(t *testing.T) {
	var received map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/submissions" || r.URL.Query().Get("base64_encoded") != "true" || r.URL.Query().Get("wait") != "false" {
			t.Error("wrong external submission protocol")
		}
		if err := json.NewDecoder(r.Body).Decode(&received); err != nil {
			t.Error(err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"token":"fixture-token-123"}`))
	}))
	defer server.Close()
	g := &Gateway{cfg: Config{Judge0URL: server.URL, JavaScriptLanguageID: 63}, http: server.Client()}
	if _, err := g.submitTest(context.Background(), fixtureSpec(), 0); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"expected_output", "tests", "comparator", "additional_files", "compiler_options", "command_line_arguments", "callback_url"} {
		if _, ok := received[field]; ok {
			t.Fatalf("forbidden sandbox field %s", field)
		}
	}
	if received["enable_network"] != false || received["max_processes_and_or_threads"] != float64(16) || received["max_file_size"] != float64(4) {
		t.Fatal("execution limits missing")
	}
	stdin, err := base64.StdEncoding.DecodeString(received["stdin"].(string))
	if err != nil || string(stdin) != "[0,2,2,4]" {
		t.Fatal("sandbox received more than one input")
	}
	if strings.Contains(string(stdin), "expected") {
		t.Fatal("hidden expected output entered sandbox")
	}
}

func TestJudge0RequestInjectsTraceparent(t *testing.T) {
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
		_, _ = w.Write([]byte(`{"token":"fixture-token-123"}`))
	}))
	defer server.Close()
	g := &Gateway{cfg: Config{Judge0URL: server.URL, JavaScriptLanguageID: 63}, http: server.Client()}
	traceID, _ := trace.TraceIDFromHex("4bf92f3577b34da6a3ce929d0e0e4736")
	spanID, _ := trace.SpanIDFromHex("00f067aa0ba902b7")
	ctx := trace.ContextWithSpanContext(context.Background(), trace.NewSpanContext(trace.SpanContextConfig{TraceID: traceID, SpanID: spanID, TraceFlags: trace.FlagsSampled}))
	if _, err := g.submitTest(ctx, fixtureSpec(), 0); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(received, "00-4bf92f3577b34da6a3ce929d0e0e4736-") || strings.HasSuffix(received, "-00f067aa0ba902b7-01") {
		t.Fatalf("Judge0 traceparent = %q, expected a child span", received)
	}
}
func TestTrustedComparatorAndBoundedResultNeverReturnHiddenOutput(t *testing.T) {
	for _, item := range []struct {
		name, stdout            string
		status, expected, limit int
		outcome                 string
	}{
		{"pass", "1", 3, 1, 4096, "PASSED"}, {"wrong", "2", 3, 1, 4096, "WRONG_ANSWER"}, {"extra", "1\nprivate-hidden-input", 3, 1, 4096, "WRONG_ANSWER"}, {"large", strings.Repeat("x", 4097), 3, 1, 4096, "OUTPUT_LIMIT"}, {"compile", "private-compiler-log", 6, 1, 4096, "COMPILE_ERROR"}, {"time", "", 5, 1, 4096, "TIME_LIMIT"},
	} {
		t.Run(item.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.Contains(r.URL.Query().Get("fields"), "stderr") || strings.Contains(r.URL.Query().Get("fields"), "compile_output") {
					t.Error("unnecessary private diagnostics requested")
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"stdout": base64.StdEncoding.EncodeToString([]byte(item.stdout)), "status": map[string]int{"id": item.status}, "time": "0.001", "memory": 2048})
			}))
			defer server.Close()
			g := &Gateway{cfg: Config{Judge0URL: server.URL}, http: server.Client()}
			result, err := g.pollTest(context.Background(), "fixture-token-123", item.expected, item.limit)
			if err != nil || !result.ready || result.outcome != item.outcome {
				t.Fatalf("outcome=%s err=%v", result.outcome, err)
			}
			job := record{Spec: fixtureSpec(), Result: baseResult(fixtureSpec())}
			finish(&job, item.outcome)
			body, _ := json.Marshal(job.Result)
			if strings.Contains(string(body), "stdout") || strings.Contains(string(body), "private-") || len(job.Result.ResultHash) != 64 || job.Spec.Code != "" || job.Spec.Tests != nil {
				t.Fatal("terminal gateway record/result retained hidden execution content")
			}
		})
	}
}
