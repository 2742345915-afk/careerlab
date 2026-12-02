// Package judgegateway translates the fixed CareerLab protocol to an isolated
// Judge0 deployment. It never compiles or executes candidate code itself.
package judgegateway

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"careerlab/server/internal/platform/judge"
	"careerlab/server/internal/platform/telemetry"
	"github.com/redis/go-redis/v9"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

type Config struct {
	Token, Judge0URL, Judge0Token, RedisURL string
	GoRuntime, JavaScriptRuntime            string
	GoLanguageID, JavaScriptLanguageID      int
	GoLanguageName, JavaScriptLanguageName  string
}
type Gateway struct {
	cfg  Config
	db   *redis.Client
	http *http.Client
}
type record struct {
	Spec          judge.ExecutionSpec `json:"spec"`
	Result        judge.Result        `json:"result"`
	Index         int                 `json:"index"`
	ExternalToken string              `json:"externalToken,omitempty"`
	Traceparent   string              `json:"traceparent,omitempty"`
	Phase         string              `json:"phase"`
	CreatedAt     time.Time           `json:"createdAt"`
}

func New(cfg Config) (*Gateway, error) {
	u, err := url.Parse(cfg.Judge0URL)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || len(cfg.Token) < 24 || cfg.GoRuntime == "" || cfg.JavaScriptRuntime == "" || cfg.GoLanguageID < 1 || cfg.JavaScriptLanguageID < 1 || cfg.GoLanguageName == "" || cfg.JavaScriptLanguageName == "" {
		return nil, errors.New("explicit Judge0 endpoint, bearer token and frozen language identities required")
	}
	if u.Scheme != "https" {
		host := strings.ToLower(u.Hostname())
		ip := net.ParseIP(host)
		loopback := host == "localhost" || ip != nil && ip.IsLoopback()
		if u.Scheme != "http" || (!loopback && host != "judge0-server") {
			return nil, errors.New("Judge0 endpoint requires HTTPS outside loopback and the isolated compose service")
		}
	}
	ro, err := redis.ParseURL(cfg.RedisURL)
	if err != nil {
		return nil, errors.New("invalid dedicated Judge gateway Redis URL")
	}
	return &Gateway{cfg: cfg, db: redis.NewClient(ro), http: &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}
func (g *Gateway) Close() error { return g.db.Close() }

// Check verifies actual installed language IDs/names instead of relabelling
// whichever compiler happens to be present as the configured runtime version.
func (g *Gateway) Check(ctx context.Context) error {
	if err := g.db.Ping(ctx).Err(); err != nil {
		return errors.New("Judge gateway Redis unavailable")
	}
	for _, lang := range []struct {
		id   int
		name string
	}{{g.cfg.GoLanguageID, g.cfg.GoLanguageName}, {g.cfg.JavaScriptLanguageID, g.cfg.JavaScriptLanguageName}} {
		var actual struct {
			ID   int    `json:"id"`
			Name string `json:"name"`
		}
		if err := g.call(ctx, "GET", "/languages/"+strconv.Itoa(lang.id), nil, &actual); err != nil || actual.ID != lang.id || actual.Name != lang.name {
			return errors.New("Judge0 installed language does not match frozen runtime")
		}
	}
	return nil
}
func (g *Gateway) Handler() http.Handler {
	mux := http.NewServeMux()
	wrap := func(fn http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+g.cfg.Token)) != 1 {
				http.Error(w, `{"error":"unauthorized"}`, 403)
				return
			}
			fn(w, r)
		}
	}
	mux.HandleFunc("POST /v1/executions", wrap(g.submit))
	mux.HandleFunc("GET /v1/executions/{token}", wrap(g.status))
	return mux
}
func (g *Gateway) submit(w http.ResponseWriter, r *http.Request) {
	var spec judge.ExecutionSpec
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 300000))
	dec.DisallowUnknownFields()
	if dec.Decode(&spec) != nil || dec.Decode(new(any)) != io.EOF || r.Header.Get("Idempotency-Key") != spec.IdempotencyKey || validate(spec, g.cfg) != nil {
		http.Error(w, `{"error":"invalid execution protocol"}`, 400)
		return
	}
	body, _ := json.Marshal(spec)
	fingerprint := digest(body)
	key := "careerlab:judge:request:" + digest([]byte(spec.IdempotencyKey))
	var random [24]byte
	if _, err := rand.Read(random[:]); err != nil {
		http.Error(w, `{"error":"unavailable"}`, 503)
		return
	}
	token := hex.EncodeToString(random[:])
	job := record{Spec: spec, Result: baseResult(spec), Phase: "QUEUED", CreatedAt: time.Now().UTC(), Traceparent: telemetry.Traceparent(r.Context())}
	data, _ := json.Marshal(job)
	// The mapping, immutable payload and ready marker are atomic and AOF-backed.
	result, err := g.db.Eval(r.Context(), `local v=redis.call('GET',KEYS[1]); if v then return v end; if redis.call('ZCARD',KEYS[3])>=256 then return 'FULL' end; redis.call('SET',KEYS[1],ARGV[1]); redis.call('SET',KEYS[2],ARGV[2]); redis.call('ZADD',KEYS[3],ARGV[3],ARGV[4]); return ARGV[1]`, []string{key, "careerlab:judge:job:" + token, "careerlab:judge:ready"}, fingerprint+":"+token, string(data), time.Now().UnixMilli(), token).Text()
	if err != nil {
		http.Error(w, `{"error":"durable queue unavailable"}`, 503)
		return
	}
	if result == "FULL" {
		http.Error(w, `{"error":"queue at capacity"}`, 503)
		return
	}
	parts := strings.Split(result, ":")
	if len(parts) != 2 || parts[0] != fingerprint {
		http.Error(w, `{"error":"idempotency conflict"}`, 409)
		return
	}
	w.WriteHeader(http.StatusAccepted)
	json.NewEncoder(w).Encode(map[string]string{"token": parts[1]})
}
func (g *Gateway) status(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	if len(token) != 48 {
		http.Error(w, `{"error":"not found"}`, 404)
		return
	}
	if _, err := hex.DecodeString(token); err != nil {
		http.Error(w, `{"error":"not found"}`, 404)
		return
	}
	data, err := g.db.Get(r.Context(), "careerlab:judge:job:"+token).Bytes()
	if err != nil {
		if errors.Is(err, redis.Nil) {
			http.Error(w, `{"error":"not found"}`, 404)
		} else {
			http.Error(w, `{"error":"unavailable"}`, 503)
		}
		return
	}
	var job record
	if json.Unmarshal(data, &job) != nil {
		http.Error(w, `{"error":"unavailable"}`, 503)
		return
	}
	json.NewEncoder(w).Encode(job.Result)
}
func baseResult(spec judge.ExecutionSpec) judge.Result {
	return judge.Result{AttemptID: spec.AttemptID, State: "QUEUED", CodeHash: spec.CodeHash, RuntimeVersion: spec.RuntimeVersion, TestSetVersion: spec.TestSetVersion, ComparatorVersion: spec.ComparatorVersion, TotalCount: len(spec.Tests)}
}
func digest(data []byte) string { h := sha256.Sum256(data); return hex.EncodeToString(h[:]) }

