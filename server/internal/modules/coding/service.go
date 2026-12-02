package coding

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"careerlab/server/internal/modules/catalog"
	"careerlab/server/internal/modules/codingprotocol"
	"careerlab/server/internal/platform/judge"
	"careerlab/server/internal/platform/telemetry"
	"go.opentelemetry.io/otel/trace"
)

type Options struct {
	GoRuntimeVersion         string
	JavaScriptRuntimeVersion string
	Workers                  int
	PollInterval             time.Duration
	LeaseDuration            time.Duration
	MaxDispatchAttempts      int
	MaxPollAttempts          int
}

type Service struct {
	db      *sql.DB
	port    judge.Port
	options Options
}

// EnqueueTx is called by the owning application transaction immediately after
// accepting a QUEUED attempt. The finite deadline/budget is never reset by a
// duplicate API replay. No database triggers or privileged server settings are
// required, and no external Judge call occurs inside this transaction.
func EnqueueTx(ctx context.Context, tx *sql.Tx, attemptID string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO coding_dispatch_jobs(attempt_id,traceparent,available_at,deadline_at,created_at) VALUES(?,?,UTC_TIMESTAMP(6),DATE_ADD(UTC_TIMESTAMP(6), INTERVAL 10 MINUTE),UTC_TIMESTAMP(6)) ON DUPLICATE KEY UPDATE attempt_id=attempt_id`, attemptID, telemetry.Traceparent(ctx))
	return err
}

// CancelInterviewTx is called under the source owner's core transaction lock.
// Clearing the lease makes any in-flight gateway response fail its existing
// compare-and-set check, so a late result cannot restore deleted artifacts.
func CancelInterviewTx(ctx context.Context, tx *sql.Tx, owner, interviewID string) error {
	_, err := tx.ExecContext(ctx, `UPDATE coding_dispatch_jobs j JOIN coding_attempts a ON a.id=j.attempt_id JOIN coding_submissions s ON s.id=a.submission_id SET j.state='FAILED',j.external_token='',j.lease_token='',j.lease_until=NULL,j.last_error='INTERVIEW_DELETED',j.completed_at=UTC_TIMESTAMP(6) WHERE s.owner_id=? AND s.interview_id=?`, owner, interviewID)
	return err
}

func NewService(db *sql.DB, port judge.Port, options Options) (*Service, error) {
	if db == nil || port == nil {
		return nil, errors.New("Judge dispatch requires MySQL and an isolated JudgePort")
	}
	if options.GoRuntimeVersion == "" || options.JavaScriptRuntimeVersion == "" || len(options.GoRuntimeVersion) > 128 || len(options.JavaScriptRuntimeVersion) > 128 {
		return nil, errors.New("both exact Judge runtime versions must be configured")
	}
	if options.Workers <= 0 {
		options.Workers = 2
	}
	if options.Workers > 8 {
		return nil, errors.New("Judge dispatch permits at most 8 workers")
	}
	if options.PollInterval <= 0 {
		options.PollInterval = time.Second
	}
	if options.PollInterval < 100*time.Millisecond {
		return nil, errors.New("Judge poll interval must be at least 100ms")
	}
	if options.LeaseDuration <= 0 {
		options.LeaseDuration = 45 * time.Second
	}
	if options.LeaseDuration < 30*time.Second {
		return nil, errors.New("Judge dispatch lease must exceed network timeout")
	}
	if options.MaxDispatchAttempts <= 0 {
		options.MaxDispatchAttempts = 3
	}
	if options.MaxDispatchAttempts > 5 {
		return nil, errors.New("Judge dispatch retry cap is 5")
	}
	if options.MaxPollAttempts <= 0 {
		options.MaxPollAttempts = 120
	}
	if options.MaxPollAttempts > 600 {
		return nil, errors.New("Judge status retry cap is 600")
	}
	return &Service{db: db, port: port, options: options}, nil
}

// Run owns bounded background workers in the API process. Network calls happen
// outside SQL transactions; shutdown cancels both network requests and SQL waits.
// A lease left by a stopped process becomes claimable after its finite expiry.
func (s *Service) Run(ctx context.Context) error {
	var group sync.WaitGroup
	for i := 0; i < s.options.Workers; i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			ticker := time.NewTicker(s.options.PollInterval)
			defer ticker.Stop()
			for {
				if ctx.Err() != nil {
					return
				}
				_ = s.Step(ctx)
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
				}
			}
		}()
	}
	group.Wait()
	return nil
}

type leasedJob struct {
	attempt                  Attempt
	submission               submission
	state, token, leaseToken string
	dispatchCount, pollCount int
	deadline                 time.Time
	traceparent              string
}

func lockCore(ctx context.Context, tx *sql.Tx) error {
	var id int
	return tx.QueryRowContext(ctx, `SELECT id FROM platform_core_lock WHERE id=1 FOR UPDATE`).Scan(&id)
}

func (s *Service) claim(parent context.Context) (*leasedJob, error) {
	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
	defer cancel()
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err = lockCore(ctx, tx); err != nil {
		return nil, err
	}
	job := &leasedJob{}
	var attemptJSON, submissionJSON []byte
	var attemptID string
	err = tx.QueryRowContext(ctx, `SELECT j.attempt_id,j.state,j.external_token,j.dispatch_count,j.poll_count,j.deadline_at,j.traceparent,a.payload,s.payload FROM coding_dispatch_jobs j JOIN coding_attempts a ON a.id=j.attempt_id JOIN coding_submissions s ON s.id=a.submission_id WHERE j.state IN ('READY','DISPATCHING','POLLING') AND j.available_at<=UTC_TIMESTAMP(6) AND (j.lease_until IS NULL OR j.lease_until<UTC_TIMESTAMP(6)) ORDER BY j.available_at,j.created_at LIMIT 1 FOR UPDATE SKIP LOCKED`).Scan(&attemptID, &job.state, &job.token, &job.dispatchCount, &job.pollCount, &job.deadline, &job.traceparent, &attemptJSON, &submissionJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(attemptJSON, &job.attempt); err != nil {
		return nil, err
	}
	if err = json.Unmarshal(submissionJSON, &job.submission); err != nil {
		return nil, err
	}
	if job.attempt.ID != attemptID {
		return nil, errors.New("attempt payload identity mismatch")
	}
	job.leaseToken = newID("lease")
	now := time.Now().UTC()
	// Persist the call budget before contacting the gateway. A crash between an
	// external acceptance and token persistence may require an idempotent re-submit,
	// but cannot reset the dispatch budget on every process restart.
	_, err = tx.ExecContext(ctx, `UPDATE coding_dispatch_jobs SET lease_token=?,lease_until=?,state=CASE WHEN external_token='' THEN 'DISPATCHING' ELSE 'POLLING' END,dispatch_count=dispatch_count+IF(external_token='',1,0),poll_count=poll_count+IF(external_token='',0,1) WHERE attempt_id=?`, job.leaseToken, now.Add(s.options.LeaseDuration), attemptID)
	if err != nil {
		return nil, err
	}
	if job.token == "" {
		job.dispatchCount++
	} else {
		job.pollCount++
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return job, nil
}

// Step processes at most one leased job. It is exported for deterministic worker
// integration tests, not as an HTTP endpoint. An HTTP/SSE disconnect does not
// cancel an already accepted execution job.
func (s *Service) Step(ctx context.Context) error {
	job, err := s.claim(ctx)
	if err != nil || job == nil {
		return err
	}
	if job.traceparent != "" {
		if !telemetry.ValidTraceparent(job.traceparent) {
			return s.finish(ctx, job, "SYSTEM_ERROR", "JUDGE_TRACE_CONTEXT_INVALID", nil, "")
		}
		var span trace.Span
		ctx, span, _ = telemetry.StartRemote(ctx, job.traceparent, "coding.dispatch", trace.SpanKindConsumer)
		defer span.End()
	}
	if job.attempt.Status != "QUEUED" && job.attempt.Status != "RUNNING" {
		return s.finish(ctx, job, "SYSTEM_ERROR", "JUDGE_STALE_ATTEMPT", nil, "")
	}
	if !time.Now().Before(job.deadline) {
		return s.finish(ctx, job, "SYSTEM_ERROR", "JUDGE_TIMEOUT", nil, "")
	}
	protocolSubmission := job.submission
	if _, registered := codingprotocol.LookupProtocol(protocolSubmission.ProblemID, protocolSubmission.ProblemVersion); !registered {
		config, resolveErr := catalog.ResolveProblemByID(ctx, s.db, protocolSubmission.ProblemVersion, protocolSubmission.ProblemID)
		if resolveErr != nil {
			return s.finish(ctx, job, "SYSTEM_ERROR", "JUDGE_PROTOCOL_ERROR", nil, "")
		}
		protocolSubmission.ProblemVersion = config.ProtocolVersion
	}
	spec, err := specFor(protocolSubmission, job.attempt)
	if err != nil {
		return s.finish(ctx, job, "SYSTEM_ERROR", "JUDGE_PROTOCOL_ERROR", nil, "")
	}
	// The dispatcher uses a registered fixed protocol, while the Judge result
	// remains bound to the exact immutable published content version selected
	// before this interview began.
	spec.ProblemVersion = job.submission.ProblemVersion
	networkCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if job.token == "" {
		if job.dispatchCount > s.options.MaxDispatchAttempts {
			return s.finish(ctx, job, "SYSTEM_ERROR", "JUDGE_DISPATCH_LIMIT", nil, "")
		}
		token, callErr := s.port.Submit(networkCtx, spec)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if callErr != nil {
			return s.retry(ctx, job, "JUDGE_SUBMIT_FAILED", true, callErr)
		}
		return s.saveToken(ctx, job, token)
	}
	if job.pollCount > s.options.MaxPollAttempts {
		return s.finish(ctx, job, "SYSTEM_ERROR", "JUDGE_POLL_LIMIT", nil, "")
	}
	result, callErr := s.port.Status(networkCtx, job.token)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if callErr != nil {
		return s.retry(ctx, job, "JUDGE_STATUS_FAILED", false, callErr)
	}
	status, summary, err := validatedResult(spec, result)
	if err != nil {
		return s.finish(ctx, job, "SYSTEM_ERROR", "JUDGE_PROTOCOL_ERROR", nil, "")
	}
	if status == "QUEUED" || status == "RUNNING" {
		return s.schedulePoll(ctx, job, status)
	}
	code := ""
	if status == "SYSTEM_ERROR" {
		code = "JUDGE_SYSTEM_ERROR"
	}
	return s.finish(ctx, job, status, code, summary, result.ResultHash)
}

func (s *Service) transaction(parent context.Context, job *leasedJob, fn func(context.Context, *sql.Tx) error) error {
	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
	defer cancel()
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = lockCore(ctx, tx); err != nil {
		return err
	}
	var lease string
	err = tx.QueryRowContext(ctx, `SELECT lease_token FROM coding_dispatch_jobs WHERE attempt_id=? AND state IN ('DISPATCHING','POLLING') FOR UPDATE`, job.attempt.ID).Scan(&lease)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if lease != job.leaseToken {
		return nil
	}
	if err = fn(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Service) saveToken(ctx context.Context, job *leasedJob, token string) error {
	if len(token) < 8 || len(token) > 256 {
		return s.finish(ctx, job, "SYSTEM_ERROR", "JUDGE_PROTOCOL_ERROR", nil, "")
	}
	return s.transaction(ctx, job, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE coding_dispatch_jobs SET external_token=?,state='POLLING',lease_until=NULL,lease_token='',available_at=?,last_error='' WHERE attempt_id=?`, token, time.Now().UTC().Add(s.options.PollInterval), job.attempt.ID)
		if err != nil {
			return err
		}
		return writeAttempt(ctx, tx, job.attempt, "RUNNING", "", nil, "", false)
	})
}

