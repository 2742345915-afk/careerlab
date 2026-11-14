package app

import (
	"encoding/json"
	"strings"
	"testing"

	"careerlab/server/internal/modules/catalog"
)

func TestQuestionContextAndCommitRejectUnconfirmedClaims(t *testing.T) {
	s, _ := testServer(t)
	c := account(t, s, "confirmed-evidence@example.test")
	w := call(t, s, "POST", "/api/v1/resumes", map[string]any{"name": "资料", "text": "用户确认经历", "consent": true}, c, false)
	mustStatus(t, w, 200)
	r := value[Resume](t, w)
	mustStatus(t, call(t, s, "POST", "/api/v1/resumes/"+r.ID+"/confirm", map[string]any{"claims": []map[string]string{{"text": "用户确认经历", "anchor": "段落1"}}}, c, false), 200)
	w = call(t, s, "POST", "/api/v1/interviews", map[string]any{"resumeVersionId": r.ID, "questionCount": 3, "consent": true}, c, false)
	mustStatus(t, w, 200)
	i := value[Interview](t, w)
	if err := s.db.Update(func(d *Data) error {
		d.Resumes[r.ID].Claims = []Claim{{ID: "confirmed-claim", Text: "用户确认经历", Confirmed: true}, {ID: "unconfirmed-claim", Text: "尚未确认经历", Confirmed: false}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	confirmInterview(t, s, c, &i)
	w = call(t, s, "POST", "/api/v1/interviews/"+i.ID+"/start", map[string]any{"requestId": "privacy-context-request", "expectedVersion": i.Version}, c, false)
	mustStatus(t, w, 200)
	started := value[runResponse](t, w)
	w = call(t, s, "GET", "/api/v1/internal/interviews/"+i.ID+"/context", nil, c, true)
	mustStatus(t, w, 200)
	context := value[struct {
		AllowedEvidenceIDs []string `json:"allowedEvidenceIds"`
	}](t, w)
	allowed := strings.Join(context.AllowedEvidenceIDs, ",")
	if strings.Contains(allowed, "unconfirmed-claim") || !strings.Contains(allowed, "confirmed-claim") {
		t.Fatalf("unexpected allowed evidence %v", context.AllowedEvidenceIDs)
	}
	result := map[string]any{"question": "说明事务边界", "stage": "FOUNDATION", "kind": "MAIN", "evidenceIds": []string{"unconfirmed-claim"}}
	w = call(t, s, "POST", "/api/v1/interviews/"+i.ID+"/runs/"+started.Run.ID+"/result", result, c, true)
	mustStatus(t, w, 400)
	if !strings.Contains(w.Body.String(), "INVALID_EVIDENCE") {
		t.Fatal(w.Body.String())
	}
	result["evidenceIds"] = []string{"confirmed-claim"}
	mustStatus(t, call(t, s, "POST", "/api/v1/interviews/"+i.ID+"/runs/"+started.Run.ID+"/result", result, c, true), 200)
}

func TestMySQLPublishedProblemDoesNotExposeEditorialNotes(t *testing.T) {
	s, _ := mysqlTestServers(t)
	c := account(t, s, id("problem-privacy")+"@integration.test")
	versionID := id("cfg")
	config := catalog.Problem{ProblemID: catalog.OriginalProblem, ProtocolVersion: catalog.OriginalProtocol, Title: "公开题面标题", EditorialNotes: "DO_NOT_EXPOSE_REFERENCE_SOLUTION", RightsHolder: "测试原创", LicenseEvidence: "本地测试fixture"}
	payload, err := json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.Pool().Exec(`INSERT INTO catalog_versions(id,kind,name,state,payload,content_hash,validation,created_by) VALUES(?,'PROBLEM',?,'PUBLISHED',?,?,'[]',?)`, versionID, "隐私测试", payload, digest(string(payload)), "privacy-fixture")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = s.Pool().Exec(`DELETE FROM catalog_versions WHERE id=?`, versionID) })
	w := call(t, s, "GET", "/api/v1/problems/"+catalog.OriginalProblem+"?version="+versionID, nil, c, false)
	mustStatus(t, w, 200)
	problem := value[map[string]any](t, w)
	if problem["title"] != config.Title || problem["version"] != versionID {
		t.Fatal("did not load selected published problem version")
	}
	if _, exists := problem["editorialNotes"]; exists || strings.Contains(w.Body.String(), config.EditorialNotes) {
		t.Fatal("public problem disclosed editorial notes")
	}
}
