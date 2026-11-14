package app

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	assessmentmodule "careerlab/server/internal/modules/assessment"
)

func assessmentFixture(t *testing.T, s *Server) (*http.Cookie, *Interview, string) {
	t.Helper()
	alice := account(t, s, id("assessment")+"@example.test")
	created := call(t, s, "POST", "/api/v1/resumes", map[string]any{"name": "测试资料", "text": "负责测试事务与幂等", "consent": true}, alice, false)
	mustStatus(t, created, 200)
	resume := value[Resume](t, created)
	mustStatus(t, call(t, s, "POST", "/api/v1/resumes/"+resume.ID+"/confirm", map[string]any{"claims": []map[string]string{{"text": "负责测试事务与幂等", "anchor": "段落1"}}}, alice, false), 200)
	created = call(t, s, "POST", "/api/v1/interviews", map[string]any{"resumeVersionId": resume.ID, "consent": true, "codingEnabled": false, "questionCount": 3}, alice, false)
	mustStatus(t, created, 200)
	interview := value[Interview](t, created)
	if err := s.db.Update(func(d *Data) error {
		i := d.Interviews[interview.ID]
		now := time.Now().UTC()
		i.Plan.ConfirmedAt = &now
		i.Status = "COMPLETED"
		i.Stage = "WRAP_UP"
		i.Version++
		for n, slot := range i.Plan.Slots {
			qid := id("question")
			i.Questions = append(i.Questions, Question{ID: qid, GroupID: slot.ID, Text: "测试问题", Kind: "MAIN", Stage: slot.Stage, Answered: true, EvidenceIDs: []string{resume.ID}, CreatedAt: now})
			i.Turns = append(i.Turns, Turn{ID: id("turn"), QuestionID: qid, GroupID: slot.ID, Intent: "ANSWER", Text: "用户原始回答 " + strings.Repeat("实", n+1), CreatedAt: now})
		}
		interview = *i
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return alice, &interview, resume.ID
}

func assessmentInput(t *testing.T, s *Server, c *http.Cookie, i *Interview) map[string]any {
	t.Helper()
	response := call(t, s, "GET", "/api/v1/internal/interviews/"+i.ID+"/assessment-context", nil, c, true)
	mustStatus(t, response, 200)
	context := value[map[string]any](t, response)
	groups := []assessmentmodule.GroupEvaluation{}
	for _, slot := range i.Plan.Slots {
		evidence := ""
		for _, turn := range i.Turns {
			if turn.GroupID == slot.ID {
				evidence = turn.ID
				break
			}
		}
		names := []string{"technicalCorrectness", "completeness", "application", "expression"}
		kind := "TECHNICAL_REFERENCE"
		if slot.Stage == "EXPERIENCE" {
			names = []string{"design", "tradeoffs", "responsibility", "validation"}
			kind = "ANSWER_STRUCTURE"
		}
		dimensions := map[string]assessmentmodule.Rating{}
		for _, name := range names {
			level := 3
			dimensions[name] = assessmentmodule.Rating{Level: &level, EvidenceIDs: []string{evidence}, Rationale: "显式测试评价，非真实模型结论"}
		}
		groups = append(groups, assessmentmodule.GroupEvaluation{GroupID: slot.ID, Dimensions: dimensions, Reference: "source-sensitive-reference", ReferenceKind: kind, ReferenceConditions: "仅显式测试输入", Suggestions: []string{"补充一次事务回滚测试"}})
	}
	return map[string]any{"requestId": id("assessment-request"), "expectedVersion": i.Version, "evidenceHash": context["evidenceHash"], "planHash": i.Plan.Hash, "metadata": assessmentmodule.Metadata{Model: "explicit-structured-test-fixture", PromptVersion: "fixture-v1", RubricVersion: i.RubricVersion, ParameterHash: strings.Repeat("a", 64)}, "groups": groups}
}

func exerciseAssessmentLifecycle(t *testing.T, s *Server) {
	t.Helper()
	alice, i, resumeID := assessmentFixture(t, s)
	bob := account(t, s, id("assessmentbob")+"@example.test")
	path := "/api/v1/interviews/" + i.ID + "/report"
	pendingResponse := call(t, s, "POST", path, map[string]any{}, alice, false)
	mustStatus(t, pendingResponse, 200)
	pending := value[Report](t, pendingResponse)
	if pending.TotalScore != nil || pending.Status != "PENDING_EVIDENCE" {
		t.Fatal("missing model produced score")
	}
	input := assessmentInput(t, s, alice, i)
	internal := "/api/v1/internal/interviews/" + i.ID + "/assessments"
	mustStatus(t, call(t, s, "POST", internal, input, alice, false), 403)
	mustStatus(t, call(t, s, "POST", internal, input, bob, true), 404)
	created := call(t, s, "POST", internal, input, alice, true)
	mustStatus(t, created, 201)
	record := value[assessmentmodule.Record](t, created)
	mustStatus(t, call(t, s, "POST", internal, input, alice, true), 200)
	input["planHash"] = "other-version"
	mustStatus(t, call(t, s, "POST", internal, input, alice, true), 409)
	readyResponse := call(t, s, "POST", path, map[string]any{}, alice, false)
	mustStatus(t, readyResponse, 200)
	report := value[Report](t, readyResponse)
	if report.Version != pending.Version+1 || report.TotalScore == nil || *report.TotalScore != 75 || report.Status != "READY" || report.AssessmentID != record.ID || len(report.Suggestions) == 0 {
		t.Fatalf("wrong report %+v", report)
	}
	old := call(t, s, "GET", "/api/v1/reports/"+pending.ID, nil, alice, false)
	mustStatus(t, old, 200)
	if value[Report](t, old).TotalScore != nil {
		t.Fatal("new evaluation overwrote archived revision")
	}
	suggestionPath := "/api/v1/reports/" + report.ID + "/suggestions/" + report.Suggestions[0].ID
	accepted := call(t, s, "POST", suggestionPath, map[string]any{"action": "ACCEPT", "text": "用户确认后的事务回滚练习"}, alice, false)
	mustStatus(t, accepted, 201)
	decision := value[assessmentmodule.Decision](t, accepted)
	mustStatus(t, call(t, s, "POST", suggestionPath, map[string]any{"action": "ACCEPT", "text": "用户确认后的事务回滚练习"}, alice, false), 200)
	mustStatus(t, call(t, s, "POST", suggestionPath, map[string]any{"action": "IGNORE"}, alice, false), 409)
	mustStatus(t, call(t, s, "GET", "/api/v1/reports/"+report.ID, nil, bob, false), 404)
	view := value[Report](t, call(t, s, "GET", "/api/v1/reports/"+report.ID, nil, alice, false))
	if view.Suggestions[0].Status != "ACCEPTED" || view.Suggestions[0].TaskID != decision.TaskID {
		t.Fatal("confirmed task decision not reflected")
	}
	mustStatus(t, call(t, s, "DELETE", "/api/v1/resumes/"+resumeID, nil, alice, false), 200)
	redactedResponse := call(t, s, "GET", "/api/v1/reports/"+report.ID, nil, alice, false)
	mustStatus(t, redactedResponse, 200)
	redacted := value[Report](t, redactedResponse)
	if !redacted.SourceRedacted || redacted.TotalScore != nil || len(redacted.Suggestions) != 0 || strings.Contains(redactedResponse.Body.String(), "source-sensitive-reference") {
		t.Fatal("deleted source leaked in archived derived report")
	}
	if len(redacted.Archives) == 0 || !strings.Contains(redacted.Archives[0].Answers[0].Text, "用户原始回答") {
		t.Fatal("source delete destroyed user answer")
	}
	if err := s.db.View(func(d Data) error {
		stored, _ := json.Marshal(d.Assessments[record.ID])
		if strings.Contains(string(stored), "source-sensitive-reference") {
			t.Fatal("stored model-derived assessment not cleared")
		}
		task := d.Tasks[decision.TaskID]
		if task == nil || !task.SourceUnavailable || task.SourceReportID != report.ID {
			t.Fatal("derived task source not invalidated")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestAssessmentVersionedReportConfirmationAndSourceRedaction(t *testing.T) {
	s, _ := testServer(t)
	exerciseAssessmentLifecycle(t, s)
}
func TestMySQLAssessmentVersionedReportConfirmationAndSourceRedaction(t *testing.T) {
	s, _ := mysqlTestServers(t)
	exerciseAssessmentLifecycle(t, s)
}
