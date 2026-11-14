package app

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	assessmentmodule "careerlab/server/internal/modules/assessment"
	codingmodule "careerlab/server/internal/modules/coding"
	planmodule "careerlab/server/internal/modules/interview"
)

func assessmentFacts(d *Data, i *Interview) (assessmentmodule.Facts, string, *Submission, *Attempt) {
	facts := assessmentmodule.Facts{Plan: i.Plan, Groups: map[string]assessmentmodule.GroupFacts{}, SourceAvailable: !i.RetrievalInvalidated}
	common := assessmentmodule.CitationSet{}
	if i.ResumeVersionID != "" {
		v := d.Resumes[i.ResumeVersionID]
		if v == nil || v.Deleted {
			facts.SourceAvailable = false
		} else {
			common[v.ID] = true
			for _, claim := range v.Claims {
				if claim.Confirmed {
					common[claim.ID] = true
				}
			}
		}
	}
	if i.JobID != "" {
		common[i.JobID] = true
	}
	for _, slot := range i.Plan.Slots {
		fact := assessmentmodule.GroupFacts{AllowedEvidence: assessmentmodule.CitationSet{}}
		for id := range common {
			fact.AllowedEvidence[id] = true
		}
		hasSubstance, skipped := false, false
		for _, q := range i.Questions {
			if q.GroupID == slot.ID {
				fact.AllowedEvidence[q.ID] = true
				if q.Kind == "MAIN" {
					fact.Assigned = true
				}
			}
		}
		for _, turn := range i.Turns {
			if turn.GroupID == slot.ID {
				fact.Answered = true
				fact.AllowedEvidence[turn.ID] = true
				if turn.Intent == "ANSWER" && strings.TrimSpace(turn.Text) != "" {
					hasSubstance = true
				}
				if turn.Intent == "SKIP" {
					skipped = true
				}
			}
		}
		fact.SkippedWithoutAnswer = skipped && !hasSubstance
		facts.Groups[slot.ID] = fact
	}
	facts.Coding = assessmentmodule.CodingFacts{Enabled: i.CodingEnabled, Skipped: i.CodingSkipped, SubmissionID: i.SelectedSubmissionID, AttemptID: i.SelectedAttemptID, AllowedEvidence: assessmentmodule.CitationSet{}}
	var sub *Submission
	var attempt *Attempt
	if i.SelectedSubmissionID != "" {
		sub = d.Submissions[i.SelectedSubmissionID]
		if sub != nil && sub.OwnerID == i.OwnerID && sub.InterviewID == i.ID {
			facts.Coding.AllowedEvidence[sub.ID] = true
			for n := range sub.Attempts {
				if sub.Attempts[n].ID == i.SelectedAttemptID {
					copy := sub.Attempts[n]
					attempt = &copy
					break
				}
			}
		}
	}
	if attempt != nil {
		facts.Coding.AllowedEvidence[attempt.ID] = true
		facts.Coding.EvidenceHash = attempt.ResultHash
		if attempt.Summary != nil && len(attempt.ResultHash) == 64 && attempt.TestSetVersion == codingmodule.FormalTestSet && attempt.ComparatorVersion == codingmodule.ComparatorVersion && oneOf(attempt.Status, "PASSED", "WRONG_ANSWER", "COMPILE_ERROR", "RUNTIME_ERROR", "TIME_LIMIT", "MEMORY_LIMIT", "OUTPUT_LIMIT") && attempt.Summary.TotalCount > 0 && attempt.Summary.PassedCount >= 0 && attempt.Summary.PassedCount <= attempt.Summary.TotalCount {
			facts.Coding.Trusted = true
			facts.Coding.TestPassedWeight = planmodule.Ratio{Numerator: int64(attempt.Summary.PassedCount), Denominator: int64(attempt.Summary.TotalCount)}
		}
	}
	// The hash covers exactly the stable facts given to a report/evaluation,
	// including the explicitly selected execution result, never a later attempt.
	evidence := struct {
		InterviewID            string
		Version                int
		PlanHash, Mode         string
		Assisted               bool
		Questions              []Question
		Turns                  []Turn
		Complexity             Complexity
		SourceAvailable        bool
		SubmissionID, CodeHash string
		Attempt                *Attempt
	}{InterviewID: i.ID, Version: i.Version, PlanHash: i.Plan.Hash, Mode: i.Mode, Assisted: i.Assisted, Questions: i.Questions, Turns: i.Turns, Complexity: i.Complexity, SourceAvailable: facts.SourceAvailable, Attempt: attempt}
	if sub != nil {
		evidence.SubmissionID = sub.ID
		evidence.CodeHash = sub.Hash
	}
	encoded, _ := json.Marshal(evidence)
	return facts, digest(string(encoded)), sub, attempt
}

