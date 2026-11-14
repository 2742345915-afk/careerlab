// Package assessment validates reference assessments and deterministically
// aggregates frozen rubric weights. Model judgments remain reference judgments.
package assessment

import (
	planmodule "careerlab/server/internal/modules/interview"
	"time"
)

type Rating struct {
	Level       *int     `json:"level"`
	EvidenceIDs []string `json:"evidenceIds"`
	Rationale   string   `json:"rationale"`
}
type GroupEvaluation struct {
	ReferenceEvidenceIDs []string          `json:"referenceEvidenceIds,omitempty"`
	GroupID              string            `json:"groupId"`
	Dimensions           map[string]Rating `json:"dimensions"`
	Reference            string            `json:"reference"`
	ReferenceKind        string            `json:"referenceKind"`
	ReferenceConditions  string            `json:"referenceConditions"`
	Alternatives         []string          `json:"alternatives"`
	Gaps                 []string          `json:"gaps"`
	Suggestions          []string          `json:"suggestions"`
}
type CodingEvaluation struct {
	ReferenceEvidenceIDs []string          `json:"referenceEvidenceIds,omitempty"`
	SubmissionID         string            `json:"submissionId"`
	AttemptID            string            `json:"attemptId"`
	Dimensions           map[string]Rating `json:"dimensions"`
	Reference            string            `json:"reference"`
	Alternatives         []string          `json:"alternatives"`
	Gaps                 []string          `json:"gaps"`
	Suggestions          []string          `json:"suggestions"`
}
type Metadata struct {
	Model         string `json:"model"`
	PromptVersion string `json:"promptVersion"`
	RubricVersion string `json:"rubricVersion"`
	ParameterHash string `json:"parameterHash"`
}
type Record struct {
	SourceRedacted bool              `json:"sourceRedacted,omitempty"`
	ID             string            `json:"id"`
	OwnerID        string            `json:"ownerId"`
	InterviewID    string            `json:"interviewId"`
	RequestID      string            `json:"requestId"`
	EvidenceHash   string            `json:"evidenceHash"`
	PlanHash       string            `json:"planHash"`
	Metadata       Metadata          `json:"metadata"`
	Groups         []GroupEvaluation `json:"groups"`
	Coding         *CodingEvaluation `json:"coding,omitempty"`
	CreatedAt      time.Time         `json:"createdAt"`
}
type CitationSet map[string]bool
type GroupFacts struct {
	Assigned             bool        `json:"assigned"`
	Answered             bool        `json:"answered"`
	SkippedWithoutAnswer bool        `json:"skippedWithoutAnswer"`
	AllowedEvidence      CitationSet `json:"allowedEvidence"`
}
type CodingFacts struct {
	Enabled          bool
	Skipped          bool
	SubmissionID     string
	AttemptID        string
	EvidenceHash     string
	Trusted          bool
	TestPassedWeight planmodule.Ratio
	AllowedEvidence  CitationSet
}
type Facts struct {
	Plan            planmodule.Plan
	Groups          map[string]GroupFacts
	Coding          CodingFacts
	SourceAvailable bool
}
type GroupScore struct {
	GroupID string           `json:"groupId"`
	Stage   string           `json:"stage"`
	Status  string           `json:"status"`
	Score   *string          `json:"score"`
	Weight  planmodule.Ratio `json:"weight"`
}
type StageScore struct {
	Stage    string           `json:"stage"`
	Complete bool             `json:"complete"`
	Score    *string          `json:"score"`
	Weight   planmodule.Ratio `json:"weight"`
}
type Aggregate struct {
	Groups          []GroupScore `json:"groups"`
	Stages          []StageScore `json:"stages"`
	TotalScore      *int         `json:"totalScore"`
	DetailedScore   *string      `json:"detailedScore"`
	RequiredGroups  int          `json:"requiredGroups"`
	EvaluatedGroups int          `json:"evaluatedGroups"`
	Coverage        string       `json:"coverage"`
	Complete        bool         `json:"complete"`
}
type QuestionSnapshot struct {
	ID          string   `json:"id"`
	Text        string   `json:"text"`
	Kind        string   `json:"kind"`
	Stage       string   `json:"stage"`
	EvidenceIDs []string `json:"evidenceIds"`
}
type AnswerSnapshot struct {
	ID         string `json:"id"`
	QuestionID string `json:"questionId"`
	Intent     string `json:"intent"`
	Text       string `json:"text"`
	Assisted   bool   `json:"assisted"`
}
type GroupArchive struct {
	GroupID    string             `json:"groupId"`
	Target     string             `json:"target"`
	Stage      string             `json:"stage"`
	Questions  []QuestionSnapshot `json:"questions"`
	Answers    []AnswerSnapshot   `json:"answers"`
	Evaluation *GroupEvaluation   `json:"evaluation,omitempty"`
}
type Suggestion struct {
	TaskID  string `json:"taskId,omitempty"`
	ID      string `json:"id"`
	GroupID string `json:"groupId"`
	Text    string `json:"text"`
	Status  string `json:"status"`
}
type Decision struct {
	SourceRedacted bool      `json:"sourceRedacted,omitempty"`
	ID             string    `json:"id"`
	OwnerID        string    `json:"ownerId"`
	ReportID       string    `json:"reportId"`
	SuggestionID   string    `json:"suggestionId"`
	Action         string    `json:"action"`
	TaskID         string    `json:"taskId,omitempty"`
	Text           string    `json:"text,omitempty"`
	CreatedAt      time.Time `json:"createdAt"`
}

type CodingArchive struct {
	SubmissionID        string            `json:"submissionId"`
	AttemptID           string            `json:"attemptId"`
	Code                string            `json:"code"`
	CodeHash            string            `json:"codeHash"`
	Language            string            `json:"language"`
	ProblemVersion      string            `json:"problemVersion"`
	RuntimeVersion      string            `json:"runtimeVersion"`
	TestSetVersion      string            `json:"testSetVersion"`
	ComparatorVersion   string            `json:"comparatorVersion"`
	ResultHash          string            `json:"resultHash"`
	Status              string            `json:"status"`
	UserTimeComplexity  string            `json:"userTimeComplexity"`
	UserSpaceComplexity string            `json:"userSpaceComplexity"`
	UserExplanation     string            `json:"userExplanation"`
	Evaluation          *CodingEvaluation `json:"evaluation,omitempty"`
}
