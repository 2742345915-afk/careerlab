package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"testing"
	"time"

	assessmentmodule "careerlab/server/internal/modules/assessment"
	"careerlab/server/internal/modules/memory"
	coredb "careerlab/server/internal/platform/mysql/sqlc"
)

func TestMySQLInterviewDeletionIsAtomicAndDeniesLateWrites(t *testing.T) {
	a, b := mysqlTestServers(t)
	ctx, stop := context.WithTimeout(context.Background(), 45*time.Second)
	defer stop()
	ownerEmail := id("delete_owner") + "@integration.test"
	otherEmail := id("delete_other") + "@integration.test"
	cookie := account(t, a, ownerEmail)
	other := account(t, a, otherEmail)
	var ownerID, otherID string
	for email, target := range map[string]*string{ownerEmail: &ownerID, otherEmail: &otherID} {
		if err := a.Pool().QueryRowContext(ctx, `SELECT id FROM account_users WHERE email=?`, email).Scan(target); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		clean, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		// Cleanup is limited to this test's randomly identified accounts.
		for _, uid := range []string{ownerID, otherID} {
			for _, statement := range []string{
				`DELETE s FROM memory_sources s JOIN memory_entries m ON m.id=s.entry_id WHERE m.owner_id=?`,
				`DELETE FROM memory_entries WHERE owner_id=?`, `DELETE FROM memory_summaries WHERE owner_id=?`, `DELETE FROM memory_requests WHERE actor_id=?`,
				`DELETE FROM assessment_suggestion_decisions WHERE owner_id=?`, `DELETE FROM assessment_records WHERE owner_id=?`, `DELETE FROM assessment_reports WHERE owner_id=?`,
				`DELETE j FROM coding_dispatch_jobs j JOIN coding_attempts a ON a.id=j.attempt_id JOIN coding_submissions s ON s.id=a.submission_id WHERE s.owner_id=?`,
				`DELETE a FROM coding_attempts a JOIN coding_submissions s ON s.id=a.submission_id WHERE s.owner_id=?`, `DELETE FROM coding_submissions WHERE owner_id=?`,
				`DELETE FROM memory_tasks WHERE owner_id=?`, `DELETE FROM interview_generation_runs WHERE owner_id=?`, `DELETE FROM interview_sessions WHERE owner_id=?`,
				`DELETE FROM resume_versions WHERE owner_id=?`, `DELETE FROM account_sessions WHERE user_id=?`, `DELETE FROM account_users WHERE id=?`,
			} {
				if _, err := a.Pool().ExecContext(clean, statement, uid); err != nil {
					t.Errorf("owned deletion fixture cleanup: %v", err)
				}
			}
		}
	})
	w := call(t, a, "POST", "/api/v1/resumes", map[string]any{"name": "保留的原始简历", "text": "resume-private-keep", "consent": true}, cookie, false)
	mustStatus(t, w, 200)
	resume := value[Resume](t, w)
	mustStatus(t, call(t, a, "POST", "/api/v1/resumes/"+resume.ID+"/confirm", map[string]any{"claims": []Claim{{Text: "resume-private-keep"}}}, cookie, false), 200)
	w = call(t, a, "POST", "/api/v1/interviews", map[string]any{"resumeVersionId": resume.ID, "consent": true, "questionCount": 3, "codingEnabled": true}, cookie, false)
	mustStatus(t, w, 200)
	i := value[Interview](t, w)
	confirmInterview(t, a, cookie, &i)
	base := "/api/v1/interviews/" + i.ID
	w = call(t, a, "POST", base+"/start", map[string]any{"requestId": id("delete_run"), "expectedVersion": i.Version}, cookie, false)
	mustStatus(t, w, 200)
	started := value[runResponse](t, w)
	i = *started.Interview
	questionID, turnID, submissionID, attemptID := id("question"), id("turn"), id("submission"), id("attempt")
	reportID, recordID, taskID, unrelatedTask := id("report"), id("assessment"), id("task"), id("task")
	hash := strings.Repeat("a", 64)
	if err := a.update(ctx, func(d *Data) error {
		current := d.Interviews[i.ID]
		current.Status = "IN_PROGRESS"
		current.Questions = []Question{{ID: questionID, GroupID: current.Plan.Slots[0].ID, Text: "interview-private-question", Kind: "MAIN"}}
		current.Turns = []Turn{{ID: turnID, QuestionID: questionID, Text: "interview-private-answer", Intent: "ANSWER"}}
		current.Assistance = []Assistance{{Text: "interview-private-assistance"}}
		current.Complexity = Complexity{Explanation: "interview-private-explanation"}
		current.Plan.Slots[0].Target = "interview-private-target"
		d.Submissions[submissionID] = &Submission{ID: submissionID, OwnerID: ownerID, InterviewID: i.ID, RequestID: id("request"), Kind: "FORMAL", Language: "JAVASCRIPT", Code: "interview-private-code", Hash: hash, Attempts: []Attempt{{ID: attemptID, RequestID: id("request"), Status: "QUEUED", CreatedAt: time.Now().UTC()}}, CreatedAt: time.Now().UTC()}
		d.Reports[reportID] = &Report{ID: reportID, OwnerID: ownerID, InterviewID: i.ID, Version: 1, Status: "READY", RubricVersion: i.RubricVersion, SelectedSubmissionID: submissionID, SelectedAttemptID: attemptID, CodingArchive: &assessmentmodule.CodingArchive{Code: "interview-private-code-copy"}, Archives: []assessmentmodule.GroupArchive{{Target: "interview-private-target-copy", Answers: []assessmentmodule.AnswerSnapshot{{Text: "interview-private-answer-copy"}}}}, Suggestions: []assessmentmodule.Suggestion{{ID: "suggestion", Text: "interview-private-suggestion"}}}
		d.Assessments[recordID] = &assessmentmodule.Record{ID: recordID, OwnerID: ownerID, InterviewID: i.ID, RequestID: id("request"), EvidenceHash: hash, PlanHash: hash, Groups: []assessmentmodule.GroupEvaluation{{Reference: "interview-private-reference"}}}
		decisionID := id("decision")
		d.SuggestionDecisions[decisionID] = &assessmentmodule.Decision{ID: decisionID, OwnerID: ownerID, ReportID: reportID, SuggestionID: "suggestion", Action: "ACCEPT", TaskID: taskID, Text: "interview-private-edited-action"}
		d.Tasks[taskID] = &Task{ID: taskID, OwnerID: ownerID, InterviewID: i.ID, SourceReportID: reportID, Text: "interview-private-task", Version: 1}
		d.Tasks[unrelatedTask] = &Task{ID: unrelatedTask, OwnerID: ownerID, Text: "unrelated-user-action", Version: 1}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	mem := &memory.Service{DB: a.Pool(), Sources: a}
	if _, err := mem.Create(ctx, ownerID, memory.Input{RequestID: id("memory"), Category: "HISTORICAL_FEEDBACK", Content: "interview-private-memory", Confirmed: true, AllowHistoryReuse: true, Sources: []memory.SourceRef{{Kind: "INTERVIEW", ID: i.ID, Version: i.Version, TurnID: turnID}}}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := mem.SaveSummary(ctx, ownerID, i.ID, memory.SummaryInput{RequestID: id("summary"), SourceVersion: i.Version, Content: "interview-private-summary", TurnIDs: []string{turnID}}); err != nil {
		t.Fatal(err)
	}
	// A leased external call is already in flight when the deletion transaction
	// starts. Deletion must remove this token and lease in the same commit.
	if _, err := a.Pool().ExecContext(ctx, `UPDATE coding_dispatch_jobs SET state='POLLING',external_token='interview-private-token',lease_token='in-flight-lease',lease_until=DATE_ADD(UTC_TIMESTAMP(6),INTERVAL 1 MINUTE) WHERE attempt_id=?`, attemptID); err != nil {
		t.Fatal(err)
	}
	assertPrivateCopies := func(tx interface {
		QueryRowContext(context.Context, string, ...any) *sql.Row
	}, want bool) {
		t.Helper()
		for _, statement := range []string{
			`SELECT GROUP_CONCAT(CAST(payload AS CHAR) SEPARATOR '') FROM interview_sessions WHERE owner_id=?`,
			`SELECT GROUP_CONCAT(CAST(payload AS CHAR) SEPARATOR '') FROM coding_submissions WHERE owner_id=?`,
			`SELECT GROUP_CONCAT(CAST(payload AS CHAR) SEPARATOR '') FROM assessment_reports WHERE owner_id=?`,
			`SELECT GROUP_CONCAT(CAST(payload AS CHAR) SEPARATOR '') FROM assessment_records WHERE owner_id=?`,
			`SELECT GROUP_CONCAT(CAST(payload AS CHAR) SEPARATOR '') FROM assessment_suggestion_decisions WHERE owner_id=?`,
			`SELECT GROUP_CONCAT(content SEPARATOR '') FROM memory_entries WHERE owner_id=?`,
			`SELECT GROUP_CONCAT(content SEPARATOR '') FROM memory_summaries WHERE owner_id=?`,
			`SELECT GROUP_CONCAT(CAST(response AS CHAR) SEPARATOR '') FROM memory_requests WHERE actor_id=?`,
		} {
			var text sql.NullString
			if err := tx.QueryRowContext(ctx, statement, ownerID).Scan(&text); err != nil || strings.Contains(text.String, "interview-private") != want {
				t.Fatalf("private-copy presence wanted %v: query=%s err=%v", want, statement, err)
			}
		}
	}
	assertPrivateCopies(a.Pool(), true)
	// Exercise every SQL erasure hook, then deliberately roll back the real
	// transaction. The source and every derived copy must recover together.
	tx, err := a.Pool().BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	q := coredb.New(tx)
	if err = q.LockCoreState(ctx); err != nil {
		t.Fatal(err)
	}
	before, err := readCore(ctx, tx, q)
	if err != nil {
		t.Fatal(err)
	}
	if err = readAssessmentState(ctx, tx, &before); err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(before)
	after := NewData()
	if err = json.Unmarshal(encoded, &after); err != nil {
		t.Fatal(err)
	}
	deleteInterview(&after, after.Interviews[i.ID], time.Now().UTC())
	if err = writeCore(ctx, tx, q, before, after); err != nil {
		t.Fatal(err)
	}
	if err = writeAssessmentState(ctx, tx, before, after); err != nil {
		t.Fatal(err)
	}
	assertPrivateCopies(tx, false)
	if err = tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	assertPrivateCopies(a.Pool(), true)
	body := map[string]any{"confirm": true, "expectedVersion": i.Version}
	mustStatus(t, call(t, a, "DELETE", base, body, other, false), 404)
	mustStatus(t, call(t, a, "DELETE", base, map[string]any{"expectedVersion": i.Version}, cookie, false), 400)
	mustStatus(t, call(t, a, "DELETE", base, map[string]any{"confirm": true, "expectedVersion": i.Version - 1}, cookie, false), 409)
	mustStatus(t, call(t, a, "DELETE", base, body, cookie, false), 200)
	mustStatus(t, call(t, b, "DELETE", base, body, cookie, false), 200)
	assertPrivateCopies(b.Pool(), false)
	for _, path := range []string{base, base + "/submissions", "/api/v1/reports/" + reportID, "/api/v1/internal/interviews/" + i.ID + "/assessment-context", "/api/v1/internal/interviews/" + i.ID + "/plan-context"} {
		mustStatus(t, call(t, b, "GET", path, nil, cookie, strings.Contains(path, "/internal/")), 404)
	}
	mustStatus(t, call(t, b, "POST", base+"/runs/"+started.Run.ID+"/result", map[string]any{"question": "late-private-result", "stage": "FOUNDATION", "kind": "MAIN"}, cookie, true), 404)
	for _, path := range []string{"/api/v1/interviews", "/api/v1/reports"} {
		w = call(t, b, "GET", path, nil, cookie, false)
		mustStatus(t, w, 200)
		if strings.Contains(w.Body.String(), i.ID) {
			t.Fatal("deleted interview remained listed")
		}
	}
	if _, err = mem.Create(ctx, ownerID, memory.Input{RequestID: id("memory"), Category: "HISTORICAL_FEEDBACK", Content: "late-private-memory", Confirmed: true, AllowHistoryReuse: true, Sources: []memory.SourceRef{{Kind: "INTERVIEW", ID: i.ID, Version: i.Version, TurnID: turnID}}}, false); err == nil {
		t.Fatal("deleted interview accepted a new derived memory")
	}
	var state, token, lease, result string
	if err = b.Pool().QueryRowContext(ctx, `SELECT state,external_token,lease_token,last_error FROM coding_dispatch_jobs WHERE attempt_id=?`, attemptID).Scan(&state, &token, &lease, &result); err != nil || state != "FAILED" || token != "" || lease != "" || result != "INTERVIEW_DELETED" {
		t.Fatalf("leased job survived deletion: state=%s err=%v", state, err)
	}
	if err = b.view(ctx, func(d Data) error {
		if d.Resumes[resume.ID].Deleted || d.Resumes[resume.ID].Text != "resume-private-keep" || d.Tasks[unrelatedTask] == nil || d.Tasks[taskID] != nil {
			t.Fatal("deletion crossed its declared cascade boundary")
		}
		attempt := d.Submissions[submissionID].Attempts[0]
		if !d.Submissions[submissionID].Deleted || attempt.Status != "SYSTEM_ERROR" || attempt.ErrorCode != "INTERVIEW_DELETED" || attempt.Summary != nil || d.Interviews[i.ID].Runs[started.Run.ID].Status != "CANCELLED" {
			t.Fatal("deleted source retained active execution or generation")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// Ordinary immutable-snapshot protection still applies outside deletion.
	if err = b.update(ctx, func(d *Data) error { d.Submissions[submissionID].Code = "resurrected-code"; return nil }); err == nil {
		t.Fatal("a deletion tombstone allowed code resurrection")
	}
}