func (s *Server) assessmentRoutes() {
	s.route("GET /api/v1/internal/interviews/{id}/assessment-context", true, true, func(w http.ResponseWriter, r *http.Request, d *Data, u userRecord) (any, error) {
		i, err := ownedInterview(d, u.ID, r.PathValue("id"))
		if err != nil {
			return nil, err
		}
		if i.Status != "COMPLETED" {
			return nil, fail(409, "INTERVIEW_NOT_COMPLETED", "请先完成面试")
		}
		if err = ensureSources(d, i); err != nil {
			return nil, err
		}
		facts, hash, sub, attempt := assessmentFacts(d, i)
		out := map[string]any{"interview": i, "evidenceHash": hash, "planHash": i.Plan.Hash, "groupEvidence": facts.Groups, "selectedSubmission": sub, "selectedAttempt": attempt, "disclaimer": "本次练习参考分，非录取判断"}
		if err := contextEvidence(r.Context(), d, i, "REVIEW", out); err != nil {
			return nil, err
		}
		if requestID := r.URL.Query().Get("requestId"); requestID != "" && len(requestID) <= 128 {
			for _, record := range d.Assessments {
				if record.OwnerID == u.ID && record.InterviewID == i.ID && record.RequestID == requestID && !record.SourceRedacted {
					out["savedAssessment"] = record
					for _, report := range d.Reports {
						if report.AssessmentID == record.ID {
							out["savedReport"] = reportView(d, report)
							break
						}
					}
					break
				}
			}
		}
		return out, nil
	})
	s.route("POST /api/v1/internal/interviews/{id}/assessments", true, true, func(w http.ResponseWriter, r *http.Request, d *Data, u userRecord) (any, error) {
		i, err := ownedInterview(d, u.ID, r.PathValue("id"))
		if err != nil {
			return nil, err
		}
		if i.Status != "COMPLETED" {
			return nil, fail(409, "INTERVIEW_NOT_COMPLETED", "请先完成面试")
		}
		if err = ensureSources(d, i); err != nil {
			return nil, err
		}
		var input struct {
			RequestID, EvidenceHash, PlanHash string
			ExpectedVersion                   int
			Metadata                          assessmentmodule.Metadata
			Groups                            []assessmentmodule.GroupEvaluation
			Coding                            *assessmentmodule.CodingEvaluation
		}
		if err = decode(w, r, &input); err != nil {
			return nil, err
		}
		if err = requestID(input.RequestID); err != nil {
			return nil, err
		}
		record := &assessmentmodule.Record{OwnerID: u.ID, InterviewID: i.ID, RequestID: input.RequestID, EvidenceHash: input.EvidenceHash, PlanHash: input.PlanHash, Metadata: input.Metadata, Groups: input.Groups, Coding: input.Coding}
		for _, existing := range d.Assessments {
			if existing.InterviewID == i.ID && existing.RequestID == input.RequestID {
				left := *existing
				left.ID = ""
				left.CreatedAt = time.Time{}
				if equalJSON(left, *record) {
					return existing, nil
				}
				return nil, fail(409, "IDEMPOTENCY_CONFLICT", "评价请求标识已用于不同内容")
			}
		}
		if err = expected(i, input.ExpectedVersion); err != nil {
			return nil, err
		}
		facts, hash, _, _ := assessmentFacts(d, i)
		if input.EvidenceHash != hash {
			return nil, fail(409, "EVIDENCE_CHANGED", "评价依据发生变化，请重新读取固定证据")
		}
		p, public, err := validateContextEvidence(r.Context(), d, i, "REVIEW")
		if err != nil {
			return nil, err
		}
		checkReferences := func(ids []string) error {
			if len(ids) > 12 {
				return fail(400, "INVALID_EVIDENCE", "技术参考引用最多12项")
			}
			for _, id := range ids {
				if !public[id] {
					return fail(400, "INVALID_EVIDENCE", "技术参考引用不在本次授权检索证据包")
				}
			}
			return nil
		}
		for _, g := range record.Groups {
			if err = checkReferences(g.ReferenceEvidenceIDs); err != nil {
				return nil, err
			}
		}
		if record.Coding != nil {
			if err = checkReferences(record.Coding.ReferenceEvidenceIDs); err != nil {
				return nil, err
			}
		}
		if err = assessmentmodule.ValidateRecord(*record, facts); err != nil {
			return nil, fail(400, "INVALID_ASSESSMENT", err.Error())
		}
		record.ID = id("assessment")
		record.CreatedAt = time.Now().UTC()
		if d.Assessments == nil {
			d.Assessments = map[string]*assessmentmodule.Record{}
		}
		d.Assessments[record.ID] = record
		if i.AssessmentDependencies == nil {
			i.AssessmentDependencies = map[string]*EvidencePackage{}
		}
		i.AssessmentDependencies[record.ID] = p
		return withStatus(http.StatusCreated, record), nil
	})
	s.route("GET /api/v1/reports/{id}", false, false, func(w http.ResponseWriter, r *http.Request, d *Data, u userRecord) (any, error) {
		report := d.Reports[r.PathValue("id")]
		if report == nil || report.OwnerID != u.ID || !visibleReport(d, report) {
			return nil, fail(404, "NOT_FOUND", "报告不存在或无权访问")
		}
		return reportView(d, report), nil
	})
	s.route("POST /api/v1/reports/{id}/suggestions/{suggestionId}", true, false, func(w http.ResponseWriter, r *http.Request, d *Data, u userRecord) (any, error) {
		report := d.Reports[r.PathValue("id")]
		if report == nil || report.OwnerID != u.ID || !visibleReport(d, report) {
			return nil, fail(404, "NOT_FOUND", "报告不存在或无权访问")
		}
		if report.SourceRedacted {
			return nil, fail(409, "SOURCE_DELETED", "报告来源已删除，不能接受派生建议")
		}
		var input struct{ Action, Text string }
		if err := decode(w, r, &input); err != nil {
			return nil, err
		}
		if !oneOf(input.Action, "ACCEPT", "IGNORE") {
			return nil, fail(400, "INVALID_ACTION", "请选择接受或忽略")
		}
		var suggestion *assessmentmodule.Suggestion
		for n := range report.Suggestions {
			if report.Suggestions[n].ID == r.PathValue("suggestionId") {
				copy := report.Suggestions[n]
				suggestion = &copy
				break
			}
		}
		if suggestion == nil {
			return nil, fail(404, "NOT_FOUND", "建议不存在")
		}
		text := strings.TrimSpace(input.Text)
		if text == "" {
			text = suggestion.Text
		}
		if len([]rune(text)) > 500 {
			return nil, fail(400, "INVALID_TASK", "改进动作最多500字符")
		}
		for _, decision := range d.SuggestionDecisions {
			if decision.ReportID == report.ID && decision.SuggestionID == suggestion.ID {
				if decision.Action == input.Action && (input.Action == "IGNORE" || decision.Text == text) {
					return decision, nil
				}
				return nil, fail(409, "SUGGESTION_ALREADY_DECIDED", "此建议已确认处理")
			}
		}
		decision := &assessmentmodule.Decision{ID: id("decision"), OwnerID: u.ID, ReportID: report.ID, SuggestionID: suggestion.ID, Action: input.Action, CreatedAt: time.Now().UTC()}
		if input.Action == "ACCEPT" {
			task := &Task{ID: id("task"), OwnerID: u.ID, InterviewID: report.InterviewID, Text: text, Version: 1, CreatedAt: time.Now().UTC(), SourceReportID: report.ID, SourceSuggestionID: suggestion.ID, SourceGroupID: suggestion.GroupID}
			d.Tasks[task.ID] = task
			decision.TaskID = task.ID
			decision.Text = text
		}
		if d.SuggestionDecisions == nil {
			d.SuggestionDecisions = map[string]*assessmentmodule.Decision{}
		}
		d.SuggestionDecisions[decision.ID] = decision
		return withStatus(http.StatusCreated, decision), nil
	})
}

