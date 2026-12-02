package knowledge

import (
	"careerlab/server/internal/modules/retrieval"
	"context"
	"database/sql"
	"errors"
	"time"
)

// Dense jobs are durable tombstones: provider deletion is retried even after
// the SQL chunk has been removed or a source has been withdrawn.
type DenseWorker struct {
	DB    *sql.DB
	Dense *retrieval.Dense
}

const denseAuthorized = `d.state='ACTIVE' AND s.state='ACTIVE' AND s.allow_storage=TRUE AND s.allow_model=TRUE AND v.allow_model=TRUE AND (s.valid_from IS NULL OR s.valid_from<=UTC_TIMESTAMP(6)) AND (s.valid_until IS NULL OR s.valid_until>UTC_TIMESTAMP(6)) AND v.version=d.current_version AND v.review_status='APPROVED' AND v.index_status='READY'`
const denseJoins = ` FROM knowledge_chunks c JOIN knowledge_versions v ON v.id=c.version_id JOIN knowledge_documents d ON d.id=v.document_id JOIN knowledge_sources s ON s.id=d.source_id `

func (w *DenseWorker) Run(ctx context.Context) error {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		if ctx.Err() != nil {
			return nil
		}
		_, _ = w.ProcessOne(ctx)
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}
func (w *DenseWorker) ProcessOne(parent context.Context) (bool, error) {
	ctx, cancel := context.WithTimeout(parent, 12*time.Second)
	defer cancel()
	// Only reconcile this worker's vector space. A second deployment may own a
	// different profile; deleting its jobs here would make rolling migrations
	// race and remove otherwise valid vectors.
	rows, err := w.DB.QueryContext(ctx, `SELECT j.chunk_id,j.profile FROM knowledge_dense_jobs j LEFT JOIN knowledge_chunks c ON c.id=j.chunk_id LEFT JOIN knowledge_versions v ON v.id=c.version_id LEFT JOIN knowledge_documents d ON d.id=v.document_id LEFT JOIN knowledge_sources s ON s.id=d.source_id WHERE j.profile=? AND (c.id IS NULL OR NOT (`+denseAuthorized+`)) AND (j.lease_until IS NULL OR j.lease_until<UTC_TIMESTAMP(6)) LIMIT 32`, w.Dense.Profile())
	if err != nil {
		return false, err
	}
	type tombstone struct{ id, profile string }
	dead := []tombstone{}
	for rows.Next() {
		var x tombstone
		if err = rows.Scan(&x.id, &x.profile); err != nil {
			rows.Close()
			return false, err
		}
		dead = append(dead, x)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return false, err
	}
	for _, x := range dead {
		adapter := *w.Dense
		adapter.Collection = x.profile
		if err = adapter.Delete(ctx, []string{x.id}); err != nil {
			return true, err
		}
		if _, err = w.DB.ExecContext(ctx, `DELETE FROM knowledge_dense_jobs WHERE chunk_id=? AND profile=? AND (lease_until IS NULL OR lease_until<UTC_TIMESTAMP(6))`, x.id, x.profile); err != nil {
			return true, err
		}
	}
	_, err = w.DB.ExecContext(ctx, `INSERT IGNORE INTO knowledge_dense_jobs(chunk_id,profile) SELECT c.id,?`+denseJoins+` WHERE `+denseAuthorized+` AND NOT EXISTS(SELECT 1 FROM knowledge_dense_jobs j WHERE j.chunk_id=c.id AND j.profile=?) ORDER BY c.id LIMIT 32`, w.Dense.Profile(), w.Dense.Profile())
	if err != nil {
		return false, err
	}
	tx, err := w.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `UPDATE knowledge_dense_jobs SET state='FAILED',lease_until=NULL,lease_token=NULL,last_error='ATTEMPTS_EXHAUSTED' WHERE state='RUNNING' AND attempts>=3 AND lease_until<UTC_TIMESTAMP(6)`); err != nil {
		return false, err
	}
	var id string
	var attempts int
	err = tx.QueryRowContext(ctx, `SELECT chunk_id,attempts FROM knowledge_dense_jobs WHERE profile=? AND attempts<3 AND ((state='READY' AND available_at<=UTC_TIMESTAMP(6)) OR (state='RUNNING' AND lease_until<UTC_TIMESTAMP(6))) ORDER BY available_at,chunk_id LIMIT 1 FOR UPDATE SKIP LOCKED`, w.Dense.Profile()).Scan(&id, &attempts)
	if errors.Is(err, sql.ErrNoRows) {
		return len(dead) > 0, tx.Commit()
	}
	if err != nil {
		return false, err
	}
	token := ID("dense")
	attempts++
	if _, err = tx.ExecContext(ctx, `UPDATE knowledge_dense_jobs SET state='RUNNING',attempts=?,lease_token=?,lease_until=DATE_ADD(UTC_TIMESTAMP(6),INTERVAL 30 SECOND) WHERE chunk_id=? AND profile=?`, attempts, token, id, w.Dense.Profile()); err != nil {
		return false, err
	}
	if err = tx.Commit(); err != nil {
		return false, err
	}
	operationErr := w.index(ctx, id, token)
	if operationErr != nil {
		state := "READY"
		if attempts >= 3 || retrieval.PermanentProviderError(operationErr) {
			state = "FAILED"
		}
		saveCtx, saveCancel := context.WithTimeout(context.WithoutCancel(parent), 2*time.Second)
		defer saveCancel()
		_, saveErr := w.DB.ExecContext(saveCtx, `UPDATE knowledge_dense_jobs SET state=?,available_at=DATE_ADD(UTC_TIMESTAMP(6),INTERVAL ? SECOND),lease_until=NULL,lease_token=NULL,last_error='DENSE_INDEX_FAILED' WHERE chunk_id=? AND profile=? AND lease_token=?`, state, attempts*attempts, id, w.Dense.Profile(), token)
		if saveErr != nil {
			return true, saveErr
		}
	}
	return true, operationErr
}
func (w *DenseWorker) index(ctx context.Context, id, token string) error {
	var body, source, version string
	err := w.DB.QueryRowContext(ctx, `SELECT c.body,s.id,v.id`+denseJoins+` WHERE `+denseAuthorized+` AND c.id=?`, id).Scan(&body, &source, &version)
	if err != nil {
		return err
	}
	if err = w.Dense.Ensure(ctx); err != nil {
		return err
	}
	vectors, err := w.Dense.Embed(ctx, []string{body})
	if err != nil {
		return err
	}
	tx, err := w.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = loadSource(ctx, tx, source, true); err != nil {
		return err
	}
	var valid int
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*)`+denseJoins+` JOIN knowledge_dense_jobs j ON j.chunk_id=c.id WHERE `+denseAuthorized+` AND c.id=? AND j.profile=? AND j.lease_token=? AND j.state='RUNNING' AND j.lease_until>UTC_TIMESTAMP(6)`, id, w.Dense.Profile(), token).Scan(&valid); err != nil {
		return err
	}
	if valid != 1 {
		return errors.New("dense source or lease changed")
	}
	if err = w.Dense.Upsert(ctx, id, source, version, vectors[0]); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE knowledge_dense_jobs SET state='DONE',last_error='',lease_until=NULL,lease_token=NULL WHERE chunk_id=? AND profile=? AND lease_token=?`, id, w.Dense.Profile(), token); err != nil {
		return err
	}
	return tx.Commit()
}
