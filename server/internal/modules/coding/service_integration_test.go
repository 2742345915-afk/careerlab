package coding

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"careerlab/server/internal/modules/catalog"
	"careerlab/server/internal/platform/judge"
	"careerlab/server/internal/platform/telemetry"
	mysqldriver "github.com/go-sql-driver/mysql"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

// This is an explicit protocol double. It never compiles or runs code and is
// not evidence that a deployed Judge sandbox is safe or produces correct scores.
type integrationPort struct {
	spec           judge.ExecutionSpec
	submits, polls int
	traceparent    string
}

func (p *integrationPort) Submit(ctx context.Context, spec judge.ExecutionSpec) (string, error) {
	p.submits++
	p.spec = spec
	p.traceparent = telemetry.Traceparent(ctx)
	return "private-external-token", nil
}
func (p *integrationPort) Status(ctx context.Context, token string) (judge.Result, error) {
	p.polls++
	return judge.Result{AttemptID: p.spec.AttemptID, State: "FINISHED", Outcome: "PASSED", CodeHash: p.spec.CodeHash, RuntimeVersion: p.spec.RuntimeVersion, TestSetVersion: p.spec.TestSetVersion, ComparatorVersion: p.spec.ComparatorVersion, PassedCount: len(p.spec.Tests), TotalCount: len(p.spec.Tests), ResultHash: strings.Repeat("a", 64)}, nil
}