func (s *Service) schedulePoll(ctx context.Context, job *leasedJob, status string) error {
	return s.transaction(ctx, job, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE coding_dispatch_jobs SET state='POLLING',lease_until=NULL,lease_token='',available_at=?,last_error='' WHERE attempt_id=?`, time.Now().UTC().Add(s.options.PollInterval), job.attempt.ID)
		if err != nil {
			return err
		}
		return writeAttempt(ctx, tx, job.attempt, status, "", nil, "", false)
	})
}

func (s *Service) retry(ctx context.Context, job *leasedJob, code string, dispatch bool, cause error) error {
	var gateway *judge.GatewayError
	if errors.As(cause, &gateway) && !gateway.Retryable() {
		return s.finish(ctx, job, "SYSTEM_ERROR", code, nil, "")
	}
	count := job.pollCount
	limit := s.options.MaxPollAttempts
	state := "POLLING"
	if dispatch {
		count = job.dispatchCount
		limit = s.options.MaxDispatchAttempts
		state = "READY"
	}
	if count >= limit {
		return s.finish(ctx, job, "SYSTEM_ERROR", code, nil, "")
	}
	backoff := time.Second * time.Duration(1<<min(count, 5))
	return s.transaction(ctx, job, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE coding_dispatch_jobs SET state=?,lease_until=NULL,lease_token='',available_at=?,last_error=? WHERE attempt_id=?`, state, time.Now().UTC().Add(backoff), code, job.attempt.ID)
		return err
	})
}

