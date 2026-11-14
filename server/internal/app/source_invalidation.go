package app

import (
	"context"
	"database/sql"
	"sort"

	codingmodule "careerlab/server/internal/modules/coding"
	"careerlab/server/internal/modules/documentfile"
	"careerlab/server/internal/modules/memory"
	"careerlab/server/internal/modules/practice"
)

// writeSourceInvalidations runs on the source owner's write transaction. A
// model-consent withdrawal clears model-derived memory but does not withdraw
// independent practice-sharing consent. Deleting the source revokes both.
func writeSourceInvalidations(ctx context.Context, tx *sql.Tx, before, after Data) error {
	resumeIDs := []string{}
	for key, old := range before.Resumes {
		current := after.Resumes[key]
		if current != nil && ((!old.Deleted && current.Deleted) || (old.Consent && !current.Consent)) {
			resumeIDs = append(resumeIDs, key)
		}
	}
	sort.Strings(resumeIDs)
	interviews := map[string]bool{}
	for _, key := range resumeIDs {
		current := after.Resumes[key]
		if err := memory.InvalidateSourceTx(ctx, tx, current.OwnerID, "RESUME_VERSION", key); err != nil {
			return err
		}
		for interviewID, interview := range after.Interviews {
			if interview.ResumeVersionID == key {
				interviews[interviewID] = true
			}
		}
		if current.Deleted {
			if err := documentfile.DeleteSourceTx(ctx, tx, current.OwnerID, key); err != nil {
				return err
			}
			if err := practice.InvalidateSourceSharesTx(ctx, tx, current.OwnerID, "RESUME_VERSION", key); err != nil {
				return err
			}
		}
	}
	for key, old := range before.Interviews {
		if current := after.Interviews[key]; current != nil && ((old.Consent && !current.Consent) || (!old.Deleted && current.Deleted)) {
			interviews[key] = true
			if current.Deleted && !old.Deleted {
				if err := codingmodule.CancelInterviewTx(ctx, tx, current.OwnerID, key); err != nil {
					return err
				}
				if err := practice.InvalidateSourceSharesTx(ctx, tx, current.OwnerID, "INTERVIEW", key); err != nil {
					return err
				}
			}
		}
	}
	interviewIDs := []string{}
	for key := range interviews {
		interviewIDs = append(interviewIDs, key)
	}
	sort.Strings(interviewIDs)
	for _, key := range interviewIDs {
		if err := memory.InvalidateSourceTx(ctx, tx, after.Interviews[key].OwnerID, "INTERVIEW", key); err != nil {
			return err
		}
	}
	return nil
}
