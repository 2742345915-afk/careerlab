package knowledge

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

func nowUTC() time.Time { return time.Now().UTC() }
func Chunks(body string) []string {
	r := []rune(body)
	items := []string{}
	for start := 0; start < len(r); {
		end := start + 1200
		if end > len(r) {
			end = len(r)
		}
		items = append(items, string(r[start:end]))
		if end == len(r) {
			break
		}
		start = end - 160
	}
	return items
}

type IndexWorker struct{ DB *sql.DB }

func (w *IndexWorker) Run(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		if ctx.Err() != nil {
			return
		}
		w.CleanupOne(ctx)
		for n := 0; n < 4; n++ {
			worked, _ := w.ProcessOne(ctx)
			if !worked {
				break
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// CleanupOne clears withdrawn public content, import copies and chunks while
// retaining version/hash/permission audit metadata. No private user files exist
// in this module. Failure leaves the job FAILED for explicit operator retry.
func (w *IndexWorker) CleanupOne(parent context.Context) (worked bool, operationErr error) {
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	var id string
	defer func() {
		if operationErr != nil && id != "" {
			recordCtx, recordCancel := context.WithTimeout(context.WithoutCancel(parent), 3*time.Second)
			defer recordCancel()
			w.DB.ExecContext(recordCtx, `UPDATE knowledge_cleanup_jobs SET state='FAILED' WHERE source_id=? AND state='READY'`, id)
		}
	}()
	err := w.DB.QueryRowContext(ctx, `SELECT source_id FROM knowledge_cleanup_jobs WHERE state='READY' ORDER BY requested_at LIMIT 1`).Scan(&id)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	tx, err := w.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	source, err := loadSource(ctx, tx, id, true)
	if err != nil {
		return true, err
	}
	if source.State != "WITHDRAWN" {
		return true, errors.New("cleanup source is not withdrawn")
	}
	if _, err = tx.ExecContext(ctx, `DELETE c FROM knowledge_chunks c JOIN knowledge_versions v ON v.id=c.version_id JOIN knowledge_documents d ON d.id=v.document_id WHERE d.source_id=?`, id); err != nil {
		return true, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE knowledge_versions v JOIN knowledge_documents d ON d.id=v.document_id SET v.title='已撤回资料',v.body='[来源已删除]',v.rights_statement='[来源已撤回]',v.discussion='',v.tags=JSON_ARRAY(),v.review_note='',v.review_status='WITHDRAWN',v.index_status='NOT_BUILT' WHERE d.source_id=?`, id); err != nil {
		return true, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE knowledge_import_rows SET input_data=NULL WHERE JSON_UNQUOTE(JSON_EXTRACT(input_data,'$.sourceId'))=?`, id); err != nil {
		return true, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE knowledge_index_jobs j JOIN knowledge_versions v ON v.id=j.version_id JOIN knowledge_documents d ON d.id=v.document_id SET j.state='FAILED',j.last_error='SOURCE_WITHDRAWN',j.lease_until=NULL WHERE d.source_id=?`, id); err != nil {
		return true, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE knowledge_cleanup_jobs SET state='DONE',completed_at=UTC_TIMESTAMP(6) WHERE source_id=?`, id); err != nil {
		return true, err
	}
	if err = tx.Commit(); err != nil {
		return true, err
	}
	return true, nil
}

// ProcessOne is bounded and holds no DB transaction while chunking. Its final
// transaction rechecks source authorization and current version under locks.
func (w *IndexWorker) ProcessOne(ctx context.Context) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	tx, err := w.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	// If a process died on its last allowed attempt, expiry must become a
	// visible terminal failure. Such a job cannot be claimed again by the
	// bounded attempts<3 query and must not remain BUILDING forever.
	if _, err = tx.ExecContext(ctx, `UPDATE knowledge_index_jobs j JOIN knowledge_versions v ON v.id=j.version_id SET j.state='FAILED',j.lease_until=NULL,j.last_error='INDEX_ATTEMPTS_EXHAUSTED',v.index_status=IF(v.review_status='APPROVED','FAILED',v.index_status) WHERE j.state='RUNNING' AND j.lease_until<UTC_TIMESTAMP(6) AND j.attempts>=3`); err != nil {
		return false, err
	}
	var id string
	var attempts int
	err = tx.QueryRowContext(ctx, `SELECT version_id,attempts FROM knowledge_index_jobs WHERE ((state='READY' AND available_at<=UTC_TIMESTAMP(6)) OR (state='RUNNING' AND lease_until<UTC_TIMESTAMP(6))) AND attempts<3 ORDER BY available_at LIMIT 1 FOR UPDATE SKIP LOCKED`).Scan(&id, &attempts)
	if err == sql.ErrNoRows {
		return false, tx.Commit()
	}
	if err != nil {
		return false, err
	}
	attempts++
	if _, err = tx.ExecContext(ctx, `UPDATE knowledge_index_jobs SET state='RUNNING',attempts=?,lease_until=DATE_ADD(UTC_TIMESTAMP(6),INTERVAL 30 SECOND) WHERE version_id=?`, attempts, id); err != nil {
		return false, err
	}
	if err = tx.Commit(); err != nil {
		return false, err
	}
	v, err := loadVersion(ctx, w.DB, id, false)
	if err == nil {
		err = w.commitChunks(ctx, v, Chunks(v.Body))
	}
	if err != nil {
		state := "READY"
		indexState := "BUILDING"
		if attempts >= 3 {
			state = "FAILED"
			indexState = "FAILED"
		}
		backoff := attempts * attempts
		_, saveErr := w.DB.ExecContext(ctx, `UPDATE knowledge_index_jobs SET state=?,available_at=DATE_ADD(UTC_TIMESTAMP(6),INTERVAL ? SECOND),lease_until=NULL,last_error='INDEX_FAILED' WHERE version_id=? AND state='RUNNING'`, state, backoff, id)
		if saveErr == nil {
			_, saveErr = w.DB.ExecContext(ctx, `UPDATE knowledge_versions SET index_status=? WHERE id=? AND review_status='APPROVED'`, indexState, id)
		}
		if saveErr != nil {
			return true, saveErr
		}
		return true, err
	}
	return true, nil
}

func (w *IndexWorker) commitChunks(ctx context.Context, snapshot Version, chunks []string) error {
	tx, err := w.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	source, err := loadSource(ctx, tx, snapshot.SourceID, true)
	if err != nil {
		return err
	}
	v, err := loadVersion(ctx, tx, snapshot.ID, true)
	if err != nil {
		return err
	}
	if !sourceValid(source, nowUTC()) || v.Version != v.CurrentVersion || v.DocumentState != "ACTIVE" || v.ReviewStatus != "APPROVED" || v.Hash != snapshot.Hash || v.Revision != snapshot.Revision {
		if _, err = tx.ExecContext(ctx, `UPDATE knowledge_index_jobs SET state='FAILED',lease_until=NULL,last_error='STALE_OR_WITHDRAWN' WHERE version_id=?`, v.ID); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE knowledge_versions SET index_status='NOT_BUILT' WHERE id=?`, v.ID); err != nil {
			return err
		}
		return tx.Commit()
	}
	if len(chunks) == 0 {
		return errors.New("empty chunk set")
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM knowledge_chunks WHERE version_id=?`, v.ID); err != nil {
		return err
	}
	for ordinal, body := range chunks {
		if _, err = tx.ExecContext(ctx, `INSERT INTO knowledge_chunks(id,version_id,ordinal,body) VALUES(?,?,?,?)`, ID("chunk"), v.ID, ordinal, body); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE knowledge_versions SET index_status='READY' WHERE id=?`, v.ID); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE knowledge_index_jobs SET state='DONE',lease_until=NULL,last_error='' WHERE version_id=?`, v.ID); err != nil {
		return err
	}
	return tx.Commit()
}