func TestRemoteMySQLDurableDispatchResumesWithoutResubmit(t *testing.T) {
	dsn := os.Getenv("MYSQL_TEST_DSN")
	if dsn == "" {
		t.Skip("MYSQL_TEST_DSN absent; no database is started locally")
	}
	config, err := mysqldriver.ParseDSN(dsn)
	if err != nil {
		t.Fatal("invalid MYSQL_TEST_DSN")
	}
	config.ParseTime = true
	config.Loc = time.UTC
	db, err := sql.Open("mysql", config.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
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
	if err = db.PingContext(ctx); err != nil {
		t.Fatal("configured test MySQL unavailable")
	}
	var jobsTable int
	if err = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.tables WHERE table_schema=DATABASE() AND table_name='coding_dispatch_jobs'`).Scan(&jobsTable); err != nil || jobsTable != 1 {
		t.Fatal("configured test schema requires explicitly applied migrations 000001-000003")
	}
	uid, iid, sid := newID("testuser"), newID("testinterview"), newID("testsubmission")
	catalogID := newID("testcatalog")
	// A previously published immutable catalog snapshot remains executable even
	// after another version became active. This fixture never changes shared
	// active pointers or publishes a new executable protocol.
	problemConfig, _ := json.Marshal(catalog.Problem{ProblemID: OriginalProblem, ProtocolVersion: ProblemVersion, Title: "Frozen catalog fixture", RightsHolder: "test fixture author", LicenseEvidence: "explicit original test fixture"})
	if _, err = db.ExecContext(ctx, `INSERT INTO catalog_versions(id,kind,name,state,payload,content_hash,validation,created_by) VALUES(?,'PROBLEM','Frozen catalog fixture','RETIRED',?,?,'[]',?)`, catalogID, problemConfig, strings.Repeat("a", 64), uid); err != nil {
		t.Fatal("configured test schema requires catalog migration000007", err)
	}
	defer db.ExecContext(context.Background(), `DELETE FROM catalog_versions WHERE id=?`, catalogID)
	port := &integrationPort{}
	options := Options{GoRuntimeVersion: "test-go-runtime", JavaScriptRuntimeVersion: "test-js-runtime", PollInterval: 100 * time.Millisecond}
	service, err := NewService(db, port, options)
	if err != nil {
		t.Fatal(err)
	}
	attempt := service.NewAttempt(newID("request"), "JAVASCRIPT", "FORMAL")
	defer func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanupCancel()
		for _, statement := range []struct {
			query string
			id    string
		}{{`DELETE FROM coding_dispatch_jobs WHERE attempt_id=?`, attempt.ID}, {`DELETE FROM coding_attempts WHERE id=?`, attempt.ID}, {`DELETE FROM coding_submissions WHERE id=?`, sid}, {`DELETE FROM interview_sessions WHERE id=?`, iid}, {`DELETE FROM account_users WHERE id=?`, uid}} {
			if _, err := db.ExecContext(cleanupCtx, statement.query, statement.id); err != nil {
				t.Errorf("test cleanup failed: %v", err)
			}
		}
	}()
	// Fixtures use only this test's identifiers, in the explicitly configured
	// remote database. This test does not create a database or run migrations.
	credential, _ := json.Marshal(map[string]any{"id": uid, "email": uid + "@test.invalid", "name": "Judge protocol test", "hash": "not-a-real-login", "salt": "test"})
	if _, err = db.ExecContext(ctx, `INSERT INTO account_users(id,email,payload) VALUES(?,?,?)`, uid, uid+"@test.invalid", credential); err != nil {
		t.Fatal(err)
	}
	interview, _ := json.Marshal(map[string]any{"id": iid, "ownerId": uid, "version": 1, "status": "IN_PROGRESS", "stage": "CODING"})
	if _, err = db.ExecContext(ctx, `INSERT INTO interview_sessions(id,owner_id,version,status,payload) VALUES(?,?,1,'IN_PROGRESS',?)`, iid, uid, interview); err != nil {
		t.Fatal(err)
	}
	sub := submission{ID: sid, OwnerID: uid, InterviewID: iid, Kind: "FORMAL", ProblemID: OriginalProblem, ProblemVersion: catalogID, Language: "JAVASCRIPT", Code: "function missingInteger(nums){throw new Error('must not run in test');}", Hash: ""}
	// A frozen source hash is verified independently before a request can be sent.
	sub.Hash = sourceHash(sub.Code)
	subPayload, _ := json.Marshal(sub)
	if _, err = db.ExecContext(ctx, `INSERT INTO coding_submissions(id,interview_id,owner_id,request_id,code_hash,kind,payload) VALUES(?,?,?,?,?,'FORMAL',?)`, sid, iid, uid, newID("request"), sub.Hash, subPayload); err != nil {
		t.Fatal(err)
	}
	attemptPayload, _ := json.Marshal(attempt)
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `INSERT INTO coding_attempts(id,submission_id,request_id,status,payload) VALUES(?,?,?,'QUEUED',?)`, attempt.ID, sid, attempt.RequestID, attemptPayload); err != nil {
		t.Fatal(err)
	}
	traceID, _ := trace.TraceIDFromHex("4bf92f3577b34da6a3ce929d0e0e4736")
	parentSpanID, _ := trace.SpanIDFromHex("00f067aa0ba902b7")
	traceparent := "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"
	enqueueCtx := trace.ContextWithSpanContext(ctx, trace.NewSpanContext(trace.SpanContextConfig{TraceID: traceID, SpanID: parentSpanID, TraceFlags: trace.FlagsSampled}))
	if err = EnqueueTx(enqueueCtx, tx, attempt.ID); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	var count int
	if err = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM coding_dispatch_jobs WHERE attempt_id=?`, attempt.ID).Scan(&count); err != nil || count != 1 {
		t.Fatal("accepted attempt not atomically scheduled", err)
	}
	var storedTraceparent string
	if err = db.QueryRowContext(ctx, `SELECT traceparent FROM coding_dispatch_jobs WHERE attempt_id=?`, attempt.ID).Scan(&storedTraceparent); err != nil || storedTraceparent != traceparent {
		t.Fatalf("dispatch did not persist complete traceparent %q: %v", storedTraceparent, err)
	}
	if err = service.Step(ctx); err != nil {
		t.Fatal(err)
	}
	if !telemetry.ValidTraceparent(port.traceparent) || !strings.HasPrefix(port.traceparent, "00-4bf92f3577b34da6a3ce929d0e0e4736-") || port.traceparent == traceparent {
		t.Fatalf("dispatch worker did not create a child span: %q", port.traceparent)
	}
	var token, state string
	if err = db.QueryRowContext(ctx, `SELECT external_token,state FROM coding_dispatch_jobs WHERE attempt_id=?`, attempt.ID).Scan(&token, &state); err != nil {
		t.Fatal(err)
	}
	if token != "private-external-token" || state != "POLLING" || port.submits != 1 {
		t.Fatal("external token not committed before polling")
	}
	if port.spec.ProblemVersion != catalogID || port.spec.ProblemID != OriginalProblem || len(port.spec.Tests) != 8 {
		t.Fatal("published content version did not resolve the exact registered execution protocol")
	}
	// A fresh service instance recovers the existing durable token. It does not
	// re-submit code because the original HTTP/SSE connection disappeared.
	resumed, err := NewService(db, port, options)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, `UPDATE coding_dispatch_jobs SET available_at=UTC_TIMESTAMP(6) WHERE attempt_id=?`, attempt.ID); err != nil {
		t.Fatal(err)
	}
	if err = resumed.Step(ctx); err != nil {
		t.Fatal(err)
	}
	var publicJSON []byte
	if err = db.QueryRowContext(ctx, `SELECT status,payload FROM coding_attempts WHERE id=?`, attempt.ID).Scan(&state, &publicJSON); err != nil {
		t.Fatal(err)
	}
	if state != "PASSED" || port.submits != 1 || port.polls != 1 {
		t.Fatal("durable resume repeated submit or lost result")
	}
	if strings.Contains(string(publicJSON), token) || strings.Contains(string(publicJSON), "driver") || strings.Contains(string(publicJSON), "expected") {
		t.Fatal("restricted attempt leaked private Judge protocol")
	}
	t.Run("deletionRejectsLateGatewayResponses", func(t *testing.T) {
		const lease = "delete-test-in-flight-lease"
		if _, err = db.ExecContext(ctx, `UPDATE coding_dispatch_jobs SET state='POLLING',external_token='private-token-to-delete',lease_token=?,lease_until=DATE_ADD(UTC_TIMESTAMP(6),INTERVAL 1 MINUTE) WHERE attempt_id=?`, lease, attempt.ID); err != nil {
			t.Fatal(err)
		}
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		if err = lockCore(ctx, tx); err != nil {
			t.Fatal(err)
		}
		if err = CancelInterviewTx(ctx, tx, uid, iid); err != nil {
			t.Fatal(err)
		}
		if err = tx.Commit(); err != nil {
			t.Fatal(err)
		}
		stale := &leasedJob{attempt: attempt, leaseToken: lease}
		if err = service.saveToken(ctx, stale, "late-private-external-token"); err != nil {
			t.Fatal(err)
		}
		if err = service.finish(ctx, stale, "WRONG_ANSWER", "", &Summary{TotalCount: 8}, strings.Repeat("b", 64)); err != nil {
			t.Fatal(err)
		}
		var state, token, currentLease, reason string
		if err = db.QueryRowContext(ctx, `SELECT state,external_token,lease_token,last_error FROM coding_dispatch_jobs WHERE attempt_id=?`, attempt.ID).Scan(&state, &token, &currentLease, &reason); err != nil || state != "FAILED" || token != "" || currentLease != "" || reason != "INTERVIEW_DELETED" {
			t.Fatalf("late callback restored a deleted dispatch job: state=%s err=%v", state, err)
		}
		var after []byte
		if err = db.QueryRowContext(ctx, `SELECT payload FROM coding_attempts WHERE id=?`, attempt.ID).Scan(&after); err != nil || string(after) != string(publicJSON) {
			t.Fatalf("late callback changed execution artifact: %v", err)
		}
	})
}
