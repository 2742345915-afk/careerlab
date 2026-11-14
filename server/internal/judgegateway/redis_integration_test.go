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
	"github.com/redis/go-redis/v9"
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
	external := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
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
		w := httptest.NewRecorder()
		current.Handler().ServeHTTP(w, r)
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
