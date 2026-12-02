package bootstrap

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"careerlab/server/internal/app"
	"careerlab/server/internal/modules/memory"
	"careerlab/server/internal/platform/outbox"
)

func TestMySQLModelContextRequiresBothIdentitiesAndCurrentConsent(t *testing.T) {
	dsn := os.Getenv("MYSQL_TEST_DSN")
	if dsn == "" {
		t.Skip("MYSQL_TEST_DSN absent; model context integration not executed")
	}
	const token = "model-context-integration-token"
	// Apply the current schema here as this package can run concurrently with
	// the app package; the integration test must not race migration 000011.
	api, err := app.New(app.Config{DatabaseDSN: dsn, MigrationDSN: dsn, RunMigrations: true, ServiceToken: token})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(api.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	call := func(handler http.Handler, method, path string, body any, cookie *http.Cookie, service string) *httptest.ResponseRecorder {
		t.Helper()
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(method, path, bytes.NewReader(data))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Service-Token", service)
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	status := func(w *httptest.ResponseRecorder, expected int) {
		t.Helper()
		if w.Code != expected {
			t.Fatalf("status %d expected %d: %s", w.Code, expected, w.Body.String())
		}
	}
	users := []string{}
	t.Cleanup(func() {
		clean, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		for _, owner := range users {
			for _, statement := range []string{
				`DELETE s FROM memory_sources s JOIN memory_entries m ON m.id=s.entry_id WHERE m.owner_id=?`,
				`DELETE FROM memory_entries WHERE owner_id=?`, `DELETE FROM memory_requests WHERE actor_id=?`,
				`DELETE FROM interview_sessions WHERE owner_id=?`, `DELETE FROM resume_versions WHERE owner_id=?`,
				`DELETE FROM account_sessions WHERE user_id=?`, `DELETE FROM account_users WHERE id=?`,
			} {
				if _, err := api.Pool().ExecContext(clean, statement, owner); err != nil {
					t.Errorf("owned fixture cleanup failed: %v", err)
				}
			}
		}
	})
	register := func() (*http.Cookie, string) {
		t.Helper()
		w := call(api, "POST", "/api/v1/auth/register", map[string]string{"name": "context integration", "email": outbox.NewID("model_context") + "@integration.test", "password": "model-context-integration-password"}, nil, "")
		status(w, 201)
		var result struct {
			User struct {
				ID string `json:"id"`
			} `json:"user"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || result.User.ID == "" {
			t.Fatalf("account fixture missing: %v", err)
		}
		users = append(users, result.User.ID)
		for _, cookie := range w.Result().Cookies() {
			if cookie.Name == "careerlab_session" {
				return cookie, result.User.ID
			}
		}
		t.Fatal("account session fixture missing")
		return nil, ""
	}
	alice, owner := register()
	bob, other := register()
	w := call(api, "POST", "/api/v1/resumes", map[string]any{"name": "model context source", "text": "owned-source", "consent": true}, alice, "")
	status(w, 200)
	var resume app.Resume
	if err = json.Unmarshal(w.Body.Bytes(), &resume); err != nil {
		t.Fatal(err)
	}
	status(call(api, "POST", "/api/v1/resumes/"+resume.ID+"/confirm", map[string]any{"claims": []app.Claim{}}, alice, ""), 200)
	w = call(api, "POST", "/api/v1/interviews", map[string]any{"resumeVersionId": resume.ID, "consent": true}, alice, "")
	status(w, 200)
	var interview app.Interview
	if err = json.Unmarshal(w.Body.Bytes(), &interview); err != nil {
		t.Fatal(err)
	}
	mem := &memory.Service{DB: api.Pool(), Sources: api}
	for i := 0; i < 22; i++ {
		if _, err = mem.Create(ctx, owner, memory.Input{RequestID: outbox.NewID("context_preference"), Category: "PREFERENCE", Content: "confirmed-owner-preference", Confirmed: true}, false); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = mem.Create(ctx, owner, memory.Input{RequestID: outbox.NewID("context_proposal"), Category: "GOAL", Content: "unconfirmed-proposal-must-not-appear"}, true); err != nil {
		t.Fatal(err)
	}
	if _, err = mem.Create(ctx, other, memory.Input{RequestID: outbox.NewID("context_other"), Category: "GOAL", Content: "other-account-must-not-appear", Confirmed: true}, false); err != nil {
		t.Fatal(err)
	}
	handler := modelContextHandler(api, mem, token)
	path := "/api/v1/internal/model-context?interviewId=" + interview.ID
	status(call(handler, "GET", path, nil, alice, ""), 403)
	status(call(handler, "GET", path, nil, nil, token), 401)
	status(call(handler, "GET", path, nil, bob, token), 404)
	status(call(handler, "GET", "/api/v1/internal/model-context", nil, alice, token), 400)
	w = call(handler, "GET", path, nil, alice, token)
	status(w, 200)
	var result struct {
		Items []memory.Entry `json:"items"`
		Usage string         `json:"usage"`
	}
	if err = json.Unmarshal(w.Body.Bytes(), &result); err != nil || len(result.Items) != 20 || result.Usage != "PREFERENCES_ONLY_NOT_ASSESSMENT_EVIDENCE" {
		t.Fatalf("bounded confirmed context missing: count=%d usage=%s err=%v", len(result.Items), result.Usage, err)
	}
	if strings.Contains(w.Body.String(), "must-not-appear") {
		t.Fatal("model context leaked proposal or another account's memory")
	}
	for _, entry := range result.Items {
		if entry.OwnerID != owner || entry.State != "ACTIVE" || entry.ConfirmedAt == nil {
			t.Fatal("model context contained unconfirmed or unauthorized memory")
		}
	}
	status(call(api, "POST", "/api/v1/resumes/"+resume.ID+"/consent", map[string]any{"consent": false}, alice, ""), 200)
	status(call(handler, "GET", path, nil, alice, token), 403)
}
