package bootstrap

import (
	"context"
	"database/sql"
	"sort"

	"careerlab/server/internal/modules/memory"
)

// Lock core source authorization before collaboration sources and private
// receipts. The module that owns each source performs its own validation.
func (p sourcePort) ValidateMemorySourcesTx(ctx context.Context, tx *sql.Tx, owner string, refs []memory.SourceRef) error {
	core := []memory.SourceRef{}
	feedback := []memory.SourceRef{}
	for _, ref := range refs {
		if ref.Kind == "PRACTICE_FEEDBACK" {
			feedback = append(feedback, ref)
		} else {
			core = append(core, ref)
		}
	}
	if err := p.api.ValidateMemorySourcesTx(ctx, tx, owner, core); err != nil {
		return err
	}
	sort.Slice(feedback, func(i, j int) bool { return feedback[i].ID < feedback[j].ID })
	for _, ref := range feedback {
		if err := p.practice.ValidateFeedbackSourceTx(ctx, tx, owner, ref.ID, ref.Version); err != nil {
			return err
		}
	}
	return nil
}
