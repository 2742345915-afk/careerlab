package practice

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"careerlab/server/internal/modules/memory"
	"careerlab/server/internal/platform/outbox"
)

func TestMySQLAccountDeletionCleansPrivateCopiesAndPreservesOtherParticipants(t *testing.T) {
	db := openLifecycleDB(t)
	ctx, stop := context.WithTimeout(context.Background(), 45*time.Second)
	defer stop()
	prefix := outbox.NewID("practice_erasure")
	users := []string{prefix + "_owner", prefix + "_peer", prefix + "_waiter"}
	sessions := []string{}
	t.Cleanup(func() {
		clean, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		for _, id := range sessions {
			for _, q := range []string{`DELETE r FROM practice_share_recipients r JOIN practice_shares s ON s.id=r.share_id WHERE s.session_id=?`, `DELETE FROM practice_shares WHERE session_id=?`, `DELETE FROM practice_feedback WHERE session_id=?`, `DELETE n FROM notification_notifications n JOIN platform_outbox o ON o.event_id=n.event_id WHERE o.aggregate_id=?`, `DELETE i FROM platform_inbox i JOIN platform_outbox o ON o.event_id=i.event_id WHERE o.aggregate_id=?`, `DELETE FROM platform_outbox WHERE aggregate_id=?`, `DELETE FROM practice_registrations WHERE session_id=?`, `DELETE FROM practice_sessions WHERE id=?`} {
				if _, err := db.ExecContext(clean, q, id); err != nil {
					t.Error(err)
				}
			}
		}
		for _, uid := range users {
			for _, q := range []string{`DELETE s FROM memory_sources s JOIN memory_entries m ON m.id=s.entry_id WHERE m.owner_id=?`, `DELETE FROM memory_entries WHERE owner_id=?`, `DELETE FROM memory_summaries WHERE owner_id=?`, `DELETE FROM memory_requests WHERE actor_id=?`, `DELETE FROM practice_requests WHERE actor_id=?`, `DELETE FROM account_users WHERE id=?`} {
				if q == `DELETE FROM account_users WHERE id=?` {
					// Notifications can target another participant after the
					// organizer is erased; remove delivery copies before users.
					if _, err := db.ExecContext(clean, `DELETE FROM notification_notifications WHERE recipient_id=?`, uid); err != nil {
						t.Error(err)
					}
				}
				if _, err := db.ExecContext(clean, q, uid); err != nil {
					t.Error(err)
				}
			}
		}
	})
	for _, uid := range users {
		payload, _ := json.Marshal(map[string]string{"id": uid})
		if _, err := db.ExecContext(ctx, `INSERT INTO account_users(id,email,payload)VALUES(?,?,?)`, uid, uid+"@example.test", payload); err != nil {
			t.Fatal(err)
		}
	}
	service := &Service{Pool: db, Sources: &sourceFixture{owner: users[0], valid: true}}
	create := func(owner, title string, capacity int) Session {
		raw, err := service.Create(ctx, owner, CreateInput{RequestID: outbox.NewID("create"), Title: title, StartsAt: time.Now().UTC().Add(time.Hour), EndsAt: time.Now().UTC().Add(2 * time.Hour), RegistrationDeadline: time.Now().UTC().Add(30 * time.Minute), Capacity: capacity, Visibility: "PUBLIC", Location: "account-private-location", MeetingURL: "https://example.test/account-private-meeting"})
		if err != nil {
			t.Fatal(err)
		}
		var p Session
		if err = json.Unmarshal(raw, &p); err != nil {
			t.Fatal(err)
		}
		sessions = append(sessions, p.ID)
		if _, err = service.Publish(ctx, owner, p.ID, Command{RequestID: outbox.NewID("publish"), ExpectedVersion: p.Version}); err != nil {
			t.Fatal(err)
		}
		return p
	}
	hosted := create(users[0], "account-private-hosted", 3)
	borrowed := create(users[1], "peer-keeps-session", 1)
	for _, item := range []struct {
		id, user string
		wait     bool
	}{{hosted.ID, users[0], false}, {hosted.ID, users[1], false}, {hosted.ID, users[2], false}, {borrowed.ID, users[0], false}, {borrowed.ID, users[2], true}} {
		if _, err := service.Register(ctx, item.user, item.id, Command{RequestID: outbox.NewID("register"), AutoPromote: item.wait}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := service.SetShare(ctx, users[0], hosted.ID, ShareInput{Command: Command{RequestID: outbox.NewID("share")}, SourceKind: "RESUME_VERSION", SourceID: "private-resume-fixture", RecipientIDs: []string{users[1]}, Consent: true}); err != nil {
		t.Fatal(err)
	}
	// Private feedback is available only after the event starts.
	if _, err := db.ExecContext(ctx, `UPDATE practice_sessions SET starts_at=DATE_SUB(UTC_TIMESTAMP(6),INTERVAL 1 MINUTE),registration_deadline=DATE_SUB(UTC_TIMESTAMP(6),INTERVAL 2 MINUTE) WHERE id=?`, hosted.ID); err != nil {
		t.Fatal(err)
	}
	raw, err := service.SaveFeedback(ctx, users[0], hosted.ID, FeedbackInput{Command: Command{RequestID: outbox.NewID("feedback")}, CandidateID: users[1], Strengths: "account-private-feedback"})
	if err != nil {
		t.Fatal(err)
	}
	var feedback Feedback
	json.Unmarshal(raw, &feedback)
	raw, err = service.FeedbackCommand(ctx, users[0], hosted.ID, feedback.ID, "submit", Command{RequestID: outbox.NewID("submit"), ExpectedVersion: feedback.Version})
	if err != nil {
		t.Fatal(err)
	}
	json.Unmarshal(raw, &feedback)
	raw, err = service.SaveFeedback(ctx, users[1], hosted.ID, FeedbackInput{Command: Command{RequestID: outbox.NewID("feedback")}, CandidateID: users[2], Strengths: "peer-keeps-private-feedback"})
	if err != nil {
		t.Fatal(err)
	}
	var unrelated Feedback
	json.Unmarshal(raw, &unrelated)
	mem := &memory.Service{DB: db, Sources: feedbackMemoryPort{service}}
	raw, err = mem.Create(ctx, users[1], memory.Input{RequestID: outbox.NewID("memory"), Category: "HISTORICAL_FEEDBACK", Content: "account-private-derived", Confirmed: true, AllowHistoryReuse: true, Sources: []memory.SourceRef{{Kind: "PRACTICE_FEEDBACK", ID: feedback.ID, Version: feedback.Version}}}, false)
	if err != nil {
		t.Fatal(err)
	}
	var derived memory.Entry
	json.Unmarshal(raw, &derived)
	for _, item := range []struct{ owner, content string }{{users[0], "account-private-memory"}, {users[1], "peer-keeps-memory"}} {
		if _, err = mem.Create(ctx, item.owner, memory.Input{RequestID: outbox.NewID("preference"), Category: "PREFERENCE", Content: item.content, Confirmed: true}, false); err != nil {
			t.Fatal(err)
		}
	}
	var savedEvent outbox.Event
	if err = db.QueryRowContext(ctx, `SELECT event_id,aggregate_id,aggregate_version,event_type,recipient_id,trace_id,payload,created_at FROM platform_outbox WHERE recipient_id=? ORDER BY created_at LIMIT 1`, users[0]).Scan(&savedEvent.ID, &savedEvent.Aggregate, &savedEvent.Version, &savedEvent.Type, &savedEvent.Recipient, &savedEvent.TraceID, &savedEvent.Payload, &savedEvent.CreatedAt); err != nil {
		t.Fatal(err)
	}
	if err = outbox.Deliver(ctx, db, savedEvent); err != nil {
		t.Fatal(err)
	}
	erase := func() *sql.Tx {
		tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
		if err != nil {
			t.Fatal(err)
		}
		var lock int
		if err = tx.QueryRowContext(ctx, `SELECT id FROM platform_core_lock WHERE id=1 FOR UPDATE`).Scan(&lock); err != nil {
			t.Fatal(err)
		}
		if _, err = tx.ExecContext(ctx, `UPDATE account_users SET payload=JSON_SET(payload,'$.deleted',true) WHERE id=?`, users[0]); err != nil {
			t.Fatal(err)
		}
		if err = memory.DeleteAccountTx(ctx, tx, users[0]); err != nil {
			t.Fatal(err)
		}
		if err = DeleteAccountTx(ctx, tx, users[0]); err != nil {
			t.Fatal(err)
		}
		return tx
	}
	tx := erase()
	if err = tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	var text string
	if err = db.QueryRowContext(ctx, `SELECT strengths FROM practice_feedback WHERE id=?`, feedback.ID).Scan(&text); err != nil || text != "account-private-feedback" {
		t.Fatalf("rollback lost private original: %v", err)
	}
	tx = erase()
	// A delayed source-free write must wait behind the tombstone and be denied
	// when the erasure commits, rather than re-creating plaintext afterwards.
	late := make(chan error, 1)
	started := make(chan struct{})
	go func() {
		close(started)
		_, err := mem.Create(ctx, users[0], memory.Input{RequestID: outbox.NewID("late"), Category: "PREFERENCE", Content: "late-account-private", Confirmed: true}, false)
		late <- err
	}()
	<-started
	select {
	case err := <-late:
		t.Fatalf("late write passed exclusive deletion transaction: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err = <-late; err == nil {
		t.Fatal("late memory recreated deleted content")
	}
	for _, q := range []string{`SELECT COUNT(*) FROM memory_entries WHERE owner_id=?`, `SELECT COUNT(*) FROM memory_requests WHERE actor_id=?`, `SELECT COUNT(*) FROM practice_requests WHERE actor_id=?`, `SELECT COUNT(*) FROM practice_shares WHERE owner_id=?`, `SELECT COUNT(*) FROM practice_registrations WHERE user_id=?`, `SELECT COUNT(*) FROM practice_feedback WHERE author_id=? OR candidate_id=?`, `SELECT COUNT(*) FROM platform_outbox WHERE recipient_id=?`, `SELECT COUNT(*) FROM notification_notifications WHERE recipient_id=?`} {
		var count int
		args := []any{users[0]}
		if q == `SELECT COUNT(*) FROM practice_feedback WHERE author_id=? OR candidate_id=?` {
			args = append(args, users[0])
		}
		if err = db.QueryRowContext(ctx, q, args...).Scan(&count); err != nil || count != 0 {
			t.Fatalf("owned copies remain (%s): %d %v", q, count, err)
		}
	}
	if err = db.QueryRowContext(ctx, `SELECT title FROM practice_sessions WHERE id=?`, borrowed.ID).Scan(&text); err != nil || text != "peer-keeps-session" {
		t.Fatalf("unrelated session modified: %v", err)
	}
	var status, location, meeting string
	if err = db.QueryRowContext(ctx, `SELECT status,location,meeting_url FROM practice_sessions WHERE id=?`, hosted.ID).Scan(&status, &location, &meeting); err != nil || status != "CANCELLED" || location != "" || meeting != "" {
		t.Fatalf("hosted session not closed/redacted: %v", err)
	}
	if err = db.QueryRowContext(ctx, `SELECT status FROM practice_registrations WHERE session_id=? AND user_id=?`, borrowed.ID, users[2]).Scan(&status); err != nil || status != "CONFIRMED" {
		t.Fatalf("freed seat not safely promoted: %v", err)
	}
	if err = db.QueryRowContext(ctx, `SELECT content FROM memory_entries WHERE id=?`, derived.ID).Scan(&text); err != nil || text != "" {
		t.Fatalf("other participant derivative retained deleted feedback: %v", err)
	}
	if err = db.QueryRowContext(ctx, `SELECT strengths FROM practice_feedback WHERE id=?`, unrelated.ID).Scan(&text); err != nil || text != "peer-keeps-private-feedback" {
		t.Fatalf("peer feedback lost: %v", err)
	}
	var count int
	if err = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM platform_outbox WHERE aggregate_id=? AND event_type='PRACTICE_CANCELLED' AND recipient_id<>?`, hosted.ID, users[0]).Scan(&count); err != nil || count != 2 {
		t.Fatalf("cancellation notifications not atomic: %d %v", count, err)
	}
	if err = outbox.Deliver(ctx, db, savedEvent); !errors.Is(err, outbox.ErrInvalidEvent) {
		t.Fatalf("deleted event unexpectedly reusable: %v", err)
	}
	if _, err = service.Create(ctx, users[0], CreateInput{RequestID: fmt.Sprintf("%s_late", prefix)}); err == nil {
		t.Fatal("late practice accepted")
	}
}