func buildReport(d *Data, i *Interview, selectedAssessmentID string) (*Report, error) {
	facts, evidenceHash, sub, attempt := assessmentFacts(d, i)
	var record *assessmentmodule.Record
	if selectedAssessmentID != "" {
		record = d.Assessments[selectedAssessmentID]
		if record == nil || record.OwnerID != i.OwnerID || record.InterviewID != i.ID || record.EvidenceHash != evidenceHash || record.SourceRedacted {
			return nil, fail(409, "ASSESSMENT_EVIDENCE_CHANGED", "所选评价不对应当前固定证据")
		}
	}
	for _, candidate := range d.Assessments {
		if selectedAssessmentID == "" && candidate.InterviewID == i.ID && candidate.EvidenceHash == evidenceHash && !candidate.SourceRedacted && (record == nil || candidate.CreatedAt.After(record.CreatedAt)) {
			record = candidate
		}
	}
	aggregate, err := assessmentmodule.AggregateScores(facts, record)
	if err != nil && i.Plan.Hash != "" {
		return nil, err
	}
	assessmentID := ""
	if record != nil {
		assessmentID = record.ID
	}
	version := 1
	for _, existing := range d.Reports {
		if existing.InterviewID != i.ID {
			continue
		}
		if existing.Version >= version {
			version = existing.Version + 1
		}
		if existing.EvidenceHash == evidenceHash && existing.AssessmentID == assessmentID {
			return existing, nil
		}
	}
	reason := "MODEL_ASSESSMENT_NOT_CONFIGURED"
	if record != nil {
		reason = "REQUIRED_ASSESSMENTS_INCOMPLETE"
	}
	if i.Plan.Hash == "" {
		reason = "PLAN_NOT_FROZEN"
	}
	status := "PENDING_EVIDENCE"
	if !facts.SourceAvailable {
		reason = "SOURCE_DELETED"
	} else if mainCount(i) < i.QuestionCount {
		reason = "REQUIRED_QUESTION_GROUPS_INCOMPLETE"
	} else if i.CodingEnabled && !i.CodingSkipped && !facts.Coding.Trusted {
		reason = "JUDGE_EVIDENCE_UNAVAILABLE"
	}
	if aggregate.Complete {
		status = "READY"
		reason = ""
	}
	report := &Report{ID: id("report"), OwnerID: i.OwnerID, InterviewID: i.ID, Version: version, Status: status, Reason: reason, TotalScore: aggregate.TotalScore, RubricVersion: i.RubricVersion, SelectedSubmissionID: i.SelectedSubmissionID, SelectedAttemptID: i.SelectedAttemptID, CreatedAt: time.Now().UTC(), AssessmentID: assessmentID, EvidenceHash: evidenceHash, PlanHash: i.Plan.Hash, Aggregate: aggregate, Archives: []assessmentmodule.GroupArchive{}, Suggestions: []assessmentmodule.Suggestion{}, Mode: i.Mode, Assisted: i.Assisted, Disclaimer: "本次练习参考分，非录取判断；不同岗位、模式、难度和规则版本不直接比较"}
	if i.OriginalMode == "FORMAL" && i.Assisted {
		report.Mode = "MIXED"
	}
	if sub != nil {
		report.SelectedCodeHash = sub.Hash
	}
	if attempt != nil {
		report.SelectedAttemptResultHash = attempt.ResultHash
		if sub != nil {
			report.CodingArchive = &assessmentmodule.CodingArchive{SubmissionID: sub.ID, AttemptID: attempt.ID, Code: sub.Code, CodeHash: sub.Hash, Language: sub.Language, ProblemVersion: sub.ProblemVersion, RuntimeVersion: attempt.RuntimeVersion, TestSetVersion: attempt.TestSetVersion, ComparatorVersion: attempt.ComparatorVersion, ResultHash: attempt.ResultHash, Status: attempt.Status, UserTimeComplexity: i.Complexity.Time, UserSpaceComplexity: i.Complexity.Space, UserExplanation: i.Complexity.Explanation}
		}
	}
	evals := map[string]assessmentmodule.GroupEvaluation{}
	if record != nil {
		metadata := record.Metadata
		report.Metadata = &metadata
		for _, group := range record.Groups {
			evals[group.GroupID] = group
		}
	}
	for _, slot := range i.Plan.Slots {
		archive := assessmentmodule.GroupArchive{GroupID: slot.ID, Target: slot.Target, Stage: slot.Stage, Questions: []assessmentmodule.QuestionSnapshot{}, Answers: []assessmentmodule.AnswerSnapshot{}}
		for _, q := range i.Questions {
			if q.GroupID == slot.ID {
				archive.Questions = append(archive.Questions, assessmentmodule.QuestionSnapshot{ID: q.ID, Text: q.Text, Kind: q.Kind, Stage: q.Stage, EvidenceIDs: q.EvidenceIDs})
			}
		}
		for _, turn := range i.Turns {
			if turn.GroupID == slot.ID {
				archive.Answers = append(archive.Answers, assessmentmodule.AnswerSnapshot{ID: turn.ID, QuestionID: turn.QuestionID, Intent: turn.Intent, Text: turn.Text, Assisted: turn.Assisted})
			}
		}
		if evaluation, ok := evals[slot.ID]; ok {
			copy := evaluation
			archive.Evaluation = &copy
			for _, text := range evaluation.Suggestions {
				report.Suggestions = append(report.Suggestions, assessmentmodule.Suggestion{ID: id("suggestion"), GroupID: slot.ID, Text: text, Status: "DRAFT"})
			}
		}
		report.Archives = append(report.Archives, archive)
	}
	if record != nil && record.Coding != nil {
		if report.CodingArchive != nil {
			evaluation := *record.Coding
			report.CodingArchive.Evaluation = &evaluation
		}
		for _, text := range record.Coding.Suggestions {
			report.Suggestions = append(report.Suggestions, assessmentmodule.Suggestion{ID: id("suggestion"), GroupID: "CODING", Text: text, Status: "DRAFT"})
		}
	}
	if !facts.SourceAvailable {
		redactReport(report)
	}
	return report, nil
}