// Run is one bounded worker. A global renewable lease prevents two sidecars
// from dispatching the same job. Ambiguous external submission after a crash
// becomes SYSTEM_ERROR rather than silently executing again.
func (g *Gateway) Run(ctx context.Context) error {
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			if err := g.tick(ctx); err != nil && ctx.Err() != nil {
				return nil
			}
		}
	}
}
func (g *Gateway) tick(ctx context.Context) error {
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return err
	}
	lease := hex.EncodeToString(random[:])
	locked, err := g.db.SetNX(ctx, "careerlab:judge:worker-lease", lease, 45*time.Second).Result()
	if err != nil || !locked {
		return err
	}
	defer g.db.Eval(context.Background(), `if redis.call('GET',KEYS[1])==ARGV[1] then return redis.call('DEL',KEYS[1]) end return 0`, []string{"careerlab:judge:worker-lease"}, lease)
	items, err := g.db.ZRange(ctx, "careerlab:judge:ready", 0, 0).Result()
	if err != nil || len(items) == 0 {
		return err
	}
	token := items[0]
	data, err := g.db.Get(ctx, "careerlab:judge:job:"+token).Bytes()
	if err != nil {
		return err
	}
	var job record
	if err = json.Unmarshal(data, &job); err != nil {
		return err
	}
	jobCtx := ctx
	if job.Traceparent != "" {
		if !telemetry.ValidTraceparent(job.Traceparent) {
			finish(&job, "SYSTEM_ERROR")
			_ = g.save(ctx, token, lease, job)
			return errors.New("invalid durable traceparent")
		}
		var span trace.Span
		jobCtx, span, _ = telemetry.StartRemote(ctx, job.Traceparent, "judge.gateway.worker", trace.SpanKindConsumer)
		defer span.End()
	}
	if job.Phase == "FINISHED" {
		return g.db.ZRem(ctx, "careerlab:judge:ready", token).Err()
	}
	if job.Phase == "SUBMITTING" {
		finish(&job, "SYSTEM_ERROR")
	} else if time.Since(job.CreatedAt) > 5*time.Minute {
		finish(&job, "SYSTEM_ERROR")
	} else if job.ExternalToken == "" {
		job.Phase = "SUBMITTING"
		job.Result.State = "RUNNING"
		if err = g.save(ctx, token, lease, job); err != nil {
			return err
		}
		external, submitErr := g.submitTest(jobCtx, job.Spec, job.Index)
		if submitErr != nil {
			finish(&job, "SYSTEM_ERROR")
		} else {
			job.ExternalToken = external
			job.Phase = "POLLING"
		}
	} else {
		result, pollErr := g.pollTest(jobCtx, job.ExternalToken, job.Spec.Tests[job.Index].Expected, job.Spec.Limits.OutputBytes)
		if pollErr != nil {
			return pollErr
		}
		if result.ready {
			job.Result.TimeMS += result.timeMS
			job.Result.MemoryKiB = max(job.Result.MemoryKiB, result.memoryKiB)
			if result.outcome == "PASSED" {
				job.Result.PassedCount++
			} else if job.Result.Outcome == "" {
				job.Result.Outcome = result.outcome
			}
			job.Index++
			job.ExternalToken = ""
			job.Phase = "QUEUED"
			if job.Index == len(job.Spec.Tests) {
				outcome := job.Result.Outcome
				if outcome == "" {
					outcome = "PASSED"
				}
				finish(&job, outcome)
			}
		}
	}
	if err = g.save(ctx, token, lease, job); err != nil {
		return err
	}
	if job.Phase == "FINISHED" {
		return g.db.Eval(ctx, `if redis.call('GET',KEYS[1])==ARGV[1] then return redis.call('ZREM',KEYS[2],ARGV[2]) end return 0`, []string{"careerlab:judge:worker-lease", "careerlab:judge:ready"}, lease, token).Err()
	}
	return nil
}
func (g *Gateway) save(ctx context.Context, token, lease string, job record) error {
	data, err := json.Marshal(job)
	if err != nil {
		return err
	}
	updated, err := g.db.Eval(ctx, `if redis.call('GET',KEYS[1])~=ARGV[1] then return 0 end redis.call('SET',KEYS[2],ARGV[2]); return 1`, []string{"careerlab:judge:worker-lease", "careerlab:judge:job:" + token}, lease, string(data)).Int()
	if err != nil {
		return err
	}
	if updated != 1 {
		return errors.New("Judge gateway worker lease lost")
	}
	return nil
}
func finish(job *record, outcome string) {
	job.Phase = "FINISHED"
	job.Result.State = "FINISHED"
	job.Result.Outcome = outcome
	job.Result.ResultHash = ""
	data, _ := json.Marshal(job.Result)
	job.Result.ResultHash = digest(data)
	job.Spec.Code = ""
	job.Spec.Driver = ""
	job.Spec.Tests = nil
	job.ExternalToken = ""
}

