package app

import (
	resumemodule "careerlab/server/internal/modules/resume"
	"database/sql"
	"time"

	accountmodule "careerlab/server/internal/modules/account"
	assessmentmodule "careerlab/server/internal/modules/assessment"
	codingmodule "careerlab/server/internal/modules/coding"
	planmodule "careerlab/server/internal/modules/interview"
)

type User struct {
	ID           string `json:"id"`
	Email        string `json:"email"`
	Name         string `json:"name"`
	PasswordHash string `json:"-"`
}

// userRecord intentionally separates credentials from public User DTOs.
type userRecord = accountmodule.Credential
type Session = accountmodule.Session
type Claim struct {
	ID        string `json:"id"`
	Text      string `json:"text"`
	Anchor    string `json:"anchor"`
	Source    string `json:"source"`
	Confirmed bool   `json:"confirmed"`
}
type Resume struct {
	Type       string                 `json:"type"`
	Analysis   *resumemodule.Analysis `json:"analysis,omitempty"`
	ID         string                 `json:"id"`
	OwnerID    string                 `json:"ownerId"`
	DocumentID string                 `json:"documentId"`
	Name       string                 `json:"name"`
	Version    int                    `json:"version"`
	Text       string                 `json:"text"`
	Hash       string                 `json:"hash"`
	Status     string                 `json:"status"`
	Consent    bool                   `json:"consent"`
	Claims     []Claim                `json:"claims"`
	CreatedAt  time.Time              `json:"createdAt"`
	Deleted    bool                   `json:"deleted"`
}
type Job struct {
	Deleted               bool             `json:"deleted,omitempty"`
	Analysis              *JobAnalysis     `json:"analysis,omitempty"`
	DocumentID            string           `json:"documentId"`
	Deadline              *string          `json:"deadline"`
	StateVersion          int              `json:"stateVersion"`
	Requirements          []JobRequirement `json:"requirements"`
	RequirementsConfirmed bool             `json:"requirementsConfirmed"`
	ID                    string           `json:"id"`
	OwnerID               string           `json:"ownerId"`
	Title                 string           `json:"title"`
	Company               string           `json:"company"`
	JD                    string           `json:"jd"`
	SourceURL             string           `json:"sourceUrl"`
	Version               int              `json:"version"`
	Status                string           `json:"status"`
	CreatedAt             time.Time        `json:"createdAt"`
}
type Question struct {
	RetrievalPackage  *EvidencePackage `json:"retrievalPackage,omitempty"`
	SourceUnavailable bool             `json:"sourceUnavailable,omitempty"`
	ID                string           `json:"id"`
	GroupID           string           `json:"groupId"`
	Text              string           `json:"text"`
	Stage             string           `json:"stage"`
	Kind              string           `json:"kind"`
	EvidenceIDs       []string         `json:"evidenceIds"`
	CreatedAt         time.Time        `json:"createdAt"`
	Answered          bool             `json:"answered"`
}
type Turn struct {
	ID         string    `json:"id"`
	QuestionID string    `json:"questionId"`
	GroupID    string    `json:"groupId"`
	Intent     string    `json:"intent"`
	Text       string    `json:"text"`
	Assisted   bool      `json:"assisted"`
	CreatedAt  time.Time `json:"createdAt"`
}
type Run struct {
	InputVersion     int              `json:"inputVersion,omitempty"`
	RetrievalPackage *EvidencePackage `json:"retrievalPackage,omitempty"`
	ID               string           `json:"id"`
	RequestID        string           `json:"requestId"`
	Status           string           `json:"status"`
	ErrorCode        string           `json:"errorCode,omitempty"`
	CreatedAt        time.Time        `json:"createdAt"`
	ExpiresAt        time.Time        `json:"expiresAt"`
}
type Receipt struct {
	RunID           string           `json:"runId"`
	TurnID          string           `json:"turnId"`
	Version         int              `json:"version"`
	Fingerprint     string           `json:"fingerprint"`
	GenerationError *GenerationIssue `json:"generationError,omitempty"`
}

