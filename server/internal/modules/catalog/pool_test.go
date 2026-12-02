package catalog

import (
	"encoding/json"
	"testing"
)

func TestDefaultPoolValidatesAndRejectsUnregisteredExecutionFields(t *testing.T) {
	body, err := json.Marshal(Defaults()[ProblemKind])
	if err != nil {
		t.Fatal(err)
	}
	checks, err := Validate(ProblemKind, body)
	if err != nil || len(checks) < 2 {
		t.Fatalf("default pool invalid: %v", err)
	}
	if _, err = Validate(ProblemKind, json.RawMessage(`{"problems":[{"problemId":"original-missing-integer","protocolVersion":"problem-v1","title":"x","rightsHolder":"x","licenseEvidence":"x","topics":["数组"],"difficulty":"BASIC","driver":"attacker"}]}`)); err == nil {
		t.Fatal("administrator-supplied driver accepted")
	}
	if _, err = Validate(ProblemKind, json.RawMessage(`{"problems":[{"problemId":"fake","protocolVersion":"fake-v1","title":"fake","rightsHolder":"x","licenseEvidence":"x","topics":["数组"],"difficulty":"BASIC"}]}`)); err == nil {
		t.Fatal("unregistered problem accepted")
	}
	if _, err = Validate(ProblemKind, json.RawMessage(`{"problemId":"original-missing-integer","protocolVersion":"problem-v1","title":"legacy","rightsHolder":"x","licenseEvidence":"x"}`)); err != nil {
		t.Fatalf("legacy single problem payload no longer supported: %v", err)
	}
}

func TestSelectProblemDeterministicFiltersAndFallbacks(t *testing.T) {
	problems, err := DecodeProblems(mustJSON(t, Defaults()[ProblemKind]))
	if err != nil {
		t.Fatal(err)
	}
	selected, err := SelectProblem(problems, "interview-fixed", []string{"哈希表"}, "STANDARD", nil)
	if err != nil || selected.Problem.ProblemID != "original-longest-consecutive" || selected.Fallback != "" {
		t.Fatalf("exact selection=%+v err=%v", selected, err)
	}
	again, _ := SelectProblem(problems, "interview-fixed", []string{"哈希表"}, "STANDARD", nil)
	if again.Problem.ProblemID != selected.Problem.ProblemID {
		t.Fatal("selection was not stable")
	}
	selected, err = SelectProblem(problems, "interview-topic-relaxed", []string{"不存在的主题"}, "STANDARD", nil)
	if err != nil || selected.Fallback != SelectionTopicRelaxed || selected.Problem.ProblemID != "original-longest-consecutive" {
		t.Fatalf("topic relaxation=%+v err=%v", selected, err)
	}
	selected, err = SelectProblem(problems, "interview-recent", []string{"数组"}, "BASIC", []string{"original-missing-integer"})
	if err != nil || selected.Fallback != SelectionRecentReused || selected.Problem.ProblemID != "original-missing-integer" {
		t.Fatalf("recent relaxation=%+v err=%v", selected, err)
	}
	selected, err = SelectProblem(problems, "interview-both", []string{"no match"}, "BASIC", []string{"original-missing-integer"})
	if err != nil || selected.Fallback != SelectionTopicAndRecentRelaxed {
		t.Fatalf("combined relaxation=%+v err=%v", selected, err)
	}
	if _, err = SelectProblem(problems, "interview-no-level", nil, "IMPOSSIBLE", nil); err == nil {
		t.Fatal("missing difficulty candidate did not fail")
	}
}

func mustJSON(t *testing.T, value any) []byte {
	t.Helper()
	body, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return body
}
