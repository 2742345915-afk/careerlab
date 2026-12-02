package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"careerlab/server/internal/modules/memory"
	"careerlab/server/internal/modules/practice"
	coredb "careerlab/server/internal/platform/mysql/sqlc"
)

// delayedSourceCheck deliberately pauses after a successful ordinary source
// check. Its transaction-bound check remains the real owning app adapter.
type delayedSourceCheck struct {
	api       *Server
	validated chan struct{}
	release   chan struct{}
}

func (p delayedSourceCheck) ValidateMemorySource(ctx context.Context, owner string, ref memory.SourceRef) error {
	err := p.api.ValidateMemorySource(ctx, owner, ref)
	close(p.validated)
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-p.release:
		return err
	}
}
func (p delayedSourceCheck) ValidateMemorySourcesTx(ctx context.Context, tx *sql.Tx, owner string, refs []memory.SourceRef) error {
	return p.api.ValidateMemorySourcesTx(ctx, tx, owner, refs)
}

func TestMySQLSourceRevocationClearsDerivedMemoryAtomically(t *testing.T) {
	a, _ := mysqlTestServers(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	prefix := id("source_privacy")
	email := prefix + "@integration.test"
	cookie := account(t, a, email)
	var owner string
	if err := a.Pool().QueryRowContext(ctx, `SELECT id FROM account_users WHERE email=?`, email).Scan(&owner); err != nil {
		t.Fatal(err)
	}
	other := id("source_other")
	if err := a.update(ctx, func(d *Data) error {
		d.Users[other] = userRecord{ID: other, Email: other + "@integration.test", Hash: "fixture-hash", Salt: "fixture-salt"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// Only rows belonging to these random test accounts are removed.
	t.Cleanup(func() {
		clean, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		for _, uid := range []string{owner, other} {
			statements := []string{
				`DELETE s FROM memory_sources s JOIN memory_entries m ON m.id=s.entry_id WHERE m.owner_id=?`,
				`DELETE FROM memory_entries WHERE owner_id=?`, `DELETE FROM memory_summaries WHERE owner_id=?`, `DELETE FROM memory_requests WHERE actor_id=?`,
				`DELETE r FROM practice_share_recipients r JOIN practice_shares s ON s.id=r.share_id WHERE s.owner_id=?`,
				`DELETE FROM practice_shares WHERE owner_id=?`, `DELETE FROM practice_share_recipients WHERE recipient_id=?`,
				`DELETE FROM practice_registrations WHERE user_id=?`, `DELETE FROM practice_requests WHERE actor_id=?`, `DELETE FROM platform_outbox WHERE recipient_id=?`,
				`DELETE FROM interview_generation_runs WHERE owner_id=?`, `DELETE FROM interview_sessions WHERE owner_id=?`, `DELETE FROM resume_versions WHERE owner_id=?`,
				`DELETE FROM account_sessions WHERE user_id=?`,
			}
			for _, statement := range statements {
				if _, err := a.Pool().ExecContext(clean, statement, uid); err != nil {
					t.Errorf("owned fixture cleanup failed: %v", err)
				}
			}
		}
		if _, err := a.Pool().ExecContext(clean, `DELETE FROM practice_sessions WHERE organizer_id=?`, owner); err != nil {
			t.Errorf("practice fixture cleanup: %v", err)
		}
		for _, uid := range []string{owner, other} {
			if _, err := a.Pool().ExecContext(clean, `DELETE FROM account_users WHERE id=?`, uid); err != nil {
				t.Errorf("account fixture cleanup: %v", err)
			}
		}
	})
	resumeResponse := call(t, a, "POST", "/api/v1/resumes", map[string]any{"name": "隐私集成来源", "text": "source-secret-original", "consent": true}, cookie, false)
	mustStatus(t, resumeResponse, 200)
	resume := value[Resume](t, resumeResponse)
	mustStatus(t, call(t, a, "POST", "/api/v1/resumes/"+resume.ID+"/confirm", map[string]any{"claims": []Claim{{Text: "source-secret-original"}}}, cookie, false), 200)
	iResponse := call(t, a, "POST", "/api/v1/interviews", map[string]any{"resumeVersionId": resume.ID, "consent": true, "questionCount": 3}, cookie, false)
	mustStatus(t, iResponse, 200)
	i := value[Interview](t, iResponse)
	turnID := id("privacy_turn")
	if err := a.update(ctx, func(d *Data) error {
		// The turn is an explicit setup fixture; this test verifies deletion
		// boundaries rather than model generation or answer ingestion.
		d.Interviews[i.ID].Turns = append(d.Interviews[i.ID].Turns, Turn{ID: turnID, Text: "user-original-answer", CreatedAt: time.Now().UTC()})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	mem := &memory.Service{DB: a.Pool(), Sources: a}
	newMemory := func(ref memory.SourceRef, content string) memory.Entry {
		t.Helper()
		raw, err := mem.Create(ctx, owner, memory.Input{RequestID: id("privacy_memory"), Category: "HISTORICAL_FEEDBACK", Content: content, Confirmed: true, AllowHistoryReuse: true, Sources: []memory.SourceRef{ref}}, false)
		if err != nil {
			t.Fatal(err)
		}
		var entry memory.Entry
		if err = json.Unmarshal(raw, &entry); err != nil {
			t.Fatal(err)
		}
		return entry
	}
	direct := newMemory(memory.SourceRef{Kind: "RESUME_VERSION", ID: resume.ID, Version: resume.Version}, "private-resume-derived")
	viaInterview := newMemory(memory.SourceRef{Kind: "INTERVIEW", ID: i.ID, Version: i.Version, TurnID: turnID}, "private-interview-derived")
	for _, uid := range []string{owner, other} {
		if _, err := mem.Create(ctx, uid, memory.Input{RequestID: id("privacy_preference"), Category: "PREFERENCE", Content: "manual-preference", Confirmed: true}, false); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := mem.SaveSummary(ctx, owner, i.ID, memory.SummaryInput{RequestID: id("privacy_summary"), SourceVersion: i.Version, Content: "private-derived-summary", TurnIDs: []string{turnID}}); err != nil {
		t.Fatal(err)
	}
	practiceService := &practice.Service{Pool: a.Pool(), Sources: a}
	raw, err := practiceService.Create(ctx, owner, practice.CreateInput{RequestID: id("privacy_practice"), Title: "隐私共练集成", StartsAt: time.Now().UTC().Add(time.Hour), EndsAt: time.Now().UTC().Add(2 * time.Hour), RegistrationDeadline: time.Now().UTC().Add(30 * time.Minute), Capacity: 2, Visibility: "PUBLIC"})
	if err != nil {
		t.Fatal(err)
	}
	var session practice.Session
	if err = json.Unmarshal(raw, &session); err != nil {
		t.Fatal(err)
	}
	if _, err = practiceService.Publish(ctx, owner, session.ID, practice.Command{RequestID: id("privacy_publish"), ExpectedVersion: session.Version}); err != nil {
		t.Fatal(err)
	}
	for _, uid := range []string{owner, other} {
		if _, err = practiceService.Register(ctx, uid, session.ID, practice.Command{RequestID: id("privacy_register")}); err != nil {
			t.Fatal(err)
		}
	}
	raw, err = practiceService.SetShare(ctx, owner, session.ID, practice.ShareInput{Command: practice.Command{RequestID: id("privacy_share")}, SourceKind: "RESUME_VERSION", SourceID: resume.ID, RecipientIDs: []string{other}, Consent: true})
	if err != nil {
		t.Fatal(err)
	}
	var share practice.Share
	if err = json.Unmarshal(raw, &share); err != nil {
		t.Fatal(err)
	}
	assertEntry := func(id, state, content string) {
		t.Helper()
		var actualState, actualContent string
		if err := a.Pool().QueryRowContext(ctx, `SELECT state,content FROM memory_entries WHERE id=?`, id).Scan(&actualState, &actualContent); err != nil || actualState != state || actualContent != content {
			t.Fatalf("persisted memory: state=%s content=%q err=%v", actualState, actualContent, err)
		}
	}
	// Execute the real source/memory write hook, then roll the entire unit back.
	tx, err := a.Pool().BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		t.Fatal(err)
	}
	q := coredb.New(tx)
	if err = q.LockCoreState(ctx); err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	before, err := readCore(ctx, tx, q)
	if err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	data, _ := json.Marshal(before)
	after := NewData()
	_ = json.Unmarshal(data, &after)
	after.Resumes[resume.ID].Deleted = true
	after.Resumes[resume.ID].Consent = false
	if err = writeCore(ctx, tx, q, before, after); err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	var erased string
	if err = tx.QueryRowContext(ctx, `SELECT content FROM memory_entries WHERE id=?`, direct.ID).Scan(&erased); err != nil || erased != "" {
		_ = tx.Rollback()
		t.Fatalf("same-transaction derived erasure missing: %v", err)
	}
	if err = tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	assertEntry(direct.ID, "ACTIVE", "private-resume-derived")
	if _, err = practiceService.SharedContent(ctx, other, session.ID, share.ID); err != nil {
		t.Fatalf("rollback withdrew independent sharing: %v", err)
	}
	mustStatus(t, call(t, a, "POST", "/api/v1/resumes/"+resume.ID+"/consent", map[string]any{"consent": false}, cookie, false), 200)
	assertEntry(direct.ID, "INVALIDATED", "")
	assertEntry(viaInterview.ID, "INVALIDATED", "")
	var summaryContent string
	if err = a.Pool().QueryRowContext(ctx, `SELECT content FROM memory_summaries WHERE owner_id=? AND interview_id=?`, owner, i.ID).Scan(&summaryContent); err != nil || summaryContent != "" {
		t.Fatalf("summary text retained after revocation: %v", err)
	}
	rows, err := a.Pool().QueryContext(ctx, `SELECT response FROM memory_requests WHERE actor_id=?`, owner)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var receipt string
		if err = rows.Scan(&receipt); err != nil || strings.Contains(receipt, "private-") {
			rows.Close()
			t.Fatalf("derived receipt retained after revocation: %v", err)
		}
	}
	rows.Close()
	if _, err = practiceService.SharedContent(ctx, other, session.ID, share.ID); err != nil {
		t.Fatalf("model consent withdrawal also withdrew practice consent: %v", err)
	}
	for _, uid := range []string{owner, other} {
		active, err := mem.ActiveForModel(ctx, uid)
		if err != nil || len(active) != 1 || active[0].Content != "manual-preference" {
			t.Fatalf("unrelated confirmed preference changed: %v", err)
		}
	}
	mustStatus(t, call(t, a, "POST", "/api/v1/resumes/"+resume.ID+"/consent", map[string]any{"consent": true}, cookie, false), 200)
	assertEntry(direct.ID, "INVALIDATED", "")
	newDirect := newMemory(memory.SourceRef{Kind: "RESUME_VERSION", ID: resume.ID, Version: resume.Version}, "private-after-reconsent")
	mustStatus(t, call(t, a, "DELETE", "/api/v1/resumes/"+resume.ID, nil, cookie, false), 200)
	assertEntry(newDirect.ID, "INVALIDATED", "")
	var shareState string
	if err = a.Pool().QueryRowContext(ctx, `SELECT status FROM practice_shares WHERE id=?`, share.ID).Scan(&shareState); err != nil || shareState != "REVOKED" {
		t.Fatalf("source deletion did not persist share revocation: %v", err)
	}
	if _, err = practiceService.SharedContent(ctx, other, session.ID, share.ID); err == nil {
		t.Fatal("deleted source remained shared")
	}
	if err = a.view(ctx, func(d Data) error {
		if d.Interviews[i.ID].Turns[0].Text != "user-original-answer" {
			return errors.New("source deletion rewrote original user turn")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// Deletion wins after the ordinary precheck but before transaction entry.
	w := call(t, a, "POST", "/api/v1/resumes", map[string]any{"name": "并发撤权来源", "text": "race-source", "consent": true}, cookie, false)
	mustStatus(t, w, 200)
	raceSource := value[Resume](t, w)
	port := delayedSourceCheck{api: a, validated: make(chan struct{}), release: make(chan struct{})}
	raceMemory := &memory.Service{DB: a.Pool(), Sources: port}
	result := make(chan error, 1)
	go func() {
		_, err := raceMemory.Create(ctx, owner, memory.Input{RequestID: id("privacy_race"), Category: "HISTORICAL_FEEDBACK", Content: "private-race-must-not-persist", Confirmed: true, AllowHistoryReuse: true, Sources: []memory.SourceRef{{Kind: "RESUME_VERSION", ID: raceSource.ID, Version: raceSource.Version}}}, false)
		result <- err
	}()
	select {
	case <-port.validated:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	mustStatus(t, call(t, a, "DELETE", "/api/v1/resumes/"+raceSource.ID, nil, cookie, false), 200)
	close(port.release)
	if err = <-result; err == nil {
		t.Fatal("late memory write survived source deletion")
	}
	var leaked int
	if err = a.Pool().QueryRowContext(ctx, `SELECT count(*) FROM memory_entries WHERE owner_id=? AND content='private-race-must-not-persist'`, owner).Scan(&leaked); err != nil || leaked != 0 {
		t.Fatalf("late derivative persisted: count=%d err=%v", leaked, err)
	}
}
