package app

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func testServer(t *testing.T) (*Server, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := New(Config{DataPath: path, ServiceToken: "test-service-token", AllowedOrigins: []string{"http://localhost:3001"}})
	if err != nil {
		t.Fatal(err)
	}
	return s, path
}
func call(t *testing.T, s *Server, method, path string, body any, c *http.Cookie, internal bool) *httptest.ResponseRecorder {
	t.Helper()
	var data []byte
	var err error
	if body != nil {
		data, err = json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
	}
	r := httptest.NewRequest(method, path, bytes.NewReader(data))
	r.Header.Set("Content-Type", "application/json")
	if c != nil {
		r.AddCookie(c)
	}
	if internal {
		r.Header.Set("X-Service-Token", "test-service-token")
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	return w
}
func mustStatus(t *testing.T, w *httptest.ResponseRecorder, want int) {
	t.Helper()
	if w.Code != want {
		t.Fatalf("status %d want %d: %s", w.Code, want, w.Body.String())
	}
}

func TestRegistrationInviteIsRequiredWhenConfigured(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := New(Config{DataPath: path, ServiceToken: "test-service-token", RegistrationInviteCode: "trial-2026", AllowedOrigins: []string{"http://localhost:3001"}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	options := call(t, s, "GET", "/api/v1/auth/options", nil, nil, false)
	mustStatus(t, options, 200)
	var caps map[string]bool
	if err := json.Unmarshal(options.Body.Bytes(), &caps); err != nil {
		t.Fatal(err)
	}
	if !caps["registrationInviteRequired"] {
		t.Fatal("invite capability should be advertised")
	}
	missing := call(t, s, "POST", "/api/v1/auth/register", map[string]any{"email": "invite-missing@example.test", "password": "correct-horse-battery-123", "name": "试用"}, nil, false)
	mustStatus(t, missing, 403)
	wrong := call(t, s, "POST", "/api/v1/auth/register", map[string]any{"email": "invite-wrong@example.test", "password": "correct-horse-battery-123", "name": "试用", "inviteCode": "wrong"}, nil, false)
	mustStatus(t, wrong, 403)
	valid := call(t, s, "POST", "/api/v1/auth/register", map[string]any{"email": "invite-valid@example.test", "password": "correct-horse-battery-123", "name": "试用", "inviteCode": "trial-2026"}, nil, false)
	mustStatus(t, valid, 201)
}

func TestRegistrationInviteRotationAcceptsConfiguredSet(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := New(Config{DataPath: path, ServiceToken: "test-service-token", RegistrationInviteCodes: []string{"old-trial", "current-trial"}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, code := range []string{"old-trial", "current-trial"} {
		w := call(t, s, "POST", "/api/v1/auth/register", map[string]any{"email": code + "@example.test", "password": "correct-horse-battery-123", "name": "轮换试用", "inviteCode": code}, nil, false)
		mustStatus(t, w, 201)
	}
}
func value[T any](t *testing.T, w *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	return v
}
func account(t *testing.T, s *Server, email string) *http.Cookie {
	t.Helper()
	w := call(t, s, "POST", "/api/v1/auth/register", map[string]any{"email": email, "password": "correct-horse-battery-123", "name": "开发测试"}, nil, false)
	mustStatus(t, w, 201)
	for _, c := range w.Result().Cookies() {
		if c.Name == "careerlab_session" {
			if !c.HttpOnly || c.SameSite != http.SameSiteLaxMode {
				t.Fatal("session cookie missing protection")
			}
			return c
		}
	}
	t.Fatal("session cookie missing")
	return nil
}
func interview(t *testing.T, s *Server, c *http.Cookie, coding bool) *Interview {
	t.Helper()
	w := call(t, s, "POST", "/api/v1/interviews", map[string]any{"codingEnabled": coding, "consent": true, "questionCount": 3}, c, false)
	mustStatus(t, w, 200)
	i := value[Interview](t, w)
	confirmInterview(t, s, c, &i)
	return &i
}
func confirmInterview(t *testing.T, s *Server, c *http.Cookie, i *Interview) {
	t.Helper()
	w := call(t, s, "POST", "/api/v1/interviews/"+i.ID+"/plan/confirm", map[string]any{"expectedVersion": i.Version, "planHash": i.Plan.Hash}, c, false)
	mustStatus(t, w, 200)
	*i = value[Interview](t, w)
}

func TestPaginatedInterviewListUsesStableBoundedCursor(t *testing.T) {
	s, _ := testServer(t)
	defer s.Close()
	c := account(t, s, "pagination-"+id("user")+"@example.test")
	for n := 0; n < 3; n++ {
		interview(t, s, c, false)
	}
	first := call(t, s, "GET", "/api/v1/interviews?limit=2", nil, c, false)
	mustStatus(t, first, 200)
	var page struct {
		Items      []*Interview `json:"items"`
		NextCursor string       `json:"nextCursor"`
	}
	page = value[struct {
		Items      []*Interview `json:"items"`
		NextCursor string       `json:"nextCursor"`
	}](t, first)
	if len(page.Items) != 2 || page.NextCursor == "" {
		t.Fatalf("expected bounded first page with cursor: %+v", page)
	}
	second := call(t, s, "GET", "/api/v1/interviews?limit=2&cursor="+page.NextCursor, nil, c, false)
	mustStatus(t, second, 200)
	secondPage := value[struct {
		Items      []*Interview `json:"items"`
		NextCursor string       `json:"nextCursor"`
	}](t, second)
	if len(secondPage.Items) != 1 || secondPage.NextCursor != "" || secondPage.Items[0].ID == page.Items[0].ID || secondPage.Items[0].ID == page.Items[1].ID {
		t.Fatalf("unexpected second page: %+v", secondPage)
	}
	legacy := call(t, s, "GET", "/api/v1/interviews", nil, c, false)
	mustStatus(t, legacy, 200)
	var all struct {
		Items []*Interview `json:"items"`
	}
	all = value[struct {
		Items []*Interview `json:"items"`
	}](t, legacy)
	if len(all.Items) != 3 {
		t.Fatalf("legacy list shape changed: %d", len(all.Items))
	}
	bad := call(t, s, "GET", "/api/v1/interviews?limit=0", nil, c, false)
	mustStatus(t, bad, 400)
}

func TestPaginatedReportListPreservesVisibilityAndCursor(t *testing.T) {
	s, _ := testServer(t)
	defer s.Close()
	c := account(t, s, "report-pagination-"+id("user")+"@example.test")
	i := interview(t, s, c, false)
	if err := s.db.Update(func(d *Data) error {
		for n := 0; n < 3; n++ {
			reportID := id("report")
			d.Reports[reportID] = &Report{ID: reportID, OwnerID: i.OwnerID, InterviewID: i.ID, CreatedAt: time.Now().UTC().Add(time.Duration(n) * time.Second)}
		}
		deletedID := id("deleted-report")
		d.Reports[deletedID] = &Report{ID: deletedID, OwnerID: i.OwnerID, InterviewID: "deleted-interview", CreatedAt: time.Now().UTC().Add(time.Hour)}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	first := call(t, s, "GET", "/api/v1/reports?limit=2", nil, c, false)
	mustStatus(t, first, 200)
	page := value[struct {
		Items      []*Report `json:"items"`
		NextCursor string    `json:"nextCursor"`
	}](t, first)
	if len(page.Items) != 2 || page.NextCursor == "" {
		t.Fatalf("expected a bounded report page: %+v", page)
	}
	second := call(t, s, "GET", "/api/v1/reports?limit=2&cursor="+page.NextCursor, nil, c, false)
	mustStatus(t, second, 200)
	last := value[struct {
		Items      []*Report `json:"items"`
		NextCursor string    `json:"nextCursor"`
	}](t, second)
	if len(last.Items) != 1 || last.NextCursor != "" || last.Items[0].ID == page.Items[0].ID || last.Items[0].ID == page.Items[1].ID {
		t.Fatalf("unexpected report cursor page: %+v", last)
	}
}

func TestPaginatedResourceListsUseStableBoundedCursors(t *testing.T) {
	s, _ := testServer(t)
	defer s.Close()
	c := account(t, s, "resource-pagination-"+id("user")+"@example.test")
	for n := 0; n < 3; n++ {
		mustStatus(t, call(t, s, "POST", "/api/v1/resumes", map[string]any{"name": "资料" + id("resume"), "text": "正文", "consent": true}, c, false), 200)
		mustStatus(t, call(t, s, "POST", "/api/v1/jobs", map[string]any{"title": "岗位" + id("job"), "jd": "JD正文"}, c, false), 200)
		mustStatus(t, call(t, s, "POST", "/api/v1/tasks", map[string]any{"text": "待办" + id("task")}, c, false), 201)
	}
	for _, path := range []string{"/api/v1/resumes", "/api/v1/jobs", "/api/v1/tasks"} {
		first := value[struct {
			Items      []map[string]any `json:"items"`
			NextCursor string           `json:"nextCursor"`
		}](t, call(t, s, "GET", path+"?limit=2", nil, c, false))
		if len(first.Items) != 2 || first.NextCursor == "" {
			t.Fatalf("%s did not return bounded first page: %+v", path, first)
		}
		second := value[struct {
			Items      []map[string]any `json:"items"`
			NextCursor string           `json:"nextCursor"`
		}](t, call(t, s, "GET", path+"?limit=2&cursor="+first.NextCursor, nil, c, false))
		if len(second.Items) != 1 || second.NextCursor != "" {
			t.Fatalf("%s returned unexpected second page: %+v", path, second)
		}
		legacy := value[struct {
			Items []map[string]any `json:"items"`
		}](t, call(t, s, "GET", path, nil, c, false))
		if len(legacy.Items) != 3 {
			t.Fatalf("%s legacy list shape changed: %d", path, len(legacy.Items))
		}
	}
}

func TestStartRequiresExplicitFrozenPlanConfirmation(t *testing.T) {
	s, _ := testServer(t)
	c := account(t, s, "plan-confirm@example.test")
	w := call(t, s, "POST", "/api/v1/interviews", map[string]any{"consent": true, "questionCount": 3}, c, false)
	mustStatus(t, w, 200)
	i := value[Interview](t, w)
	w = call(t, s, "POST", "/api/v1/interviews/"+i.ID+"/start", map[string]any{"requestId": "plan-unconfirmed-start", "expectedVersion": i.Version}, c, false)
	mustStatus(t, w, 409)
	if !strings.Contains(w.Body.String(), "PLAN_CONFIRMATION_REQUIRED") {
		t.Fatal("unconfirmed plan rejected without explicit reason")
	}
	confirmInterview(t, s, c, &i)
	w = call(t, s, "POST", "/api/v1/interviews/"+i.ID+"/start", map[string]any{"requestId": "plan-confirmed-start", "expectedVersion": i.Version}, c, false)
	mustStatus(t, w, 200)
}

func TestAccountPersistenceOwnershipAndLogout(t *testing.T) {
	s, path := testServer(t)
	alice := account(t, s, "alice@example.test")
	bob := account(t, s, "bob@example.test")
	i := interview(t, s, alice, false)
	mustStatus(t, call(t, s, "GET", "/api/v1/interviews/"+i.ID, nil, bob, false), 404)
	mustStatus(t, call(t, s, "GET", "/api/v1/interviews/"+i.ID, nil, nil, false), 401)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte(alice.Value)) || bytes.Contains(data, []byte("correct-horse-battery-123")) {
		t.Fatal("raw credentials persisted")
	}
	reopened, err := New(s.cfg)
	if err != nil {
		t.Fatal(err)
	}
	mustStatus(t, call(t, reopened, "GET", "/api/v1/me", nil, alice, false), 200)
	mustStatus(t, call(t, reopened, "POST", "/api/v1/auth/logout", map[string]any{}, alice, false), 200)
	mustStatus(t, call(t, reopened, "GET", "/api/v1/me", nil, alice, false), 401)
	w := call(t, reopened, "POST", "/api/v1/auth/login", map[string]any{"email": "ALICE@example.test", "password": "correct-horse-battery-123"}, nil, false)
	mustStatus(t, w, 200)
	request := httptest.NewRequest("POST", "/api/v1/jobs", strings.NewReader(`{"title":"跨站请求"}`))
	request.Header.Set("Origin", "https://unapproved.example")
	request.AddCookie(bob)
	response := httptest.NewRecorder()
	s.ServeHTTP(response, request)
	mustStatus(t, response, 403)
}

func TestRunIdempotencyConcurrentClaimAndCancellation(t *testing.T) {
	s, _ := testServer(t)
	c := account(t, s, "run@example.test")
	i := interview(t, s, c, false)
	body := map[string]any{"requestId": "request-start-001", "expectedVersion": i.Version}
	first := call(t, s, "POST", "/api/v1/interviews/"+i.ID+"/start", body, c, false)
	mustStatus(t, first, 200)
	started := value[runResponse](t, first)
	var wg sync.WaitGroup
	responses := make(chan *httptest.ResponseRecorder, 8)
	for n := 0; n < 8; n++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			responses <- call(t, s, "POST", "/api/v1/interviews/"+i.ID+"/start", body, c, false)
		}()
	}
	wg.Wait()
	close(responses)
	for response := range responses {
		mustStatus(t, response, 200)
		result := value[runResponse](t, response)
		if result.Run.ID != started.Run.ID || !result.Replayed {
			t.Fatal("duplicate request created another run")
		}
	}
	other := interview(t, s, c, false)
	mustStatus(t, call(t, s, "POST", "/api/v1/interviews/"+other.ID+"/start", map[string]any{"requestId": "request-start-002", "expectedVersion": other.Version}, c, false), 409)
	base := "/api/v1/interviews/" + i.ID
	resultBody := map[string]any{"question": "请解释幂等边界", "stage": "FOUNDATION", "kind": "MAIN", "evidenceIds": []string{}}
	mustStatus(t, call(t, s, "POST", base+"/runs/"+started.Run.ID+"/result", resultBody, c, false), 403)
	mustStatus(t, call(t, s, "POST", base+"/control", map[string]any{"action": "CANCEL", "requestId": "request-start-001"}, c, false), 200)
	mustStatus(t, call(t, s, "POST", base+"/runs/"+started.Run.ID+"/result", resultBody, c, true), 409)
	stored := value[Interview](t, call(t, s, "GET", base, nil, c, false))
	if len(stored.Questions) != 0 || stored.Runs[started.Run.ID].Status != "CANCELLED" {
		t.Fatal("cancelled result was committed")
	}
}

func TestCommittedResultWinsLateCancelAndAnswerSavedOnce(t *testing.T) {
	s, _ := testServer(t)
	c := account(t, s, "turn@example.test")
	i := interview(t, s, c, false)
	base := "/api/v1/interviews/" + i.ID
	w := call(t, s, "POST", base+"/start", map[string]any{"requestId": "request-question-001", "expectedVersion": i.Version}, c, false)
	started := value[runResponse](t, w)
	w = call(t, s, "POST", base+"/runs/"+started.Run.ID+"/result", map[string]any{"question": "如何处理重复投递？", "stage": "FOUNDATION", "kind": "MAIN"}, c, true)
	mustStatus(t, w, 200)
	current := value[Interview](t, call(t, s, "GET", base, nil, c, false))
	before := current.Version
	mustStatus(t, call(t, s, "POST", base+"/control", map[string]any{"action": "CANCEL", "requestId": "request-question-001"}, c, false), 200)
	current = value[Interview](t, call(t, s, "GET", base, nil, c, false))
	if current.Version != before || current.Runs[started.Run.ID].Status != "SUCCEEDED" {
		t.Fatal("late cancellation changed successful run")
	}
	body := map[string]any{"requestId": "request-answer-001", "expectedVersion": current.Version, "intent": "ANSWER", "text": "使用事务内唯一约束保证幂等。"}
	w = call(t, s, "POST", base+"/turns", body, c, false)
	mustStatus(t, w, 200)
	answer := value[runResponse](t, w)
	mustStatus(t, call(t, s, "POST", base+"/turns", body, c, false), 200)
	body["text"] = "更换后的回答不得复用旧请求标识"
	mustStatus(t, call(t, s, "POST", base+"/turns", body, c, false), 409)
	mustStatus(t, call(t, s, "POST", base+"/start", map[string]any{"requestId": "request-answer-001", "expectedVersion": answer.Interview.Version}, c, false), 409)
	current = value[Interview](t, call(t, s, "GET", base, nil, c, false))
	if len(current.Turns) != 1 || len(current.Questions) != 1 || answer.Run == nil {
		t.Fatal("answer not committed once")
	}
	mustStatus(t, call(t, s, "POST", base+"/control", map[string]any{"action": "PAUSE", "expectedVersion": 1}, c, false), 409)
}

func TestSourceRevocationFreezesClaimsCancelsRunAndBlocksContext(t *testing.T) {
	s, _ := testServer(t)
	c := account(t, s, "source@example.test")
	w := call(t, s, "POST", "/api/v1/resumes", map[string]any{"name": "简历v1", "text": "我负责订单事务", "consent": true}, c, false)
	mustStatus(t, w, 200)
	resume := value[Resume](t, w)
	resumePath := "/api/v1/resumes/" + resume.ID
	mustStatus(t, call(t, s, "POST", resumePath+"/confirm", map[string]any{"claims": []map[string]any{{"text": "负责订单事务", "anchor": "段落1"}}}, c, false), 200)
	w = call(t, s, "POST", "/api/v1/interviews", map[string]any{"resumeVersionId": resume.ID, "consent": true}, c, false)
	mustStatus(t, w, 200)
	i := value[Interview](t, w)
	confirmInterview(t, s, c, &i)
	base := "/api/v1/interviews/" + i.ID
	mustStatus(t, call(t, s, "POST", resumePath+"/confirm", map[string]any{"claims": []map[string]any{{"text": "静默改写历史经历", "anchor": "段落1"}}}, c, false), 409)
	w = call(t, s, "POST", base+"/start", map[string]any{"requestId": "source-run-request-001", "expectedVersion": i.Version}, c, false)
	mustStatus(t, w, 200)
	run := value[runResponse](t, w).Run
	mustStatus(t, call(t, s, "POST", resumePath+"/consent", map[string]any{"consent": false}, c, false), 200)
	i = value[Interview](t, call(t, s, "GET", base, nil, c, false))
	if i.Runs[run.ID].Status != "CANCELLED" || i.Status != "PREP_FAILED" {
		t.Fatal("withdrawal left run active")
	}
	mustStatus(t, call(t, s, "GET", "/api/v1/internal/interviews/"+i.ID+"/context", nil, c, true), 403)
	mustStatus(t, call(t, s, "POST", base+"/runs/"+run.ID+"/result", map[string]any{"question": "来源授权已撤销", "stage": "FOUNDATION"}, c, true), 409)
	mustStatus(t, call(t, s, "POST", resumePath+"/consent", map[string]any{"consent": true}, c, false), 200)
	i = value[Interview](t, call(t, s, "GET", base, nil, c, false))
	w = call(t, s, "POST", base+"/start", map[string]any{"requestId": "source-run-request-002", "expectedVersion": i.Version}, c, false)
	mustStatus(t, w, 200)
	run = value[runResponse](t, w).Run
	mustStatus(t, call(t, s, "POST", base+"/runs/"+run.ID+"/result", map[string]any{"question": "混合私人经历信息但缺少明确引用", "stage": "FOUNDATION"}, c, true), 200)
	mustStatus(t, call(t, s, "DELETE", resumePath, nil, c, false), 200)
	i = value[Interview](t, call(t, s, "GET", base, nil, c, false))
	if len(i.Questions) != 1 || i.Questions[0].Text != "来源已删除，相关问题内容已遮蔽" {
		t.Fatal("untraceable derived question survived source deletion")
	}
}

func TestExpiredRunIsDurablyReclaimedByQuery(t *testing.T) {
	s, _ := testServer(t)
	c := account(t, s, "expiry@example.test")
	i := interview(t, s, c, false)
	base := "/api/v1/interviews/" + i.ID
	w := call(t, s, "POST", base+"/start", map[string]any{"requestId": "expired-run-request-001", "expectedVersion": i.Version}, c, false)
	mustStatus(t, w, 200)
	run := value[runResponse](t, w).Run
	if err := s.db.Update(func(d *Data) error {
		d.Interviews[i.ID].Runs[run.ID].ExpiresAt = time.Now().Add(-time.Second)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	w = call(t, s, "GET", base, nil, c, false)
	mustStatus(t, w, 200)
	expired := value[Interview](t, w)
	if expired.Runs[run.ID].Status != "EXPIRED" || expired.Status != "PREP_FAILED" {
		t.Fatal("query did not reclaim expired lease")
	}
	reopened, err := New(s.cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err = reopened.db.View(func(d Data) error {
		if d.Interviews[i.ID].Runs[run.ID].Status != "EXPIRED" {
			t.Fatal("expired lease not persisted")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	mustStatus(t, call(t, reopened, "POST", base+"/runs/"+run.ID+"/result", map[string]any{"question": "过期结果", "stage": "FOUNDATION"}, c, true), 409)
	mustStatus(t, call(t, reopened, "POST", base+"/start", map[string]any{"requestId": "expired-run-request-002", "expectedVersion": expired.Version}, c, false), 200)
}

func TestCancellationAndCommitRaceHasSingleWinner(t *testing.T) {
	s, _ := testServer(t)
	c := account(t, s, "race@example.test")
	for n := 0; n < 8; n++ {
		i := interview(t, s, c, false)
		base := "/api/v1/interviews/" + i.ID
		w := call(t, s, "POST", base+"/start", map[string]any{"requestId": "race-request-001", "expectedVersion": i.Version}, c, false)
		mustStatus(t, w, 200)
		run := value[runResponse](t, w).Run
		results := make(chan *httptest.ResponseRecorder, 1)
		cancels := make(chan *httptest.ResponseRecorder, 1)
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			results <- call(t, s, "POST", base+"/runs/"+run.ID+"/result", map[string]any{"question": "原子提交与取消如何裁决？", "stage": "FOUNDATION"}, c, true)
		}()
		go func() {
			defer wg.Done()
			cancels <- call(t, s, "POST", base+"/control", map[string]any{"action": "CANCEL", "requestId": "race-request-001"}, c, false)
		}()
		wg.Wait()
		result, cancel := <-results, <-cancels
		mustStatus(t, cancel, 200)
		stored := value[Interview](t, call(t, s, "GET", base, nil, c, false))
		switch stored.Runs[run.ID].Status {
		case "SUCCEEDED":
			mustStatus(t, result, 200)
			if len(stored.Questions) != 1 || stored.CancelledRequests[run.RequestID] {
				t.Fatal("successful commit also cancelled")
			}
		case "CANCELLED":
			mustStatus(t, result, 409)
			if len(stored.Questions) != 0 || !stored.CancelledRequests[run.RequestID] {
				t.Fatal("cancelled run leaked a committed question")
			}
		default:
			t.Fatal("race left run without a final state")
		}
	}
}

func TestAnswerCommitsWhenAnotherInterviewOwnsGenerationRun(t *testing.T) {
	s, _ := testServer(t)
	c := account(t, s, "busy-answer@example.test")
	i := interview(t, s, c, false)
	base := "/api/v1/interviews/" + i.ID
	w := call(t, s, "POST", base+"/start", map[string]any{"requestId": "busy-answer-question-001", "expectedVersion": i.Version}, c, false)
	mustStatus(t, w, 200)
	run := value[runResponse](t, w).Run
	mustStatus(t, call(t, s, "POST", base+"/runs/"+run.ID+"/result", map[string]any{"question": "请解释事务中的幂等边界", "stage": "FOUNDATION"}, c, true), 200)
	*i = value[Interview](t, call(t, s, "GET", base, nil, c, false))
	other := interview(t, s, c, false)
	otherBase := "/api/v1/interviews/" + other.ID
	w = call(t, s, "POST", otherBase+"/start", map[string]any{"requestId": "busy-other-start-001", "expectedVersion": other.Version}, c, false)
	mustStatus(t, w, 200)
	activeRun := value[runResponse](t, w).Run
	body := map[string]any{"requestId": "busy-answer-submit-001", "expectedVersion": i.Version, "intent": "ANSWER", "text": "同库事务内写入幂等唯一键和业务记录。"}
	w = call(t, s, "POST", base+"/turns", body, c, false)
	mustStatus(t, w, 200)
	saved := value[runResponse](t, w)
	if !saved.TurnPersisted || saved.Run != nil || saved.GenerationError == nil || saved.GenerationError.Code != "RUN_IN_PROGRESS" {
		t.Fatal("generation conflict did not explicitly confirm saved answer")
	}
	if len(saved.Interview.Turns) != 1 || !saved.Interview.Questions[0].Answered || saved.Interview.Version != i.Version+1 {
		t.Fatal("generation conflict lost or duplicated the answer")
	}
	w = call(t, s, "POST", base+"/turns", body, c, false)
	mustStatus(t, w, 200)
	replayed := value[runResponse](t, w)
	if !replayed.Replayed || !replayed.TurnPersisted || replayed.GenerationError == nil || len(replayed.Interview.Turns) != 1 {
		t.Fatal("saved conflict response was not idempotently replayed")
	}
	reopened, err := New(s.cfg)
	if err != nil {
		t.Fatal(err)
	}
	w = call(t, reopened, "POST", base+"/turns", body, c, false)
	mustStatus(t, w, 200)
	persisted := value[runResponse](t, w)
	if !persisted.TurnPersisted || persisted.GenerationError == nil || persisted.Interview.Turns[0].Text != body["text"] {
		t.Fatal("answer or recovery status did not survive process restart")
	}
	mustStatus(t, call(t, reopened, "POST", otherBase+"/control", map[string]any{"action": "CANCEL", "requestId": activeRun.RequestID}, c, false), 200)
	w = call(t, reopened, "POST", base+"/start", map[string]any{"requestId": "busy-answer-retry-001", "expectedVersion": persisted.Interview.Version}, c, false)
	mustStatus(t, w, 200)
	recovery := value[runResponse](t, w)
	if recovery.Run == nil || len(recovery.Interview.Turns) != 1 {
		t.Fatal("fresh generation request did not recover from contention")
	}
}

func TestCodeSnapshotJudgeFailureAndUnscoredReport(t *testing.T) {
	s, _ := testServer(t)
	c := account(t, s, "code@example.test")
	other := account(t, s, "other-code@example.test")
	i := interview(t, s, c, true)
	base := "/api/v1/interviews/" + i.ID
	w := call(t, s, "GET", "/api/v1/problems/"+i.ProblemID, nil, c, false)
	mustStatus(t, w, 200)
	if strings.Contains(w.Body.String(), "hiddenTests") {
		t.Fatal("hidden tests exposed")
	}
	mustStatus(t, call(t, s, "POST", base+"/control", map[string]any{"action": "CODING", "expectedVersion": i.Version}, c, false), 200)
	body := map[string]any{"requestId": "request-code-001", "kind": "FORMAL", "language": "JAVASCRIPT", "code": "throw new Error('must not execute');", "expectedVersion": 3}
	path := base + "/submissions/submission-original-001"
	w = call(t, s, "POST", path, body, c, false)
	mustStatus(t, w, 201)
	sub := value[Submission](t, w)
	if len(sub.Attempts) != 1 || sub.Attempts[0].Status != "SYSTEM_ERROR" || sub.Attempts[0].ErrorCode != "JUDGE_NOT_CONFIGURED" {
		t.Fatal("unconfigured judge manufactured evidence")
	}
	w = call(t, s, "POST", path, body, c, false)
	mustStatus(t, w, 200)
	if len(value[Submission](t, w).Attempts) != 1 {
		t.Fatal("retry duplicated attempt")
	}
	body["requestId"] = "request-code-002"
	w = call(t, s, "POST", path, body, c, false)
	mustStatus(t, w, 201)
	if len(value[Submission](t, w).Attempts) != 2 {
		t.Fatal("new attempt not recorded")
	}
	body["code"] = "different code"
	mustStatus(t, call(t, s, "POST", path, body, c, false), 409)
	mustStatus(t, call(t, s, "GET", base+"/submissions", nil, other, false), 404)
	mustStatus(t, call(t, s, "PUT", base+"/complexity", map[string]any{"time": "O(n)", "space": "O(n)", "explanation": "哈希集合", "expectedVersion": 1}, c, false), 409)
	mustStatus(t, call(t, s, "PUT", base+"/complexity", map[string]any{"time": "O(n)", "space": "O(n)", "explanation": "哈希集合", "expectedVersion": 3}, c, false), 200)
	mustStatus(t, call(t, s, "POST", base+"/control", map[string]any{"action": "FINISH", "expectedVersion": 4}, c, false), 409)
	mustStatus(t, call(t, s, "POST", base+"/control", map[string]any{"action": "FINISH", "expectedVersion": 4, "selectedSubmissionId": sub.ID, "selectedAttemptId": sub.Attempts[0].ID}, c, false), 200)
	w = call(t, s, "POST", base+"/report", map[string]any{}, c, false)
	mustStatus(t, w, 200)
	report := value[Report](t, w)
	if report.Status != "PENDING_EVIDENCE" || report.TotalScore != nil || report.SelectedAttemptID != sub.Attempts[0].ID {
		t.Fatal("report published fabricated score or changed selection")
	}
	if !bytes.Contains(w.Body.Bytes(), []byte(`"totalScore":null`)) {
		t.Fatal("null score omitted")
	}
	// A replay after completion remains a replay, while a new execution request is rejected.
	body["code"] = "throw new Error('must not execute');"
	body["requestId"] = "request-code-001"
	mustStatus(t, call(t, s, "POST", path, body, c, false), 200)
	body["requestId"] = "request-code-003"
	mustStatus(t, call(t, s, "POST", path, body, c, false), 409)
}

func TestTasksRequireOwnerAndRejectStaleVersion(t *testing.T) {
	s, _ := testServer(t)
	c := account(t, s, "task@example.test")
	other := account(t, s, "other-task@example.test")
	i := interview(t, s, c, false)
	w := call(t, s, "POST", "/api/v1/tasks", map[string]any{"text": "补充事务边界测试", "interviewId": i.ID}, c, false)
	mustStatus(t, w, 201)
	task := value[Task](t, w)
	mustStatus(t, call(t, s, "POST", "/api/v1/tasks", map[string]any{"text": "无权引用", "interviewId": i.ID}, other, false), 404)
	path := "/api/v1/tasks/" + task.ID
	mustStatus(t, call(t, s, "POST", path, map[string]any{"done": true}, other, false), 404)
	mustStatus(t, call(t, s, "POST", path, map[string]any{"done": true, "expectedVersion": 1}, c, false), 200)
	mustStatus(t, call(t, s, "POST", path, map[string]any{"done": false, "expectedVersion": 1}, c, false), 409)
	listed := value[struct {
		Items []Task `json:"items"`
	}](t, call(t, s, "GET", "/api/v1/tasks", nil, c, false))
	if len(listed.Items) != 1 || !listed.Items[0].Done {
		t.Fatal("stale write changed task")
	}
	listed = value[struct {
		Items []Task `json:"items"`
	}](t, call(t, s, "GET", "/api/v1/tasks", nil, other, false))
	if len(listed.Items) != 0 {
		t.Fatal("another user's task leaked")
	}
}
