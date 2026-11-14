package app

import (
	"strings"
	"testing"
)

func TestJobAnalysisRequiresExactSourceAndDoesNotConfirmRequirements(t *testing.T) {
	s, _ := testServer(t)
	c := account(t, s, "job-agent@example.test")
	w := call(t, s, "POST", "/api/v1/jobs", map[string]any{"title": "后端", "jd": "熟悉MySQL事务与并发控制。"}, c, false)
	mustStatus(t, w, 200)
	j := value[Job](t, w)
	base := "/api/v1/internal/jobs/" + j.ID
	mustStatus(t, call(t, s, "GET", base+"/analysis-context", nil, c, false), 403)
	body := map[string]any{"requestId": "job-analysis-001", "expectedStateVersion": j.StateVersion, "inputHash": digest(j.JD), "model": "explicit-fixture", "promptVersion": "job-requirements-v1", "parameterHash": strings.Repeat("a", 64), "requirements": []JobRequirement{{Text: "MySQL事务", Quote: "不存在的原文", Category: "SKILL"}}}
	mustStatus(t, call(t, s, "POST", base+"/analysis", body, c, true), 400)
	body["requirements"] = []JobRequirement{{Text: "MySQL事务", Quote: j.JD, Category: "SKILL"}}
	mustStatus(t, call(t, s, "POST", base+"/analysis", body, c, true), 200)
	mustStatus(t, call(t, s, "POST", base+"/analysis", body, c, true), 200)
	current := value[Job](t, call(t, s, "GET", "/api/v1/jobs/"+j.ID, nil, c, false))
	if current.Analysis == nil || len(current.Analysis.Requirements) != 1 || current.RequirementsConfirmed || len(current.Requirements) != 0 || current.JD != j.JD {
		t.Fatal("proposal altered original JD or bypassed confirmation")
	}
	body["requirements"] = []JobRequirement{{Text: "不同结果", Quote: j.JD, Category: "SKILL"}}
	mustStatus(t, call(t, s, "POST", base+"/analysis", body, c, true), 409)
	body["requestId"] = "job-analysis-002"
	body["inputHash"] = "outdated"
	mustStatus(t, call(t, s, "POST", base+"/analysis", body, c, true), 409)
}
