package memory

import (
	"context"
	"database/sql"
)

// DeleteAccountTx removes every private memory copy on the caller's account
// tombstone transaction. The caller holds platform_core_lock exclusively;
// commandSources holds it shared before receipts, preventing a late insert.
func DeleteAccountTx(ctx context.Context, tx *sql.Tx, owner string) error {
	if tx == nil || owner == "" {
		return fail(400, "INVALID_ACCOUNT", "删除账号需要事务及账号标识")
	}
	for _, query := range []string{
		`DELETE FROM memory_requests WHERE actor_id=?`,
		`DELETE s FROM memory_sources s JOIN memory_entries e ON e.id=s.entry_id WHERE e.owner_id=?`,
		`DELETE FROM memory_entries WHERE owner_id=?`,
		`DELETE FROM memory_summaries WHERE owner_id=?`,
	} {
		if _, err := tx.ExecContext(ctx, query, owner); err != nil {
			return err
		}
	}
	return nil
}