type GenerationIssue struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}
type Complexity struct {
	Time        string `json:"time"`
	Space       string `json:"space"`
	Explanation string `json:"explanation"`
}
type Interview struct {
	RetrievalPackages        map[string]*EvidencePackage `json:"retrievalPackages,omitempty"`
	AssessmentDependencies   map[string]*EvidencePackage `json:"assessmentDependencies,omitempty"`
	RetrievalInvalidated     bool                        `json:"retrievalInvalidated,omitempty"`
	Deleted                  bool                        `json:"deleted,omitempty"`
	DeletedAt                *time.Time                  `json:"deletedAt,omitempty"`
	Direction                string                      `json:"direction"`
	TargetLevel              string                      `json:"targetLevel"`
	Difficulty               string                      `json:"difficulty"`
	Topics                   []string                    `json:"topics"`
	Assistance               []Assistance                `json:"assistance"`
	PlanProposal             *PlanProposal               `json:"planProposal,omitempty"`
	Plan                     planmodule.Plan             `json:"plan"`
	OriginalMode             string                      `json:"originalMode"`
	ID                       string                      `json:"id"`
	OwnerID                  string                      `json:"ownerId"`
	Version                  int                         `json:"version"`
	Mode                     string                      `json:"mode"`
	Duration                 int                         `json:"duration"`
	QuestionCount            int                         `json:"questionCount"`
	CodingEnabled            bool                        `json:"codingEnabled"`
	ResumeVersionID          string                      `json:"resumeVersionId"`
	JobID                    string                      `json:"jobId"`
	RubricVersion            string                      `json:"rubricVersion"`
	TemplateVersion          string                      `json:"templateVersion"`
	Status                   string                      `json:"status"`
	Stage                    string                      `json:"stage"`
	Consent                  bool                        `json:"consent"`
	Assisted                 bool                        `json:"assisted"`
	Questions                []Question                  `json:"questions"`
	Turns                    []Turn                      `json:"turns"`
	Runs                     map[string]*Run             `json:"runs"`
	Requests                 map[string]Receipt          `json:"requests"`
	CancelledRequests        map[string]bool             `json:"cancelledRequests"`
	ProblemID                string                      `json:"problemId"`
	ProblemVersion           string                      `json:"problemVersion"`
	ProblemSelectionFallback string                      `json:"problemSelectionFallback,omitempty"`
	SelectedSubmissionID     string                      `json:"selectedSubmissionId"`
	SelectedAttemptID        string                      `json:"selectedAttemptId"`
	CodingSkipped            bool                        `json:"codingSkipped"`
	Complexity               Complexity                  `json:"complexity"`
	CreatedAt                time.Time                   `json:"createdAt"`
}
type Attempt = codingmodule.Attempt
type Submission struct {
	Deleted        bool      `json:"deleted,omitempty"`
	ID             string    `json:"id"`
	OwnerID        string    `json:"ownerId"`
	InterviewID    string    `json:"interviewId"`
	RequestID      string    `json:"requestId"`
	Kind           string    `json:"kind"`
	ProblemID      string    `json:"problemId"`
	ProblemVersion string    `json:"problemVersion"`
	Language       string    `json:"language"`
	Code           string    `json:"code"`
	Hash           string    `json:"hash"`
	Attempts       []Attempt `json:"attempts"`
	CreatedAt      time.Time `json:"createdAt"`
}
type Report struct {
	CodingArchive             *assessmentmodule.CodingArchive `json:"codingArchive,omitempty"`
	SourceRedacted            bool                            `json:"sourceRedacted,omitempty"`
	AssessmentID              string                          `json:"assessmentId,omitempty"`
	EvidenceHash              string                          `json:"evidenceHash"`
	PlanHash                  string                          `json:"planHash"`
	SelectedAttemptResultHash string                          `json:"selectedAttemptResultHash,omitempty"`
	SelectedCodeHash          string                          `json:"selectedCodeHash,omitempty"`
	Aggregate                 assessmentmodule.Aggregate      `json:"aggregate"`
	Archives                  []assessmentmodule.GroupArchive `json:"archives"`
	Suggestions               []assessmentmodule.Suggestion   `json:"suggestions"`
	Metadata                  *assessmentmodule.Metadata      `json:"metadata,omitempty"`
	Mode                      string                          `json:"mode"`
	Assisted                  bool                            `json:"assisted"`
	Disclaimer                string                          `json:"disclaimer"`
	ID                        string                          `json:"id"`
	OwnerID                   string                          `json:"ownerId"`
	InterviewID               string                          `json:"interviewId"`
	Version                   int                             `json:"version"`
	Status                    string                          `json:"status"`
	Reason                    string                          `json:"reason"`
	TotalScore                *int                            `json:"totalScore"`
	RubricVersion             string                          `json:"rubricVersion"`
	SelectedSubmissionID      string                          `json:"selectedSubmissionId"`
	SelectedAttemptID         string                          `json:"selectedAttemptId"`
	CreatedAt                 time.Time                       `json:"createdAt"`
}
type Task struct {
	SourceUnavailable  bool      `json:"sourceUnavailable,omitempty"`
	SourceReportID     string    `json:"sourceReportId,omitempty"`
	SourceSuggestionID string    `json:"sourceSuggestionId,omitempty"`
	SourceGroupID      string    `json:"sourceGroupId,omitempty"`
	ID                 string    `json:"id"`
	OwnerID            string    `json:"ownerId"`
	Text               string    `json:"text"`
	InterviewID        string    `json:"interviewId,omitempty"`
	Done               bool      `json:"done"`
	Version            int       `json:"version"`
	CreatedAt          time.Time `json:"createdAt"`
}
type Data struct {
	// Reuse the transaction for catalog reads inside a legacy callback. Borrowing
	// another pool connection while holding the core lock can starve the pool.
	sqlTx               *sql.Tx
	Assessments         map[string]*assessmentmodule.Record   `json:"assessments"`
	SuggestionDecisions map[string]*assessmentmodule.Decision `json:"suggestionDecisions"`
	Users               map[string]userRecord                 `json:"users"`
	Sessions            map[string]Session                    `json:"sessions"`
	RecoveryCodes       map[string]accountmodule.RecoveryCode `json:"recoveryCodes,omitempty"`
	EmailTokens         map[string]accountmodule.EmailToken   `json:"emailTokens,omitempty"`
	Resumes             map[string]*Resume                    `json:"resumes"`
	Jobs                map[string]*Job                       `json:"jobs"`
	Interviews          map[string]*Interview                 `json:"interviews"`
	Submissions         map[string]*Submission                `json:"submissions"`
	Reports             map[string]*Report                    `json:"reports"`
	Tasks               map[string]*Task                      `json:"tasks"`
}

func NewData() Data {
	return Data{Users: map[string]userRecord{}, Sessions: map[string]Session{}, RecoveryCodes: map[string]accountmodule.RecoveryCode{}, EmailTokens: map[string]accountmodule.EmailToken{}, Resumes: map[string]*Resume{}, Jobs: map[string]*Job{}, Interviews: map[string]*Interview{}, Submissions: map[string]*Submission{}, Reports: map[string]*Report{}, Tasks: map[string]*Task{}, Assessments: map[string]*assessmentmodule.Record{}, SuggestionDecisions: map[string]*assessmentmodule.Decision{}}
}
