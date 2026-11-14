package app

import (
	"context"
	"sync"
	"testing"
	"time"
)

func TestFormalClarificationPreservesIndependentAnswerAndRejectsLateWrites(t *testing.T) {
	s, _ := testServer(t)
	runFormalClarification(t, s, s)
}

func TestMySQLFormalClarificationVersionAndStateAcrossInstances(t *testing.T) {
	s, other := mysqlTestServers(t)
	runFormalClarification(t, s, other)
}

func runFormalClarification(t *testing.T, s, other *Server) {
	t.Helper()
	c := account(t, s, id("formal_clarification")+"@example.test")
	if s.Pool() != nil {
		uid := value[struct {
			User User `json:"user"`
		}](t, call(t, s, "GET", "/api/v1/me", nil, c, false)).User.ID
		if uid == "" {
			t.Fatal("fixture cleanup requires authenticated user ID")
		}
		t.Cleanup(func() {
			ctx, stop := context.WithTimeout(context.Background(), 10*time.Second)
			defer stop()
			for _, q := range []string{`DELETE FROM interview_generation_runs WHERE owner_id=?`, `DELETE FROM interview_sessions WHERE owner_id=?`, `DELETE FROM account_sessions WHERE user_id=?`, `DELETE FROM account_users WHERE id=?`} {
				if _, err := s.Pool().ExecContext(ctx, q, uid); err != nil {
					t.Error(err)
				}
			}
		})
	}
	i := interview(t, s, c, false)
	base := "/api/v1/interviews/" + i.ID
	internal := "/api/v1/internal/interviews/" + i.ID
	w := call(t, s, "POST", base+"/start", map[string]any{"requestId": "clarify-start-001", "expectedVersion": i.Version}, c, false)
	mustStatus(t, w, 200)
	run := value[runResponse](t, w)
	mustStatus(t, call(t, s, "POST", base+"/runs/"+run.Run.ID+"/result", map[string]any{"question": "请说明幂等事务的含义。", "stage": "FOUNDATION", "kind": "MAIN"}, c, true), 200)
	current := value[Interview](t, call(t, s, "GET", base, nil, c, false))
	q := current.Questions[0]
	w = call(t, s, "GET", internal+"/assistance-context?kind=CLARIFY", nil, c, true)
	mustStatus(t, w, 200)
	context := value[map[string]any](t, w)
	if _, exists := context["resume"]; exists {
		t.Fatal("clarification exposed source")
	}
	ci := context["interview"].(map[string]any)
	if _, exists := ci["turns"]; exists {
		t.Fatal("clarification exposed original answers")
	}
	body := func(rid string) map[string]any {
		return map[string]any{"requestId": rid, "expectedVersion": current.Version, "questionId": q.ID, "kind": "CLARIFY", "text": "本题中的含义是指术语本身；未给出额外的业务约束。", "evidenceIds": []string{q.ID}, "model": "explicit-contract-fixture", "promptVersion": "question-clarification-v1"}
	}
	for _, kind := range []string{"HINT", "REFERENCE", "FEEDBACK"} {
		b := body("clarify-denied-" + kind)
		b["kind"] = kind
		b["promptVersion"] = "training-assistance-v1"
		mustStatus(t, call(t, s, "POST", internal+"/assistance", b, c, true), 403)
	}
	b := body("clarify-bad-citation")
	b["evidenceIds"] = []string{"unrelated-answer"}
	mustStatus(t, call(t, s, "POST", internal+"/assistance", b, c, true), 400)
	// Two responses generated at the same aggregate version cannot both commit.
	var wg sync.WaitGroup
	codes := make(chan int, 2)
	for index, rid := range []string{"clarify-race-0001", "clarify-race-0002"} {
		wg.Add(1)
		target := s
		if index == 1 {
			target = other
		}
		go func(target *Server, rid string) {
			defer wg.Done()
			codes <- call(t, target, "POST", internal+"/assistance", body(rid), c, true).Code
		}(target, rid)
	}
	wg.Wait()
	close(codes)
	counts := map[int]int{}
	for code := range codes {
		counts[code]++
	}
	if counts[200] != 1 || counts[409] != 1 {
		t.Fatalf("concurrent clarification statuses: %v", counts)
	}
	after := value[Interview](t, call(t, s, "GET", base, nil, c, false))
	if after.Version != current.Version+1 || after.Assisted || len(after.Turns) != 0 || after.Questions[0].Answered || after.Stage != current.Stage || len(after.Questions) != 1 {
		t.Fatal("clarification changed formal performance or flow")
	}
	saved := after.Assistance[0]
	b = body(saved.RequestID)
	mustStatus(t, call(t, s, "POST", internal+"/assistance", b, c, true), 200)
	b["evidenceIds"] = []string{}
	mustStatus(t, call(t, s, "POST", internal+"/assistance", b, c, true), 409)
	current = after
	mustStatus(t, call(t, s, "POST", base+"/control", map[string]any{"action": "PAUSE", "expectedVersion": current.Version}, c, false), 200)
	mustStatus(t, call(t, s, "POST", internal+"/assistance", body("clarify-after-pause"), c, true), 409)
}

func TestTrainingAssistanceCannotEnterFormalAndDoesNotAnswerQuestion(t *testing.T) {
	s, _ := testServer(t)
	c := account(t, s, "training-assistance@example.test")
	i := interview(t, s, c, false)
	base := "/api/v1/interviews/" + i.ID
	w := call(t, s, "POST", base+"/start", map[string]any{"requestId": "assistance-start-001", "expectedVersion": i.Version}, c, false)
	mustStatus(t, w, 200)
	start := value[runResponse](t, w)
	w = call(t, s, "POST", base+"/runs/"+start.Run.ID+"/result", map[string]any{"question": "幂等事务边界如何设计？", "stage": "FOUNDATION", "kind": "MAIN"}, c, true)
	mustStatus(t, w, 200)
	current := value[Interview](t, call(t, s, "GET", base, nil, c, false))
	mustStatus(t, call(t, s, "GET", "/api/v1/internal/interviews/"+i.ID+"/assistance-context", nil, c, true), 403)
	w = call(t, s, "POST", base+"/control", map[string]any{"action": "SWITCH_TO_TRAINING", "expectedVersion": current.Version}, c, false)
	mustStatus(t, w, 200)
	current = value[Interview](t, w)
	body := map[string]any{"requestId": "training-hint-001", "expectedVersion": current.Version, "questionId": current.Questions[0].ID, "kind": "HINT", "text": "先定义请求唯一键，再说明事务失败的可观察结果。", "evidenceIds": []string{}, "model": "explicit-contract-fixture", "promptVersion": "training-assistance-v1"}
	mustStatus(t, call(t, s, "POST", "/api/v1/internal/interviews/"+i.ID+"/assistance", body, c, false), 403)
	w = call(t, s, "POST", "/api/v1/internal/interviews/"+i.ID+"/assistance", body, c, true)
	mustStatus(t, w, 200)
	w = call(t, s, "POST", "/api/v1/internal/interviews/"+i.ID+"/assistance", body, c, true)
	mustStatus(t, w, 200)
	current = value[Interview](t, call(t, s, "GET", base, nil, c, false))
	if len(current.Assistance) != 1 || len(current.Turns) != 0 || current.Questions[0].Answered || !current.Assisted {
		t.Fatal("assistance changed original answer or lost mode provenance")
	}
}
