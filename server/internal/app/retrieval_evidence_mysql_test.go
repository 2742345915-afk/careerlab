package app

import (
	"careerlab/server/internal/modules/memory"
	"careerlab/server/internal/modules/retrieval"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestMySQLAgentRetrievalAuthorizationDependenciesAndRevocation(t *testing.T) {
	s, other := mysqlTestServers(t)
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	cookie := account(t, s, id("retrieval_owner")+"@integration.test")
	owner := value[struct {
		User User `json:"user"`
	}](t, call(t, s, "GET", "/api/v1/me", nil, cookie, false)).User.ID
	topic := strings.TrimPrefix(id(""), "_")
	sourceIDs := []string{}
	fixture := func(kind string, model, derived, approved, expired bool) (string, string) {
		t.Helper()
		sid, did, vid, cid := id("rs"), id("rd"), id("rv"), id("rc")
		sourceIDs = append(sourceIDs, sid)
		until := any(nil)
		if expired {
			until = time.Now().UTC().Add(-time.Minute)
		}
		if _, err := s.Pool().ExecContext(ctx, `INSERT INTO knowledge_sources(id,name,kind,rights_holder,license_evidence,contact,allow_storage,allow_model,allow_display,allow_summary,valid_until,created_by) VALUES(?,'explicit retrieval fixture','ORIGINAL','test author','owned test content','test@integration.test',TRUE,?,TRUE,?,?,?)`, sid, model, derived, until, owner); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Pool().ExecContext(ctx, `INSERT INTO knowledge_documents(id,source_id) VALUES(?,?)`, did, sid); err != nil {
			t.Fatal(err)
		}
		state, index := "DRAFT", "NOT_BUILT"
		if approved {
			state, index = "APPROVED", "READY"
		}
		body := topic + " explicit authorized source technical content"
		if _, err := s.Pool().ExecContext(ctx, `INSERT INTO knowledge_versions(id,document_id,version,content_type,title,body,content_hash,rights_statement,job_direction,discussion,tags,allow_model,allow_display,review_status,index_status,created_by) VALUES(?,?,1,?,'fixture',?,?,'test authorization','test','',JSON_ARRAY(),?,TRUE,?,?,?)`, vid, did, kind, body, digest(body), model, state, index, owner); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Pool().ExecContext(ctx, `INSERT INTO knowledge_chunks(id,version_id,ordinal,body) VALUES(?,?,0,?)`, cid, vid, body); err != nil {
			t.Fatal(err)
		}
		return sid, cid
	}
	t.Cleanup(func() {
		clean, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		for _, q := range []string{`DELETE FROM assessment_records WHERE owner_id=?`, `DELETE FROM assessment_reports WHERE owner_id=?`, `DELETE FROM interview_generation_runs WHERE owner_id=?`, `DELETE FROM interview_sessions WHERE owner_id=?`, `DELETE FROM account_sessions WHERE user_id=?`} {
			if _, err := s.Pool().ExecContext(clean, q, owner); err != nil {
				t.Error(err)
			}
		}
		for _, sid := range sourceIDs {
			for _, q := range []string{`DELETE c FROM knowledge_chunks c JOIN knowledge_versions v ON v.id=c.version_id JOIN knowledge_documents d ON d.id=v.document_id WHERE d.source_id=?`, `DELETE v FROM knowledge_versions v JOIN knowledge_documents d ON d.id=v.document_id WHERE d.source_id=?`, `DELETE FROM knowledge_documents WHERE source_id=?`, `DELETE FROM knowledge_cleanup_jobs WHERE source_id=?`, `DELETE FROM knowledge_sources WHERE id=?`} {
				if _, err := s.Pool().ExecContext(clean, q, sid); err != nil {
					t.Error(err)
				}
			}
		}
		if _, err := s.Pool().ExecContext(clean, `DELETE FROM account_users WHERE id=?`, owner); err != nil {
			t.Error(err)
		}
	})
	techSource, techID := fixture("TECHNICAL", true, true, true, false)
	_, experienceID := fixture("EXPERIENCE", true, true, true, false)
	fixture("TECHNICAL", false, true, true, false)
	fixture("TECHNICAL", true, false, true, false)
	fixture("TECHNICAL", true, true, false, false)
	fixture("TECHNICAL", true, true, true, true)
	create := func() Interview {
		w := call(t, s, "POST", "/api/v1/interviews", map[string]any{"consent": true, "questionCount": 3, "topics": []string{topic}}, cookie, false)
		mustStatus(t, w, 200)
		return value[Interview](t, w)
	}
	contextMap := func(i Interview, path string) map[string]any {
		w := call(t, other, "GET", "/api/v1/internal/interviews/"+i.ID+path, nil, cookie, true)
		mustStatus(t, w, 200)
		return value[map[string]any](t, w)
	}
	check := func(c map[string]any, want string) {
		t.Helper()
		p := c["retrievalEvidence"].(map[string]any)
		items := p["items"].([]any)
		if len(items) != 1 || items[0].(map[string]any)["id"] != want {
			t.Fatalf("retrieval did not filter type/state/purpose: %v", p)
		}
		if p["vectorAvailable"] != true || p["strategy"] != retrieval.Strategy {
			t.Fatal("sparse vector strategy was not reported")
		}
	}
	validate := func(i Interview, c map[string]any, code int) {
		t.Helper()
		mustStatus(t, call(t, other, "POST", "/api/v1/internal/interviews/"+i.ID+"/retrieval/validate", c["retrievalValidation"], cookie, true), code)
	}
	plan := create()
	pc := contextMap(plan, "/plan-context")
	check(pc, experienceID)
	validate(plan, pc, 200)
	wrong := map[string]any{}
	for k, v := range pc["retrievalValidation"].(map[string]any) {
		wrong[k] = v
	}
	wrong["role"] = "TRAINING"
	mustStatus(t, call(t, s, "POST", "/api/v1/internal/interviews/"+plan.ID+"/retrieval/validate", wrong, cookie, true), 409)
	wrong["role"] = "PLAN"
	wrong["expectedVersion"] = plan.Version + 1
	mustStatus(t, call(t, s, "POST", "/api/v1/internal/interviews/"+plan.ID+"/retrieval/validate", wrong, cookie, true), 409)
	targets := []PlanTarget{}
	for _, slot := range plan.Plan.Slots {
		targets = append(targets, PlanTarget{SlotID: slot.ID, Stage: slot.Stage, Target: "explicit coverage fixture", EvidenceIDs: []string{experienceID}})
	}
	mustStatus(t, call(t, s, "POST", "/api/v1/internal/interviews/"+plan.ID+"/plan", PlanProposal{RequestID: id("planreq"), ExpectedVersion: plan.Version, InputPlanHash: plan.Plan.Hash, Model: "local-fixture", PromptVersion: "interview-plan-v1", ParameterHash: strings.Repeat("a", 64), Targets: targets}, cookie, true), 200)
	i := create()
	confirmInterview(t, s, cookie, &i)
	start := func(i Interview) runResponse {
		w := call(t, s, "POST", "/api/v1/interviews/"+i.ID+"/start", map[string]any{"requestId": id("req"), "expectedVersion": i.Version}, cookie, false)
		mustStatus(t, w, 200)
		return value[runResponse](t, w)
	}
	run := start(i)
	qc := contextMap(*run.Interview, "/context")
	check(qc, techID)
	validate(*run.Interview, qc, 200)
	mustStatus(t, call(t, s, "POST", "/api/v1/interviews/"+i.ID+"/runs/"+run.Run.ID+"/result", map[string]any{"question": topic + " question fixture", "stage": "FOUNDATION", "kind": "MAIN", "evidenceIds": []string{experienceID}}, cookie, true), 400)
	mustStatus(t, call(t, s, "POST", "/api/v1/interviews/"+i.ID+"/runs/"+run.Run.ID+"/result", map[string]any{"question": topic + " question fixture", "stage": "FOUNDATION", "kind": "MAIN", "evidenceIds": []string{techID}}, cookie, true), 200)
	clarify := contextMap(i, "/assistance-context?kind=CLARIFY")
	if _, ok := clarify["retrievalEvidence"]; ok {
		t.Fatal("formal clarification got public reference answers")
	}
	if err := s.update(ctx, func(d *Data) error { x := d.Interviews[i.ID]; x.Mode = "TRAINING"; x.Version++; return nil }); err != nil {
		t.Fatal(err)
	}
	tc := contextMap(i, "/assistance-context?kind=HINT")
	check(tc, techID)
	validate(i, tc, 200)
	var current Interview
	data, _ := json.Marshal(tc["interview"])
	json.Unmarshal(data, &current)
	mustStatus(t, call(t, s, "POST", "/api/v1/internal/interviews/"+i.ID+"/assistance", map[string]any{"requestId": id("hint"), "expectedVersion": current.Version, "questionId": current.Questions[0].ID, "kind": "HINT", "text": "derived assistance fixture", "evidenceIds": []string{techID}, "model": "local-fixture", "promptVersion": "training-assistance-v1"}, cookie, true), 200)
	if err := s.update(ctx, func(d *Data) error {
		x := d.Interviews[i.ID]
		x.Status = "COMPLETED"
		x.Questions[0].Answered = true
		x.Turns = append(x.Turns, Turn{ID: id("answer"), QuestionID: x.Questions[0].ID, GroupID: x.Questions[0].GroupID, Intent: "ANSWER", Text: "independent original answer"})
		x.Version++
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	rc := contextMap(i, "/assessment-context")
	check(rc, techID)
	validate(i, rc, 200)
	data, _ = json.Marshal(rc["interview"])
	json.Unmarshal(data, &current)
	dimensions := map[string]any{}
	for _, key := range []string{"technicalCorrectness", "completeness", "application", "expression"} {
		dimensions[key] = map[string]any{"level": 2, "evidenceIds": []string{techID}, "rationale": "explicit assessment fixture"}
	}
	group := map[string]any{"groupId": current.Questions[0].GroupID, "dimensions": dimensions, "reference": "explicit technical reference", "referenceKind": "TECHNICAL_REFERENCE", "referenceConditions": "explicit fixture conditions", "referenceEvidenceIds": []string{techID}, "alternatives": []string{}, "gaps": []string{}, "suggestions": []string{}}
	assessmentBody := map[string]any{"requestId": id("assessment"), "expectedVersion": current.Version, "evidenceHash": rc["evidenceHash"], "planHash": rc["planHash"], "metadata": map[string]any{"model": "local-fixture", "promptVersion": "review-agent-v1", "parameterHash": strings.Repeat("a", 64), "rubricVersion": current.RubricVersion}, "groups": []any{group}}
	// Public technical references cannot stand in for candidate answer evidence.
	mustStatus(t, call(t, s, "POST", "/api/v1/internal/interviews/"+i.ID+"/assessments", assessmentBody, cookie, true), 400)
	for _, rating := range dimensions {
		rating.(map[string]any)["evidenceIds"] = []string{current.Turns[0].ID}
	}
	aw := call(t, s, "POST", "/api/v1/internal/interviews/"+i.ID+"/assessments", assessmentBody, cookie, true)
	mustStatus(t, aw, 201)
	reportResponse := call(t, s, "POST", "/api/v1/interviews/"+i.ID+"/report", nil, cookie, false)
	mustStatus(t, reportResponse, 200)
	report := value[Report](t, reportResponse)
	late := create()
	confirmInterview(t, s, cookie, &late)
	lr := start(late)
	lc := contextMap(*lr.Interview, "/context")
	check(lc, techID)
	if _, err := s.Pool().ExecContext(ctx, `UPDATE knowledge_sources SET state='WITHDRAWN',allow_model=FALSE,version=version+1 WHERE id=?`, techSource); err != nil {
		t.Fatal(err)
	}
	validate(*lr.Interview, lc, 409)
	// Refusing all dependencies matters even when the model omits every citation.
	mustStatus(t, call(t, other, "POST", "/api/v1/interviews/"+late.ID+"/runs/"+lr.Run.ID+"/result", map[string]any{"question": "uncited stale derived fixture", "stage": "FOUNDATION", "kind": "MAIN", "evidenceIds": []string{}}, cookie, true), 409)
	read := call(t, other, "GET", "/api/v1/interviews/"+i.ID, nil, cookie, false)
	mustStatus(t, read, 200)
	saved := value[Interview](t, read)
	if !saved.RetrievalInvalidated || !saved.Questions[0].SourceUnavailable || saved.Questions[0].Text == current.Questions[0].Text || saved.Assistance[0].Text == "derived assistance fixture" || saved.Turns[0].Text != "independent original answer" {
		t.Fatal("mixed source content not masked or independent answer changed")
	}
	rw := call(t, other, "GET", "/api/v1/reports/"+report.ID, nil, cookie, false)
	mustStatus(t, rw, 200)
	if !value[Report](t, rw).SourceRedacted {
		t.Fatal("report retained invalid derivative")
	}
	tx, err := s.Pool().BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.ValidateMemorySourcesTx(ctx, tx, owner, []memory.SourceRef{{Kind: "INTERVIEW", ID: i.ID, Version: current.Version}}); err == nil {
		tx.Rollback()
		t.Fatal("late derived memory accepted withdrawn public dependency")
	}
	tx.Rollback()
	// A single pool connection must suffice for keyword reads and dependency locks.
	s.Pool().SetMaxOpenConns(1)
	s.Pool().SetMaxIdleConns(1)
	fresh := create()
	w := call(t, s, "GET", "/api/v1/internal/interviews/"+fresh.ID+"/plan-context", nil, cookie, true)
	mustStatus(t, w, 200)
	pfc := value[map[string]any](t, w)
	check(pfc, experienceID)
}
