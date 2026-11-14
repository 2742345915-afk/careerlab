package outbox

import (
	"context"
	"database/sql"
	"errors"
)

// DeleteRecipientTx removes owned delivery copies, not other recipients'
// events. Account deletion holds the core lock; Deliver takes it shared.
func DeleteRecipientTx(ctx context.Context, tx *sql.Tx, owner string) error {
	if tx == nil || owner == "" {
		return errors.New("account deletion transaction and recipient required")
	}
	for _, query := range []string{
		`DELETE FROM notification_notifications WHERE recipient_id=?`,
		`DELETE i FROM platform_inbox i JOIN platform_outbox o ON o.event_id=i.event_id WHERE o.recipient_id=?`,
		`DELETE f FROM platform_consumer_failures f JOIN platform_outbox o ON o.event_id=f.event_id WHERE o.recipient_id=?`,
		`DELETE FROM platform_outbox WHERE recipient_id=?`,
	} {
		if _, err := tx.ExecContext(ctx, query, owner); err != nil {
			return err
		}
	}
	return nil
}
