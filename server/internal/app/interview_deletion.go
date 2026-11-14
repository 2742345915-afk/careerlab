package app

import (
	"net/http"
	"time"

	assessmentmodule "careerlab/server/internal/modules/assessment"
)

func (s *Server) interviewDeletionRoutes() {
	s.route("DELETE /api/v1/interviews/{id}", true, false, func(w http.ResponseWriter, r *http.Request, d *Data, u userRecord) (any, error) {
		// The deletion receipt remains available to the owner for safe retry;
		// every ordinary read and model-context path rejects this tombstone.
		i := d.Interviews[r.PathValue("id")]
		if i == nil || i.OwnerID != u.ID {
			return nil, fail(404, "NOT_FOUND", "记录不存在或无权访问")
		}
		var input struct {
			ExpectedVersion int
			Confirm         bool
		}
		if err := decode(w, r, &input); err != nil {
			return nil, err
		}
		if !input.Confirm {
			return nil, fail(400, "DELETION_CONFIRMATION_REQUIRED", "请明确确认删除本场题答、代码、报告、摘要和关联待办")
		}
		if !i.Deleted {
			if err := expected(i, input.ExpectedVersion); err != nil {
				return nil, err
			}
			deleteInterview(d, i, time.Now().UTC())
		}
		return map[string]any{"id": i.ID, "status": "DELETED", "deletedAt": i.DeletedAt, "accessRevoked": true, "onlineTextCleared": true, "cascade": []string{"questions", "answers", "assistance", "code", "executionResults", "reports", "suggestions", "tasks", "memory"}}, nil
	})
}

func visibleReport(d *Data, report *Report) bool {
	i := d.Interviews[report.InterviewID]
	return i != nil && !i.Deleted
}

// deleteInterview intentionally keeps only identifying/version metadata. This
// is the single permitted privacy mutation of immutable answer/code/report
// history; it cannot be used to edit an answer or revise a business score.
func deleteInterview(d *Data, i *Interview, at time.Time) {
	i.Deleted = true
	i.DeletedAt = &at
	i.Consent = false
	i.Status = "DELETED"
	i.Version++
	i.Questions = []Question{}
	i.Turns = []Turn{}
	i.Assistance = []Assistance{}
	i.Complexity = Complexity{}
	i.PlanProposal = nil
	for n := range i.Plan.Slots {
		i.Plan.Slots[n].Target = ""
	}
	i.Requests = map[string]Receipt{}
	i.CancelledRequests = map[string]bool{}
	for _, run := range i.Runs {
		run.Status = "CANCELLED"
		run.ErrorCode = "INTERVIEW_DELETED"
	}
	for _, submission := range d.Submissions {
		if submission.InterviewID != i.ID {
			continue
		}
		submission.Deleted = true
		submission.Code = ""
		for n := range submission.Attempts {
			attempt := &submission.Attempts[n]
			attempt.Status = "SYSTEM_ERROR"
			attempt.ErrorCode = "INTERVIEW_DELETED"
			attempt.Message = ""
			attempt.Summary = nil
			attempt.CompletedAt = &at
		}
	}
	reports := map[string]bool{}
	for _, report := range d.Reports {
		if report.InterviewID == i.ID {
			deleteReportText(report)
			reports[report.ID] = true
		}
	}
	for _, record := range d.Assessments {
		if record.InterviewID == i.ID {
			record.SourceRedacted = true
			record.Groups = []assessmentmodule.GroupEvaluation{}
			record.Coding = nil
		}
	}
	for _, decision := range d.SuggestionDecisions {
		if reports[decision.ReportID] {
			decision.SourceRedacted = true
			decision.Text = ""
		}
	}
	for key, task := range d.Tasks {
		if task.InterviewID == i.ID || reports[task.SourceReportID] {
			delete(d.Tasks, key)
		}
	}
}

func deleteReportText(report *Report) {
	report.SourceRedacted = true
	report.Status = "DELETED"
	report.Reason = "INTERVIEW_DELETED"
	report.TotalScore = nil
	report.Aggregate = assessmentmodule.Aggregate{}
	report.Archives = []assessmentmodule.GroupArchive{}
	report.CodingArchive = nil
	report.Suggestions = []assessmentmodule.Suggestion{}
}

func permittedReportDeletion(d Data, before, after *Report) bool {
	i := d.Interviews[after.InterviewID]
	if i == nil || !i.Deleted {
		return false
	}
	copy := *before
	deleteReportText(&copy)
	return equalJSON(copy, *after)
}

func permittedSubmissionDeletion(d Data, before, after Submission) bool {
	i := d.Interviews[after.InterviewID]
	if i == nil || !i.Deleted {
		return false
	}
	before.Code = ""
	before.Deleted = true
	return equalJSON(before, after)
}
