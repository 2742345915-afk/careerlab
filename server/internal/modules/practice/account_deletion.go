package practice

import (
	"context"
	"database/sql"

	"careerlab/server/internal/modules/memory"
	"careerlab/server/internal/platform/outbox"
)

// DeleteAccountTx is called only within the exclusive core tombstone unit of
// work. Other participants retain their own unrelated records; shared events
// close safely and cancellation/promotion notifications commit atomically.
func DeleteAccountTx(ctx context.Context, tx *sql.Tx, ownerID string) error {
	if tx == nil || ownerID == "" {
		return fail(400, "INVALID_ACCOUNT", "删除账号需要事务及账号标识")
	}
	rows, err := tx.QueryContext(ctx, `SELECT id FROM practice_sessions WHERE organizer_id=? OR EXISTS(SELECT 1 FROM practice_registrations r WHERE r.session_id=practice_sessions.id AND r.user_id=?) ORDER BY id`, ownerID, ownerID)
	if err != nil {
		return err
	}
	ids := []string{}
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return err
	}
	for _, id := range ids {
		p, err := loadSession(ctx, tx, id, true)
		if err != nil {
			return err
		}
		// Redact all cached aggregate copies, including other actors' old receipts
		// that could otherwise replay a private title, link or membership list.
		if _, err = tx.ExecContext(ctx, `UPDATE practice_requests SET response=JSON_OBJECT('state','ACCOUNT_DELETED') WHERE JSON_UNQUOTE(JSON_EXTRACT(response,'$.id'))=? OR JSON_UNQUOTE(JSON_EXTRACT(response,'$.sessionId'))=?`, id, id); err != nil {
			return err
		}
		if p.OrganizerID == ownerID {
			active := p.Status != "CANCELLED" && p.Status != "FINISHED"
			recipients := []string{}
			if active {
				rr, err := tx.QueryContext(ctx, `SELECT user_id FROM practice_registrations WHERE session_id=? AND user_id<>? AND status IN ('CONFIRMED','WAITLISTED') ORDER BY user_id`, id, ownerID)
				if err != nil {
					return err
				}
				for rr.Next() {
					var uid string
					if err = rr.Scan(&uid); err != nil {
						rr.Close()
						return err
					}
					recipients = append(recipients, uid)
				}
				rr.Close()
				if err = rr.Err(); err != nil {
					return err
				}
			}
			p.Version++
			if _, err = tx.ExecContext(ctx, `UPDATE practice_sessions SET status='CANCELLED',title='已注销账号的活动',participant_role='',location='',meeting_url='',visibility='PRIVATE',request_id=CONCAT('deleted-',id),version=? WHERE id=?`, p.Version, id); err != nil {
				return err
			}
			if _, err = tx.ExecContext(ctx, `UPDATE practice_registrations SET status='CANCELLED',version=version+1,updated_at=UTC_TIMESTAMP(6) WHERE session_id=? AND status IN ('CONFIRMED','WAITLISTED')`, id); err != nil {
				return err
			}
			if _, err = tx.ExecContext(ctx, `UPDATE practice_shares SET status='REVOKED',version=version+1,revoked_at=UTC_TIMESTAMP(6) WHERE session_id=? AND status='ACTIVE'`, id); err != nil {
				return err
			}
			for _, uid := range recipients {
				if err = event(ctx, tx, uid, "PRACTICE_CANCELLED", id, p.Version); err != nil {
					return err
				}
			}
		} else {
			var status string
			if err = tx.QueryRowContext(ctx, `SELECT status FROM practice_registrations WHERE session_id=? AND user_id=?`, id, ownerID).Scan(&status); err != nil {
				return err
			}
			if _, err = tx.ExecContext(ctx, `DELETE FROM practice_registrations WHERE session_id=? AND user_id=?`, id, ownerID); err != nil {
				return err
			}
			p.Version++
			if _, err = tx.ExecContext(ctx, `UPDATE practice_sessions SET version=? WHERE id=?`, p.Version, id); err != nil {
				return err
			}
			if status == "CONFIRMED" && p.Status == "PUBLISHED" && p.RegistrationDeadline.After(now()) {
				if err = promote(ctx, tx, p); err != nil {
					return err
				}
			}
		}
	}
	// Feedback belongs to both participants: erase content about the removed
	// account, and invalidate both parties' opted-in derivatives before deletion.
	rows, err = tx.QueryContext(ctx, `SELECT id,author_id,candidate_id FROM practice_feedback WHERE author_id=? OR candidate_id=? ORDER BY id FOR UPDATE`, ownerID, ownerID)
	if err != nil {
		return err
	}
	type dependency struct{ id, author, candidate string }
	feedback := []dependency{}
	for rows.Next() {
		var f dependency
		if err = rows.Scan(&f.id, &f.author, &f.candidate); err != nil {
			rows.Close()
			return err
		}
		feedback = append(feedback, f)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return err
	}
	for _, f := range feedback {
		for _, uid := range []string{f.author, f.candidate} {
			if err = memory.InvalidateSourceTx(ctx, tx, uid, "PRACTICE_FEEDBACK", f.id); err != nil {
				return err
			}
		}
		if _, err = tx.ExecContext(ctx, `UPDATE practice_requests SET response=JSON_OBJECT('state','ACCOUNT_DELETED') WHERE JSON_UNQUOTE(JSON_EXTRACT(response,'$.id'))=?`, f.id); err != nil {
			return err
		}
	}
	for _, q := range []struct {
		query string
		args  []any
	}{
		{`DELETE FROM practice_feedback WHERE author_id=? OR candidate_id=?`, []any{ownerID, ownerID}},
		{`UPDATE practice_requests SET response=JSON_OBJECT('state','ACCOUNT_DELETED') WHERE JSON_UNQUOTE(JSON_EXTRACT(response,'$.ownerId'))=? OR JSON_CONTAINS(JSON_EXTRACT(response,'$.recipientIds'),JSON_QUOTE(?))`, []any{ownerID, ownerID}},
		{`DELETE r FROM practice_share_recipients r JOIN practice_shares s ON s.id=r.share_id WHERE s.owner_id=? OR r.recipient_id=?`, []any{ownerID, ownerID}},
		{`DELETE FROM practice_shares WHERE owner_id=?`, []any{ownerID}},
		{`DELETE FROM practice_registrations WHERE user_id=?`, []any{ownerID}},
		{`UPDATE practice_registrations SET attendance_recorded_by=NULL,attendance_recorded_at=NULL WHERE attendance_recorded_by=?`, []any{ownerID}},
		{`DELETE FROM practice_requests WHERE actor_id=?`, []any{ownerID}},
	} {
		if _, err = tx.ExecContext(ctx, q.query, q.args...); err != nil {
			return err
		}
	}
	return outbox.DeleteRecipientTx(ctx, tx, ownerID)
}
