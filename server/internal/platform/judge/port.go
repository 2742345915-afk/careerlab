// Package judge defines the isolated execution boundary. No implementation in
// this business process compiles or executes candidate code.
package judge

import "context"

type Limits struct {
	CPUTimeMS   int  `json:"cpuTimeMs"`
	WallTimeMS  int  `json:"wallTimeMs"`
	MemoryKiB   int  `json:"memoryKiB"`
	Processes   int  `json:"processes"`
	FilesBytes  int  `json:"filesBytes"`
	OutputBytes int  `json:"outputBytes"`
	Network     bool `json:"network"`
}

type Test struct {
	Input    []int `json:"input"`
	Expected int   `json:"expected"`
}

// ExecutionSpec is server-only. Driver, tests and expected results must never be
// embedded in public submission responses, SSE or model context.
type ExecutionSpec struct {
	AttemptID         string `json:"attemptId"`
	IdempotencyKey    string `json:"idempotencyKey"`
	ProblemID         string `json:"problemId"`
	ProblemVersion    string `json:"problemVersion"`
	ProtocolVersion   string `json:"protocolVersion"`
	Language          string `json:"language"`
	Code              string `json:"code"`
	CodeHash          string `json:"codeHash"`
	Kind              string `json:"kind"`
	RuntimeVersion    string `json:"runtimeVersion"`
	TestSetVersion    string `json:"testSetVersion"`
	ComparatorVersion string `json:"comparatorVersion"`
	Driver            string `json:"driver"`
	Tests             []Test `json:"tests"`
	Limits            Limits `json:"limits"`
}

type Result struct {
	AttemptID         string `json:"attemptId"`
	State             string `json:"state"`
	Outcome           string `json:"outcome,omitempty"`
	CodeHash          string `json:"codeHash"`
	RuntimeVersion    string `json:"runtimeVersion"`
	TestSetVersion    string `json:"testSetVersion"`
	ComparatorVersion string `json:"comparatorVersion"`
	PassedCount       int    `json:"passedCount"`
	TotalCount        int    `json:"totalCount"`
	TimeMS            int64  `json:"timeMs"`
	MemoryKiB         int64  `json:"memoryKiB"`
	ResultHash        string `json:"resultHash,omitempty"`
}

// Port gateways must isolate execution, restrict resources/network/files and
// deduplicate Submit by IdempotencyKey. An accepted token must survive restarts.
// These are deployment obligations, not guarantees provided by the HTTP client.
type Port interface {
	Submit(context.Context, ExecutionSpec) (string, error)
	Status(context.Context, string) (Result, error)
}
