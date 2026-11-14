// Package coding owns execution protocol versions and durable isolated-Judge
// dispatch. User code is data throughout this process.
package coding

import "time"

type Summary struct {
	PassedCount int   `json:"passedCount"`
	TotalCount  int   `json:"totalCount"`
	TimeMS      int64 `json:"timeMs"`
	MemoryKiB   int64 `json:"memoryKiB"`
}

type Attempt struct {
	ID                string     `json:"id"`
	RequestID         string     `json:"requestId"`
	Status            string     `json:"status"`
	ErrorCode         string     `json:"errorCode,omitempty"`
	Message           string     `json:"message,omitempty"`
	RuntimeVersion    string     `json:"runtimeVersion"`
	TestSetVersion    string     `json:"testSetVersion"`
	ComparatorVersion string     `json:"comparatorVersion"`
	CreatedAt         time.Time  `json:"createdAt"`
	CompletedAt       *time.Time `json:"completedAt,omitempty"`
	ResultHash        string     `json:"resultHash,omitempty"`
	Summary           *Summary   `json:"summary,omitempty"`
}

type submission struct {
	ID             string `json:"id"`
	OwnerID        string `json:"ownerId"`
	InterviewID    string `json:"interviewId"`
	Kind           string `json:"kind"`
	ProblemID      string `json:"problemId"`
	ProblemVersion string `json:"problemVersion"`
	Language       string `json:"language"`
	Code           string `json:"code"`
	Hash           string `json:"hash"`
}
