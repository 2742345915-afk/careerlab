package app

import (
	"context"
	"database/sql"
	"errors"

	"careerlab/server/internal/modules/memory"
	coredb "careerlab/server/internal/platform/mysql/sqlc"
)

// ValidateMemorySourcesTx shares the source owner's existing transaction lock.
// Source mutation takes it exclusively before touching any core/private rows;
// memory takes it for share before its receipt lock. It never opens another
// connection or asks the legacy unit of work to reacquire its own lock.
func (s *Server) ValidateMemorySourcesTx(ctx context.Context, tx *sql.Tx, owner string, refs []memory.SourceRef) error {
	if len(refs) == 0 {
		return nil
	}
	var lockID int
	if err := tx.QueryRowContext(ctx, `SELECT id FROM platform_core_lock WHERE id=1 FOR SHARE`).Scan(&lockID); err != nil {
		return err
	}
	d, err := readCore(ctx, tx, coredb.New(tx))
	if err != nil {
		return err
	}
	d.sqlTx = tx
	if err = maskRetrievalDependencies(ctx, &d); err != nil {
		return err
	}
	for _, ref := range refs {
		switch ref.Kind {
		case "RESUME_VERSION":
			v, err := ownedResume(&d, owner, ref.ID)
			if err != nil {
				return err
			}
			if !v.Consent || v.Version != ref.Version {
				return errors.New("source unavailable")
			}
		case "INTERVIEW":
			i, err := ownedInterview(&d, owner, ref.ID)
			if err != nil {
				return err
			}
			if ref.Version < 1 || ref.Version > i.Version {
				return errors.New("source version unavailable")
			}
			if err = ensureSources(&d, i); err != nil {
				return err
			}
			if ref.TurnID != "" {
				found := false
				for _, turn := range i.Turns {
					found = found || turn.ID == ref.TurnID
				}
				if !found {
					return errors.New("source turn unavailable")
				}
			}
		default:
			return errors.New("unsupported memory source")
		}
	}
	return nil
}