func (s *Service) finish(ctx context.Context, job *leasedJob, status, code string, summary *Summary, resultHash string) error {
	return s.transaction(ctx, job, func(ctx context.Context, tx *sql.Tx) error {
		if err := writeAttempt(ctx, tx, job.attempt, status, code, summary, resultHash, true); err != nil {
			return err
		}
		state := "COMPLETED"
		if status == "SYSTEM_ERROR" {
			state = "FAILED"
		}
		_, err := tx.ExecContext(ctx, `UPDATE coding_dispatch_jobs SET state=?,lease_until=NULL,lease_token='',last_error=?,completed_at=UTC_TIMESTAMP(6) WHERE attempt_id=?`, state, code, job.attempt.ID)
		return err
	})
}

func writeAttempt(ctx context.Context, tx *sql.Tx, attempt Attempt, status, code string, summary *Summary, resultHash string, terminal bool) error {
	attempt.Status = status
	attempt.ErrorCode = code
	attempt.Message = ""
	attempt.Summary = summary
	attempt.ResultHash = resultHash
	if code != "" {
		attempt.Message = "隔离判题服务未取得可信结果；系统错误不计为代码错误"
	}
	if terminal {
		now := time.Now().UTC()
		attempt.CompletedAt = &now
	}
	payload, err := json.Marshal(attempt)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE coding_attempts SET status=?,payload=? WHERE id=? AND status IN ('QUEUED','RUNNING')`, status, payload, attempt.ID)
	return err
}
