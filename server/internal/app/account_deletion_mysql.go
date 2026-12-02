package app

import (
	"context"
	"database/sql"
	"sort"

	"careerlab/server/internal/modules/admin"
	"careerlab/server/internal/modules/documentfile"
	"careerlab/server/internal/modules/memory"
	"careerlab/server/internal/modules/modelcredential"
	"careerlab/server/internal/modules/practice"
)

// All modules clear private copies on the exact transaction that revokes the
// credential and sessions. A failed hook rolls back every source tombstone.
func writeAccountDeletions(ctx context.Context, tx *sql.Tx, before, after Data) error {
	owners := []string{}
	for key, old := range before.Users {
		if current, ok := after.Users[key]; ok && !old.Deleted && current.Deleted {
			owners = append(owners, key)
		}
	}
	sort.Strings(owners)
	for _, owner := range owners {
		if err := modelcredential.DeleteAccountTx(ctx, tx, owner); err != nil {
			return err
		}
		if err := documentfile.DeleteAccountTx(ctx, tx, owner); err != nil {
			return err
		}
		if err := memory.DeleteAccountTx(ctx, tx, owner); err != nil {
			return err
		}
		if err := practice.DeleteAccountTx(ctx, tx, owner); err != nil {
			return err
		}
		if err := admin.DeleteAccountTx(ctx, tx, owner); err != nil {
			return err
		}
	}
	return nil
}
