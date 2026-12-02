package judgegateway

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"careerlab/server/internal/platform/judge"
	"careerlab/server/internal/platform/outbox"
	"careerlab/server/internal/platform/telemetry"
	"github.com/redis/go-redis/v9"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

// The Redis dependency is real. The HTTP endpoint is an explicit Judge0
// protocol fixture; no submitted code is compiled or executed in this test.
func TestRedisDurableTokensRestartAndAmbiguousSubmission(t *testing.T) {
	redisURL := os.Getenv("JUDGE_GATEWAY_REDIS_TEST_URL")
	if redisURL == "" {
		t.Skip("JUDGE_GATEWAY_REDIS_TEST_URL absent; durable gateway token integration not executed")
	}
	var mu sync.Mutex
	submits := 0
	outputs := map[string]string{}
	judgeTraceparents := []string{}
	external := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		judgeTraceparents = append(judgeTraceparents, r.Header.Get("traceparent"))
		if r.Method == "POST" {
			var input struct {
				Stdin string `json:"stdin"`
			}
			if json.NewDecoder(r.Body).Decode(&input) != nil {
				t.Error("invalid fixture submission")
			}
			data, _ := base64.StdEncoding.DecodeString(input.Stdin)
			var nums []int
			_ = json.Unmarshal(data, &nums)
			seen := map[int]bool{}
			for _, n := range nums {
				seen[n] = true
			}
			answer := 0
			for seen[answer] {
				answer++
			}
			submits++
			token := "fixture-external-" + strconv.Itoa(submits)
			outputs[token] = strconv.Itoa(answer)
			_ = json.NewEncoder(w).Encode(map[string]string{"token": token})
			return
		}
		token := strings.TrimPrefix(r.URL.Path, "/submissions/")
		_ = json.NewEncoder(w).Encode(map[string]any{"stdout": base64.StdEncoding.EncodeToString([]byte(outputs[token])), "time": "0.001", "memory": 1024, "status": map[string]int{"id": 3}})
	}))
	defer external.Close()
	cfg := Config{Token: "gateway-test-bearer-token-123", Judge0URL: external.URL, RedisURL: redisURL, GoRuntime: "go-fixture", JavaScriptRuntime: "node-fixture", GoLanguageID: 60, JavaScriptLanguageID: 63, GoLanguageName: "fixture-go", JavaScriptLanguageName: "fixture-js"}
	g, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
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
	if err = g.db.Ping(ctx).Err(); err != nil {
		t.Fatal("real Redis test dependency unavailable")
	}
	spec := fixtureSpec()
	spec.AttemptID = outbox.NewID("gateway_test")
	spec.IdempotencyKey = spec.AttemptID
	tokens := []string{}
	t.Cleanup(func() {
		clean, stop := context.WithTimeout(context.Background(), 3*time.Second)
		defer stop()
		for _, token := range tokens {
			_ = g.db.Del(clean, "careerlab:judge:job:"+token).Err()
			_ = g.db.ZRem(clean, "careerlab:judge:ready", token).Err()
		}
		_ = g.db.Del(clean, "careerlab:judge:request:"+digest([]byte(spec.IdempotencyKey))).Err()
		_ = g.Close()
	})
	post := func(current *Gateway, in judge.ExecutionSpec) *httptest.ResponseRecorder {
		t.Helper()
		body, _ := json.Marshal(in)
		r := httptest.NewRequest("POST", "/v1/executions", bytes.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+cfg.Token)
		r.Header.Set("Idempotency-Key", in.IdempotencyKey)
		r.Header.Set("traceparent", "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01")
		w := httptest.NewRecorder()
		telemetry.HTTPMiddleware(current.Handler()).ServeHTTP(w, r)
		return w
	}
	first := post(g, spec)
	if first.Code != 202 {
		t.Fatalf("durable submit %d", first.Code)
	}
	var accepted struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(first.Body.Bytes(), &accepted)
	tokens = append(tokens, accepted.Token)
	stored, err := g.db.Get(ctx, "careerlab:judge:job:"+accepted.Token).Bytes()
	if err != nil {
		t.Fatal(err)
	}
	var storedJob record
	if json.Unmarshal(stored, &storedJob) != nil || !telemetry.ValidTraceparent(storedJob.Traceparent) || !strings.HasPrefix(storedJob.Traceparent, "00-4bf92f3577b34da6a3ce929d0e0e4736-") || strings.HasSuffix(storedJob.Traceparent, "-00f067aa0ba902b7-01") {
		t.Fatalf("Redis record did not persist the request's server trace context: %q", storedJob.Traceparent)
	}
	second := post(g, spec)
	if second.Code != 202 || second.Body.String() != first.Body.String() {
		t.Fatal("same request did not replay durable token")
	}
	changed := spec
	changed.Code += " "
	changed.CodeHash = digest([]byte(changed.Code))
	if response := post(g, changed); response.Code != 409 {
		t.Fatal("different code reused accepted idempotency key")
	}
	if err = g.tick(ctx); err != nil {
		t.Fatal(err)
	}
	_ = g.Close()
	g, err = New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for n := 0; n < 6; n++ {
		if err = g.tick(ctx); err != nil {
			t.Fatal(err)
		}
	}
	data, err := g.db.Get(ctx, "careerlab:judge:job:"+accepted.Token).Bytes()
	if err != nil {
		t.Fatal(err)
	}
	var job record
	_ = json.Unmarshal(data, &job)
	if job.Result.Outcome != "PASSED" || job.Result.PassedCount != 3 || job.Result.ResultHash == "" || job.Spec.Code != "" || submits != 3 {
		t.Fatalf("restart did not preserve one external submission per input: outcome=%s passed=%d submits=%d", job.Result.Outcome, job.Result.PassedCount, submits)
	}
	mu.Lock()
	for _, traceparent := range judgeTraceparents {
		if !telemetry.ValidTraceparent(traceparent) || !strings.HasPrefix(traceparent, "00-4bf92f3577b34da6a3ce929d0e0e4736-") || strings.HasSuffix(traceparent, "-00f067aa0ba902b7-01") {
			mu.Unlock()
			t.Fatalf("Judge0 did not receive a child traceparent: %q", traceparent)
		}
	}
	if len(judgeTraceparents) < 6 {
		mu.Unlock()
		t.Fatalf("expected traceparent on submit and poll requests, got %d calls", len(judgeTraceparents))
	}
	mu.Unlock()
	// Simulate only the owned durable state left by a crash during submit.
	job = record{Spec: spec, Result: baseResult(spec), Phase: "SUBMITTING", CreatedAt: time.Now().UTC()}
	data, _ = json.Marshal(job)
	if err = g.db.Set(ctx, "careerlab:judge:job:"+accepted.Token, data, 0).Err(); err != nil {
		t.Fatal(err)
	}
	_ = g.db.ZAdd(ctx, "careerlab:judge:ready", redis.Z{Score: float64(time.Now().UnixMilli()), Member: accepted.Token}).Err()
	if err = g.tick(ctx); err != nil {
		t.Fatal(err)
	}
	data, _ = g.db.Get(ctx, "careerlab:judge:job:"+accepted.Token).Bytes()
	_ = json.Unmarshal(data, &job)
	if job.Result.Outcome != "SYSTEM_ERROR" || submits != 3 {
		t.Fatal("ambiguous submission was silently executed again")
	}
}
