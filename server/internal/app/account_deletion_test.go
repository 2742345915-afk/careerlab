package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	accountmodule "careerlab/server/internal/modules/account"
	"careerlab/server/internal/modules/memory"
	"careerlab/server/internal/modules/modelregistry"
	"careerlab/server/internal/modules/practice"
	coredb "careerlab/server/internal/platform/mysql/sqlc"
)

func TestAccountDeletionRequiresPasswordAndRevokesEverySession(t *testing.T) {
	s, path := testServer(t)
	const email = "delete-account@example.test"
	c := account(t, s, email)
	other := account(t, s, "delete-account-other@example.test")
	w := call(t, s, "POST", "/api/v1/auth/login", map[string]any{"email": email, "password": "correct-horse-battery-123"}, nil, false)
	mustStatus(t, w, 200)
	second := w.Result().Cookies()[0]
	i := interview(t, s, c, false)
	w = call(t, s, "POST", "/api/v1/resumes", map[string]any{"name": "delete-account-private-name", "text": "delete-account-private-resume", "consent": true}, c, false)
	mustStatus(t, w, 200)
	resume := value[Resume](t, w)
	w = call(t, s, "POST", "/api/v1/jobs", map[string]any{"title": "delete-account-private-title", "company": "delete-account-private-company", "jd": "delete-account-private-jd"}, c, false)
	mustStatus(t, w, 200)
	job := value[Job](t, w)
	if err := s.update(context.Background(), func(d *Data) error {
		d.Interviews[i.ID].Turns = []Turn{{Text: "delete-account-private-answer"}}
		d.Jobs[job.ID].Analysis = &JobAnalysis{Requirements: []JobRequirement{{Quote: "delete-account-private-quote"}}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	mustStatus(t, call(t, s, "DELETE", "/api/v1/account", map[string]any{"password": "correct-horse-battery-123"}, c, false), 400)
	mustStatus(t, call(t, s, "DELETE", "/api/v1/account", map[string]any{"password": "wrong-password", "confirmation": "DELETE"}, c, false), 401)
	mustStatus(t, call(t, s, "GET", "/api/v1/me", nil, second, false), 200)
	mustStatus(t, call(t, s, "DELETE", "/api/v1/account", map[string]any{"password": "correct-horse-battery-123", "confirmation": "DELETE"}, c, false), 200)
	for _, session := range []*http.Cookie{c, second} {
		mustStatus(t, call(t, s, "GET", "/api/v1/me", nil, session, false), 401)
		mustStatus(t, call(t, s, "POST", "/api/v1/interviews/"+i.ID+"/start", map[string]any{"requestId": "late-deleted-account", "expectedVersion": i.Version}, session, false), 401)
	}
	mustStatus(t, call(t, s, "POST", "/api/v1/auth/login", map[string]any{"email": email, "password": "correct-horse-battery-123"}, nil, false), 401)
	mustStatus(t, call(t, s, "GET", "/api/v1/me", nil, other, false), 200)
	data, err := os.ReadFile(path)
	if err != nil || strings.Contains(string(data), "delete-account-private") || strings.Contains(string(data), email) {
		t.Fatalf("deleted account retained private snapshot text: %v", err)
	}
	if err = s.view(context.Background(), func(d Data) error {
		if !d.Interviews[i.ID].Deleted || !d.Resumes[resume.ID].Deleted || !d.Jobs[job.ID].Deleted || d.Jobs[job.ID].Analysis != nil {
			t.Fatal("account deletion did not cascade its private records")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	reopened, err := New(s.cfg)
	if err != nil {
		t.Fatal(err)
	}
	mustStatus(t, call(t, reopened, "GET", "/api/v1/me", nil, second, false), 401)
	mustStatus(t, call(t, reopened, "GET", "/api/v1/me", nil, other, false), 200)
}

func TestMySQLAccountDeletionClearsModulesInOneTransaction(t *testing.T) {
	a, b := mysqlTestServers(t)
	ctx, stop := context.WithTimeout(context.Background(), 30*time.Second)
	defer stop()
	email := id("account_erasure") + "@integration.test"
	c := account(t, a, email)
	otherEmail := id("account_erasure_other") + "@integration.test"
	other := account(t, a, otherEmail)
	var owner, otherID string
	for email, target := range map[string]*string{email: &owner, otherEmail: &otherID} {
		if err := a.Pool().QueryRowContext(ctx, `SELECT id FROM account_users WHERE email=?`, email).Scan(target); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		clean, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		for _, uid := range []string{owner, otherID} {
			for _, query := range []string{
				`DELETE FROM admin_audit WHERE actor_id=?`,
				`DELETE FROM model_runs WHERE owner_id=?`,
				`DELETE s FROM memory_sources s JOIN memory_entries m ON m.id=s.entry_id WHERE m.owner_id=?`,
				`DELETE FROM memory_entries WHERE owner_id=?`, `DELETE FROM memory_summaries WHERE owner_id=?`, `DELETE FROM memory_requests WHERE actor_id=?`,
				`DELETE FROM practice_requests WHERE actor_id=?`, `DELETE FROM platform_outbox WHERE recipient_id=?`, `DELETE FROM notification_notifications WHERE recipient_id=?`,
				`DELETE FROM memory_tasks WHERE owner_id=?`, `DELETE FROM interview_generation_runs WHERE owner_id=?`, `DELETE FROM interview_sessions WHERE owner_id=?`,
				`DELETE FROM resume_versions WHERE owner_id=?`, `DELETE FROM job_versions WHERE owner_id=?`, `DELETE FROM account_sessions WHERE user_id=?`, `DELETE FROM account_users WHERE id=?`,
			} {
				if _, err := a.Pool().ExecContext(clean, query, uid); err != nil {
					t.Errorf("owned account fixture cleanup: %v", err)
				}
			}
		}
	})
	i := interview(t, a, c, false)
	w := call(t, a, "POST", "/api/v1/resumes", map[string]any{"name": "account-private-source", "text": "account-private-original", "consent": true}, c, false)
	mustStatus(t, w, 200)
	resume := value[Resume](t, w)
	w = call(t, a, "POST", "/api/v1/jobs", map[string]any{"title": "account-private-title", "jd": "account-private-jd"}, c, false)
	mustStatus(t, w, 200)
	job := value[Job](t, w)
	mem := &memory.Service{DB: a.Pool(), Sources: a}
	for uid, content := range map[string]string{owner: "account-private-memory", otherID: "other-user-keeps-memory"} {
		if _, err := mem.Create(ctx, uid, memory.Input{RequestID: id("memory"), Category: "PREFERENCE", Content: content, Confirmed: true}, false); err != nil {
			t.Fatal(err)
		}
	}
	registry := &modelregistry.Service{DB: a.Pool()}
	metadata := modelregistry.Input{RequestID: id("modelrun"), Role: "QUESTION", Model: "fixture", PromptVersion: "fixture-v1", ParameterHash: strings.Repeat("a", 64)}
	if _, _, err := registry.Record(ctx, owner, metadata); err != nil {
		t.Fatal(err)
	}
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
	deleteAccountData(&after, owner, time.Now().UTC())
	if err = writeCore(ctx, tx, q, before, after); err != nil {
		t.Fatal(err)
	}
	if err = writeAssessmentState(ctx, tx, before, after); err != nil {
		t.Fatal(err)
	}
	if err = writeAccountDeletions(ctx, tx, before, after); err != nil {
		t.Fatal(err)
	}
	var memoryCount int
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM memory_entries WHERE owner_id=?`, owner).Scan(&memoryCount); err != nil || memoryCount != 0 {
		t.Fatalf("same-transaction account memory erasure missing: %v", err)
	}
	if err = tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	mustStatus(t, call(t, b, "GET", "/api/v1/me", nil, c, false), 200)
	var memoryText string
	if err = b.Pool().QueryRowContext(ctx, `SELECT content FROM memory_entries WHERE owner_id=?`, owner).Scan(&memoryText); err != nil || memoryText != "account-private-memory" {
		t.Fatalf("rollback failed to restore memory: %v", err)
	}
	mustStatus(t, call(t, a, "DELETE", "/api/v1/account", map[string]any{"password": "correct-horse-battery-123", "confirmation": "DELETE"}, c, false), 200)
	mustStatus(t, call(t, b, "GET", "/api/v1/me", nil, c, false), 401)
	mustStatus(t, call(t, b, "GET", "/api/v1/me", nil, other, false), 200)
	if err = b.view(ctx, func(d Data) error {
		if !d.Users[owner].Deleted || d.Users[owner].Email == email || d.Users[owner].Hash != "" || d.Users[owner].Salt != "" || !d.Resumes[resume.ID].Deleted || d.Resumes[resume.ID].Text != "" || !d.Interviews[i.ID].Deleted || !d.Jobs[job.ID].Deleted || d.Jobs[job.ID].JD != "" {
			return errors.New("account tombstone retained credentials or personal core data")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err = b.Pool().QueryRowContext(ctx, `SELECT COUNT(*) FROM memory_entries WHERE owner_id=?`, owner).Scan(&memoryCount); err != nil || memoryCount != 0 {
		t.Fatalf("committed account retained memory: %v", err)
	}
	if err = b.Pool().QueryRowContext(ctx, `SELECT content FROM memory_entries WHERE owner_id=?`, otherID).Scan(&memoryText); err != nil || memoryText != "other-user-keeps-memory" {
		t.Fatalf("deletion changed another user's memory: %v", err)
	}
	if _, err = mem.Create(ctx, owner, memory.Input{RequestID: id("memory"), Category: "PREFERENCE", Content: "late-private-memory", Confirmed: true}, false); err == nil {
		t.Fatal("late source-free memory accepted after account erasure")
	}
	service := &practice.Service{Pool: a.Pool(), Sources: a}
	if _, err = service.Create(ctx, owner, practice.CreateInput{RequestID: id("practice"), Title: "late-private-practice", StartsAt: time.Now().UTC().Add(time.Hour), EndsAt: time.Now().UTC().Add(2 * time.Hour), RegistrationDeadline: time.Now().UTC().Add(30 * time.Minute), Capacity: 2, Visibility: "PUBLIC"}); err == nil {
		t.Fatal("late practice command accepted after account erasure")
	}
	metadata.RequestID = id("modelrun")
	if _, _, err = registry.Record(ctx, owner, metadata); !errors.Is(err, accountmodule.ErrUnauthenticated) {
		t.Fatalf("late model metadata persisted after account erasure: %v", err)
	}
	var retained int
	if err = b.Pool().QueryRowContext(ctx, `SELECT COUNT(*) FROM model_runs WHERE owner_id=?`, owner).Scan(&retained); err != nil || retained != 0 {
		t.Fatalf("model metadata retained: %v", err)
	}
}
