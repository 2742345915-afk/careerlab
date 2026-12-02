package practice

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"careerlab/server/internal/modules/memory"
	"careerlab/server/internal/platform/outbox"
	driver "github.com/go-sql-driver/mysql"
)

type feedbackMemoryPort struct{ service *Service }

func (p feedbackMemoryPort) ValidateMemorySource(ctx context.Context, owner string, ref memory.SourceRef) error {
	return p.service.ValidateFeedbackSource(ctx, owner, ref.ID, ref.Version)
}
func (p feedbackMemoryPort) ValidateMemorySourcesTx(ctx context.Context, tx *sql.Tx, owner string, refs []memory.SourceRef) error {
	for _, ref := range refs {
		if err := p.service.ValidateFeedbackSourceTx(ctx, tx, owner, ref.ID, ref.Version); err != nil {
			return err
		}
	}
	return nil
}

type sourceFixture struct {
	mu    sync.Mutex
	owner string
	valid bool
}

func (p *sourceFixture) ValidateSource(_ context.Context, owner, kind, id string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.valid || owner != p.owner || kind != "RESUME_VERSION" || id != "private-resume-fixture" {
		return errors.New("source unavailable")
	}
	return nil
}
func (p *sourceFixture) ReadSource(ctx context.Context, owner, kind, id string) (any, error) {
	if err := p.ValidateSource(ctx, owner, kind, id); err != nil {
		return nil, err
	}
	return map[string]string{"text": "明确的测试资料，非真实简历"}, nil
}
func openLifecycleDB(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("MYSQL_TEST_DSN")
	if dsn == "" {
		t.Skip("MYSQL_TEST_DSN absent; real MySQL lifecycle not executed")
	}
	cfg, err := driver.ParseDSN(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ParseTime = true
	cfg.Loc = time.UTC
	if cfg.Params == nil {
		cfg.Params = map[string]string{}
	}
	cfg.Params["time_zone"] = "'+00:00'"
	db, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestMySQLFeedbackSharingAttendanceAndReopen(t *testing.T) {
	db := openLifecycleDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	prefix := outbox.NewID("practice_lifecycle")
	users := []string{}
	practiceIDs := []string{}
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		for _, id := range practiceIDs {
			_, _ = db.ExecContext(cleanup, `DELETE r FROM practice_share_recipients r JOIN practice_shares s ON s.id=r.share_id WHERE s.session_id=?`, id)
			_, _ = db.ExecContext(cleanup, `DELETE FROM practice_shares WHERE session_id=?`, id)
			_, _ = db.ExecContext(cleanup, `DELETE FROM practice_feedback WHERE session_id=?`, id)
			_, _ = db.ExecContext(cleanup, `DELETE n FROM notification_notifications n JOIN platform_outbox o ON n.event_id=o.event_id WHERE o.aggregate_id=?`, id)
			_, _ = db.ExecContext(cleanup, `DELETE i FROM platform_inbox i JOIN platform_outbox o ON i.event_id=o.event_id WHERE o.aggregate_id=?`, id)
			_, _ = db.ExecContext(cleanup, `DELETE FROM platform_outbox WHERE aggregate_id=?`, id)
			_, _ = db.ExecContext(cleanup, `DELETE FROM practice_registrations WHERE session_id=?`, id)
			_, _ = db.ExecContext(cleanup, `DELETE FROM practice_sessions WHERE id=?`, id)
		}
		for _, uid := range users {
			_, _ = db.ExecContext(cleanup, `DELETE s FROM memory_sources s JOIN memory_entries m ON m.id=s.entry_id WHERE m.owner_id=?`, uid)
			_, _ = db.ExecContext(cleanup, `DELETE FROM memory_entries WHERE owner_id=?`, uid)
			_, _ = db.ExecContext(cleanup, `DELETE FROM memory_requests WHERE actor_id=?`, uid)
			_, _ = db.ExecContext(cleanup, `DELETE FROM practice_requests WHERE actor_id=?`, uid)
			_, _ = db.ExecContext(cleanup, `DELETE FROM account_users WHERE id=?`, uid)
		}
	})
	for i := 0; i < 5; i++ {
		uid := fmt.Sprintf("%s_%d", prefix, i)
		payload, _ := json.Marshal(map[string]string{"id": uid})
		if _, err := db.ExecContext(ctx, `INSERT INTO account_users(id,email,payload)VALUES(?,?,?)`, uid, uid+"@example.test", payload); err != nil {
			t.Fatal(err)
		}
		users = append(users, uid)
	}
	port := &sourceFixture{owner: users[1], valid: true}
	s := &Service{Pool: db, Sources: port}
	create := func(capacity int, suffix string) *Session {
		raw, err := s.Create(ctx, users[0], CreateInput{RequestID: prefix + "_create_" + suffix, Title: "共练生命周期测试", StartsAt: time.Now().UTC().Add(2 * time.Hour), EndsAt: time.Now().UTC().Add(3 * time.Hour), RegistrationDeadline: time.Now().UTC().Add(time.Hour), Capacity: capacity, Visibility: "PUBLIC"})
		if err != nil {
			t.Fatal(err)
		}
		var p Session
		if err = json.Unmarshal(raw, &p); err != nil {
			t.Fatal(err)
		}
		practiceIDs = append(practiceIDs, p.ID)
		if _, err = s.Publish(ctx, users[0], p.ID, Command{RequestID: prefix + "_publish_" + suffix, ExpectedVersion: p.Version}); err != nil {
			t.Fatal(err)
		}
		return &p
	}
	p := create(3, "feedback")
	for i := 1; i <= 3; i++ {
		if _, err := s.Register(ctx, users[i], p.ID, Command{RequestID: fmt.Sprintf("%s_reg_%d", prefix, i), AutoPromote: true}); err != nil {
			t.Fatal(err)
		}
	}
	// Clock setup belongs to the isolated fixture, not a product backdoor.
	if _, err := db.ExecContext(ctx, `UPDATE practice_sessions SET starts_at=DATE_SUB(UTC_TIMESTAMP(6),INTERVAL 1 MINUTE),registration_deadline=DATE_SUB(UTC_TIMESTAMP(6),INTERVAL 2 MINUTE) WHERE id=?`, p.ID); err != nil {
		t.Fatal(err)
	}
	got, err := s.Get(ctx, users[0], p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Attendance(ctx, users[1], p.ID, AttendanceInput{Command: Command{RequestID: prefix + "_forged_attendance", ExpectedVersion: got.Version}, UserID: users[2], Status: "ATTENDED"}); err == nil {
		t.Fatal("nonorganizer marked attendance")
	}
	if _, err = s.Attendance(ctx, users[0], p.ID, AttendanceInput{Command: Command{RequestID: prefix + "_attendance", ExpectedVersion: got.Version}, UserID: users[2], Status: "ATTENDED"}); err != nil {
		t.Fatal(err)
	}
	draftRaw, err := s.SaveFeedback(ctx, users[1], p.ID, FeedbackInput{Command: Command{RequestID: prefix + "_feedback_draft"}, CandidateID: users[2], Strengths: "解释了同库事务边界", Suggestions: "补充重放场景", NextFocus: "测试取消竞态"})
	if err != nil {
		t.Fatal(err)
	}
	var draft Feedback
	if err = json.Unmarshal(draftRaw, &draft); err != nil {
		t.Fatal(err)
	}
	for _, viewer := range []string{users[0], users[2], users[3]} {
		items, err := s.Feedbacks(ctx, viewer, p.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(items) != 0 {
			t.Fatal("draft leaked beyond author")
		}
	}
	if _, err = s.FeedbackCommand(ctx, users[1], p.ID, draft.ID, "submit", Command{RequestID: prefix + "_feedback_submit", ExpectedVersion: draft.Version}); err != nil {
		t.Fatal(err)
	}
	items, err := s.Feedbacks(ctx, users[2], p.ID)
	if err != nil || len(items) != 1 {
		t.Fatalf("candidate cannot read submitted feedback: %v", err)
	}
	if items, err = s.Feedbacks(ctx, users[0], p.ID); err != nil || len(items) != 0 {
		t.Fatal("organizer gained feedback authority")
	}
	mem := &memory.Service{DB: db, Sources: feedbackMemoryPort{service: s}}
	for _, uid := range []string{users[1], users[2]} {
		if _, err = mem.Create(ctx, uid, memory.Input{RequestID: prefix + "_memory_" + uid, Category: "HISTORICAL_FEEDBACK", Content: "feedback-derived-private-copy", Confirmed: true, AllowHistoryReuse: true, Sources: []memory.SourceRef{{Kind: "PRACTICE_FEEDBACK", ID: draft.ID, Version: draft.Version + 1}}}, false); err != nil {
			t.Fatal(err)
		}
	}
	shareRaw, err := s.SetShare(ctx, users[1], p.ID, ShareInput{Command: Command{RequestID: prefix + "_share"}, SourceKind: "RESUME_VERSION", SourceID: "private-resume-fixture", RecipientIDs: []string{users[2]}, Consent: true})
	if err != nil {
		t.Fatal(err)
	}
	var share Share
	if err = json.Unmarshal(shareRaw, &share); err != nil {
		t.Fatal(err)
	}
	if _, err = s.SharedContent(ctx, users[2], p.ID, share.ID); err != nil {
		t.Fatal(err)
	}
	for _, viewer := range []string{users[0], users[3], users[4]} {
		if _, err = s.SharedContent(ctx, viewer, p.ID, share.ID); err == nil {
			t.Fatal("unselected viewer read shared source")
		}
	}
	port.mu.Lock()
	port.valid = false
	port.mu.Unlock()
	if _, err = s.SharedContent(ctx, users[2], p.ID, share.ID); err == nil {
		t.Fatal("revoked source still accessible")
	}
	port.mu.Lock()
	port.valid = true
	port.mu.Unlock()
	got, err = s.Get(ctx, users[0], p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Cancel(ctx, users[0], p.ID, Command{RequestID: prefix + "_cancel_practice", ExpectedVersion: got.Version}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.SharedContent(ctx, users[2], p.ID, share.ID); err == nil {
		t.Fatal("cancelled practice retained sharing")
	}
	if _, err = s.FeedbackCommand(ctx, users[1], p.ID, draft.ID, "withdraw", Command{RequestID: prefix + "_feedback_withdraw", ExpectedVersion: draft.Version + 1}); err != nil {
		t.Fatal(err)
	}
	if items, err = s.Feedbacks(ctx, users[2], p.ID); err != nil || len(items) != 0 {
		t.Fatal("withdrawn feedback stayed visible to recipient")
	}
	for _, uid := range []string{users[1], users[2]} {
		var retained int
		if err = db.QueryRowContext(ctx, `SELECT count(*) FROM memory_entries WHERE owner_id=? AND (state<>'INVALIDATED' OR content<>'')`, uid).Scan(&retained); err != nil || retained != 0 {
			t.Fatalf("withdrawn feedback retained derived memory: %v", err)
		}
		if err = db.QueryRowContext(ctx, `SELECT count(*) FROM memory_requests WHERE actor_id=? AND CAST(response AS CHAR) LIKE '%feedback-derived-private-copy%'`, uid).Scan(&retained); err != nil || retained != 0 {
			t.Fatalf("withdrawn feedback retained derived receipt: %v", err)
		}
	}
	var oldReceipt string
	if err = db.QueryRowContext(ctx, `SELECT response FROM practice_requests WHERE actor_id=? AND request_id=?`, users[1], prefix+"_feedback_draft").Scan(&oldReceipt); err != nil || strings.Contains(oldReceipt, "解释了同库事务边界") {
		t.Fatal("withdrawn feedback retained plaintext in a request receipt")
	}
	// After deadline, cancellation does not automatically promote. Reopening
	// is a distinct confirmed organizer action that notifies then promotes.
	reopen := create(1, "reopen")
	for i := 1; i <= 2; i++ {
		if _, err = s.Register(ctx, users[i], reopen.ID, Command{RequestID: fmt.Sprintf("%s_reopen_reg_%d", prefix, i), AutoPromote: true}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = db.ExecContext(ctx, `UPDATE practice_sessions SET registration_deadline=DATE_SUB(UTC_TIMESTAMP(6),INTERVAL 1 MINUTE) WHERE id=?`, reopen.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.CancelRegistration(ctx, users[1], reopen.ID, Command{RequestID: prefix + "_reopen_cancel"}); err != nil {
		t.Fatal(err)
	}
	got, err = s.Get(ctx, users[0], reopen.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.ConfirmedCount != 0 {
		t.Fatal("deadline cancellation promoted automatically")
	}
	if _, err = s.Reopen(ctx, users[0], reopen.ID, ReopenInput{Command: Command{RequestID: prefix + "_reopen_confirm", ExpectedVersion: got.Version}, RegistrationDeadline: time.Now().UTC().Add(time.Hour), ConfirmAffected: true}); err != nil {
		t.Fatal(err)
	}
	var status string
	if err = db.QueryRowContext(ctx, `SELECT status FROM practice_registrations WHERE session_id=? AND user_id=?`, reopen.ID, users[2]).Scan(&status); err != nil || status != "CONFIRMED" {
		t.Fatalf("explicit reopening did not promote first waiter: %v", err)
	}
	// Before the deadline, an explicit capacity increase promotes the existing
	// FIFO waitlist in the same transaction and emits the normal promotion event.
	expand := create(1, "expand")
	if _, err = s.Register(ctx, users[1], expand.ID, Command{RequestID: prefix + "_expand_first", AutoPromote: true}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Register(ctx, users[2], expand.ID, Command{RequestID: prefix + "_expand_waiter", AutoPromote: true}); err != nil {
		t.Fatal(err)
	}
	got, err = s.Get(ctx, users[0], expand.ID)
	if err != nil {
		t.Fatal(err)
	}
	var expanded Session
	raw, err := s.Update(ctx, users[0], expand.ID, UpdateInput{
		CreateInput: CreateInput{
			RequestID:            prefix + "_expand_update",
			Title:                got.Title,
			StartsAt:             got.StartsAt,
			EndsAt:               got.EndsAt,
			RegistrationDeadline: got.RegistrationDeadline,
			Capacity:             2,
			Visibility:           got.Visibility,
			ParticipantRole:      got.ParticipantRole,
			Location:             got.Location,
			MeetingURL:           got.MeetingURL,
		},
		ExpectedVersion: got.Version,
		ConfirmAffected: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(raw, &expanded); err != nil {
		t.Fatal(err)
	}
	if expanded.Capacity != 2 || expanded.ConfirmedCount != 2 {
		t.Fatalf("capacity expansion did not fill the new seat: capacity=%d confirmed=%d", expanded.Capacity, expanded.ConfirmedCount)
	}
	if err = db.QueryRowContext(ctx, `SELECT status FROM practice_registrations WHERE session_id=? AND user_id=?`, expand.ID, users[2]).Scan(&status); err != nil || status != "CONFIRMED" {
		t.Fatalf("capacity expansion did not promote FIFO waiter: %v", err)
	}
	var promotedEvents int
	if err = db.QueryRowContext(ctx, `SELECT count(*) FROM platform_outbox WHERE aggregate_id=? AND event_type='PRACTICE_PROMOTED' AND recipient_id=?`, expand.ID, users[2]).Scan(&promotedEvents); err != nil || promotedEvents != 1 {
		t.Fatalf("capacity expansion did not emit one promotion event: count=%d err=%v", promotedEvents, err)
	}
}
