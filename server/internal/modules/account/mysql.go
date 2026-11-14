package account

import (
	"context"
	"database/sql"
	"errors"
)

// RequireActiveTx serializes a module's accepted write with account deletion.
// The transitional core unit of work takes this same lock exclusively before
// writing the credential tombstone and clearing private data. Call this before
// locking module receipts or rows, and retain the transaction through commit.
// Identity is established by HTTP Authenticate; absent rows are allowed only
// for existing isolated module fixtures and never grant a public session.
func RequireActiveTx(ctx context.Context, tx *sql.Tx, owner string) error {
	if tx == nil || owner == "" {
		return ErrUnauthenticated
	}
	var lock int
	if err := tx.QueryRowContext(ctx, `SELECT id FROM platform_core_lock WHERE id=1 FOR SHARE`).Scan(&lock); err != nil {
		return err
	}
	var deleted bool
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(JSON_EXTRACT(payload,'$.deleted')=true,false) FROM account_users WHERE id=? FOR SHARE`, owner).Scan(&deleted)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if deleted {
		return ErrUnauthenticated
	}
	return nil
}