func redactReport(report *Report) {
	report.SourceRedacted = true
	report.Status = "PENDING_EVIDENCE"
	report.Reason = "SOURCE_DELETED"
	report.TotalScore = nil
	report.Aggregate.TotalScore = nil
	report.Aggregate.DetailedScore = nil
	report.Aggregate.Complete = false
	report.Aggregate.EvaluatedGroups = 0
	report.Aggregate.Coverage = "0.00"
	report.Suggestions = []assessmentmodule.Suggestion{}
	if report.CodingArchive != nil {
		report.CodingArchive.Evaluation = nil
	}
	for n := range report.Aggregate.Groups {
		report.Aggregate.Groups[n].Score = nil
		report.Aggregate.Groups[n].Status = "SOURCE_DELETED"
	}
	for n := range report.Aggregate.Stages {
		report.Aggregate.Stages[n].Complete = false
		report.Aggregate.Stages[n].Score = nil
	}
	for n := range report.Archives {
		report.Archives[n].Evaluation = nil
		for q := range report.Archives[n].Questions {
			report.Archives[n].Questions[q].Text = "来源已删除，相关问题内容已遮蔽"
			report.Archives[n].Questions[q].EvidenceIDs = []string{}
		}
	}
}
func redactAssessments(d *Data, interviewID string) {
	if i := d.Interviews[interviewID]; i != nil && i.Deleted {
		return
	}
	reports := map[string]bool{}
	for _, report := range d.Reports {
		if report.InterviewID == interviewID {
			redactReport(report)
			reports[report.ID] = true
		}
	}
	for _, task := range d.Tasks {
		if reports[task.SourceReportID] && !task.SourceUnavailable {
			task.SourceUnavailable = true
			task.Text = "来源已删除，请重新确认练习目标"
			task.Version++
		}
	}
	for _, decision := range d.SuggestionDecisions {
		if reports[decision.ReportID] {
			decision.SourceRedacted = true
			decision.Text = ""
		}
	}
	for _, record := range d.Assessments {
		if record.InterviewID == interviewID {
			record.SourceRedacted = true
			record.Groups = []assessmentmodule.GroupEvaluation{}
			record.Coding = nil
		}
	}
}

// Only deterministic source redaction may change an archived revision. Normal
// reassessment and new evidence always create new immutable records/reports.
func permittedReportRedaction(before, after *Report) bool {
	copyJSON, _ := json.Marshal(before)
	var expected Report
	json.Unmarshal(copyJSON, &expected)
	redactReport(&expected)
	return equalJSON(expected, *after)
}
func permittedAssessmentRedaction(before, after *assessmentmodule.Record) bool {
	copy := *before
	copy.SourceRedacted = true
	copy.Groups = []assessmentmodule.GroupEvaluation{}
	copy.Coding = nil
	return equalJSON(copy, *after)
}

func reportView(d *Data, report *Report) *Report {
	encoded, _ := json.Marshal(report)
	var out Report
	json.Unmarshal(encoded, &out)
	for n := range out.Suggestions {
		for _, decision := range d.SuggestionDecisions {
			if decision.ReportID == report.ID && decision.SuggestionID == out.Suggestions[n].ID {
				out.Suggestions[n].Status = "IGNORED"
				if decision.Action == "ACCEPT" {
					out.Suggestions[n].Status = "ACCEPTED"
					out.Suggestions[n].TaskID = decision.TaskID
				}
			}
		}
	}
	return &out
}
