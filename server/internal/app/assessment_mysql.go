package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	assessmentmodule "careerlab/server/internal/modules/assessment"
)

func readAssessmentState(ctx context.Context, tx *sql.Tx, d *Data) error {
	rows, err := tx.QueryContext(ctx, `SELECT id,payload FROM assessment_records`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id string
		var data []byte
		if err = rows.Scan(&id, &data); err != nil {
			rows.Close()
			return err
		}
		var record assessmentmodule.Record
		if err = json.Unmarshal(data, &record); err != nil {
			rows.Close()
			return err
		}
		d.Assessments[id] = &record
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	rows, err = tx.QueryContext(ctx, `SELECT id,payload FROM assessment_suggestion_decisions`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var data []byte
		if err = rows.Scan(&id, &data); err != nil {
			return err
		}
		var decision assessmentmodule.Decision
		if err = json.Unmarshal(data, &decision); err != nil {
			return err
		}
		d.SuggestionDecisions[id] = &decision
	}
	return rows.Err()
}

func writeAssessmentState(ctx context.Context, tx *sql.Tx, before, after Data) error {
	if len(after.Assessments) < len(before.Assessments) || len(after.SuggestionDecisions) < len(before.SuggestionDecisions) {
		return errors.New("assessment history cannot be silently deleted")
	}
	for id, record := range after.Assessments {
		if old := before.Assessments[id]; old != nil {
			if equalJSON(old, record) {
				continue
			}
			if !permittedAssessmentRedaction(old, record) {
				return errors.New("assessment evidence is immutable; create a revision")
			}
			data, err := json.Marshal(record)
			if err != nil {
				return err
			}
			if _, err = tx.ExecContext(ctx, `UPDATE assessment_records SET payload=? WHERE id=?`, data, id); err != nil {
				return err
			}
			continue
		}
		data, err := json.Marshal(record)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO assessment_records(id,interview_id,owner_id,request_id,evidence_hash,plan_hash,payload) VALUES(?,?,?,?,?,?,?)`, record.ID, record.InterviewID, record.OwnerID, record.RequestID, record.EvidenceHash, record.PlanHash, data); err != nil {
			return err
		}
	}
	for id, decision := range after.SuggestionDecisions {
		if old := before.SuggestionDecisions[id]; old != nil {
			if equalJSON(old, decision) {
				continue
			}
			expected := *old
			expected.SourceRedacted = true
			expected.Text = ""
			if !equalJSON(expected, *decision) {
				return errors.New("suggestion decision is immutable")
			}
			data, err := json.Marshal(decision)
			if err != nil {
				return err
			}
			if _, err = tx.ExecContext(ctx, `UPDATE assessment_suggestion_decisions SET payload=? WHERE id=?`, data, id); err != nil {
				return err
			}
			continue
		}
		data, err := json.Marshal(decision)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO assessment_suggestion_decisions(id,report_id,owner_id,suggestion_id,action,task_id,payload) VALUES(?,?,?,?,?,?,?)`, decision.ID, decision.ReportID, decision.OwnerID, decision.SuggestionID, decision.Action, optionalText(decision.TaskID), data); err != nil {
			return err
		}
	}
	return nil
}