func (g *Gateway) call(ctx context.Context, method, path string, input, output any) error {
	ctx, span := otel.Tracer("careerlab/judge0-client").Start(ctx, "judge0."+strings.ToLower(method), trace.WithSpanKind(trace.SpanKindClient))
	defer span.End()
	var data []byte
	if input != nil {
		data, _ = json.Marshal(input)
	}
	r, err := http.NewRequestWithContext(ctx, method, strings.TrimSuffix(g.cfg.Judge0URL, "/")+path, bytes.NewReader(data))
	if err != nil {
		return err
	}
	r.Header.Set("Content-Type", "application/json")
	otel.GetTextMapPropagator().Inject(ctx, propagation.HeaderCarrier(r.Header))
	if g.cfg.Judge0Token != "" {
		r.Header.Set("X-Auth-Token", g.cfg.Judge0Token)
	}
	response, err := g.http.Do(r)
	if err != nil {
		return errors.New("Judge0 transport unavailable")
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
		return errors.New("Judge0 request rejected")
	}
	data, err = io.ReadAll(io.LimitReader(response.Body, 65537))
	if err != nil || len(data) > 65536 {
		return errors.New("Judge0 response limit exceeded")
	}
	if json.Unmarshal(data, output) != nil {
		return errors.New("Judge0 response protocol invalid")
	}
	return nil
}
