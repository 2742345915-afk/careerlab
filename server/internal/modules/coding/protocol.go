package coding

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"time"

	"careerlab/server/internal/modules/codingprotocol"
	"careerlab/server/internal/platform/judge"
)

const (
	OriginalProblem   = "original-missing-integer"
	ProblemVersion    = "problem-v1"
	SampleTestSet     = "missing-integer-sample-v1"
	FormalTestSet     = "missing-integer-formal-v1"
	ComparatorVersion = codingprotocol.ComparatorIntegerExact
)

func newID(prefix string) string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return prefix + "_" + hex.EncodeToString(b)
}

func sourceHash(code string) string {
	hash := sha256.Sum256([]byte(code))
	return hex.EncodeToString(hash[:])
}

func (s *Service) RuntimeVersions() map[string]string {
	return map[string]string{"GO": s.options.GoRuntimeVersion, "JAVASCRIPT": s.options.JavaScriptRuntimeVersion}
}

func (s *Service) NewAttempt(requestID, language, kind string) Attempt {
	return s.NewAttemptForProblem(requestID, language, kind, OriginalProblem)
}

func (s *Service) NewAttemptForProblem(requestID, language, kind, problemID string) Attempt {
	runtime := s.options.JavaScriptRuntimeVersion
	if language == "GO" {
		runtime = s.options.GoRuntimeVersion
	}
	testSet := FormalTestSet
	if kind == "SAMPLE" {
		testSet = SampleTestSet
	}
	comparator := ComparatorVersion
	if definition, ok := codingprotocol.Lookup(problemID); ok {
		comparator = definition.ComparatorVersion
		if kind == "FORMAL" {
			testSet = definition.FormalTestSet
		} else if kind == "SAMPLE" {
			testSet = definition.SampleTestSet
		}
	}
	return Attempt{ID: newID("attempt"), RequestID: requestID, Status: "QUEUED", RuntimeVersion: runtime, TestSetVersion: testSet, ComparatorVersion: comparator, CreatedAt: time.Now().UTC()}
}

func specFor(sub submission, attempt Attempt) (judge.ExecutionSpec, error) {
	definition, ok := codingprotocol.LookupProtocol(sub.ProblemID, sub.ProblemVersion)
	if !ok || attempt.ComparatorVersion != definition.ComparatorVersion {
		return judge.ExecutionSpec{}, errors.New("unsupported frozen execution protocol")
	}
	if len(sub.Code) > 200000 || len(sub.Hash) != 64 || attempt.RuntimeVersion == "" {
		return judge.ExecutionSpec{}, errors.New("invalid frozen code/runtime")
	}
	if sourceHash(sub.Code) != sub.Hash {
		return judge.ExecutionSpec{}, errors.New("frozen code hash mismatch")
	}
	tests, testSet, ok := definition.Tests(sub.Kind)
	if !ok || attempt.TestSetVersion != testSet {
		return judge.ExecutionSpec{}, errors.New("invalid sample test protocol")
	}
	driver, ok := definition.Driver(sub.Language)
	if !ok {
		return judge.ExecutionSpec{}, errors.New("unsupported frozen language")
	}
	return judge.ExecutionSpec{AttemptID: attempt.ID, IdempotencyKey: attempt.ID, ProblemID: sub.ProblemID, ProblemVersion: sub.ProblemVersion, ProtocolVersion: definition.Version, Language: sub.Language, Code: sub.Code, CodeHash: sub.Hash, Kind: sub.Kind, RuntimeVersion: attempt.RuntimeVersion, TestSetVersion: attempt.TestSetVersion, ComparatorVersion: attempt.ComparatorVersion, Driver: driver, Tests: tests, Limits: definition.Limits}, nil
}

func validatedResult(spec judge.ExecutionSpec, result judge.Result) (string, *Summary, error) {
	if result.AttemptID != spec.AttemptID || result.CodeHash != spec.CodeHash || result.RuntimeVersion != spec.RuntimeVersion || result.TestSetVersion != spec.TestSetVersion || result.ComparatorVersion != spec.ComparatorVersion {
		return "", nil, errors.New("Judge result protocol mismatch")
	}
	if result.State == "QUEUED" || result.State == "RUNNING" {
		return result.State, nil, nil
	}
	if result.State != "FINISHED" {
		return "", nil, errors.New("invalid Judge execution state")
	}
	if len(result.ResultHash) != 64 {
		return "", nil, errors.New("missing Judge result digest")
	}
	if _, err := hex.DecodeString(result.ResultHash); err != nil {
		return "", nil, errors.New("invalid Judge result digest")
	}
	if result.TotalCount != len(spec.Tests) || result.PassedCount < 0 || result.PassedCount > result.TotalCount || result.TimeMS < 0 || result.MemoryKiB < 0 {
		return "", nil, errors.New("invalid Judge aggregate result")
	}
	if result.Outcome == "PASSED" && result.PassedCount != result.TotalCount {
		return "", nil, errors.New("inconsistent Judge passed count")
	}
	switch result.Outcome {
	case "PASSED", "WRONG_ANSWER", "COMPILE_ERROR", "RUNTIME_ERROR", "TIME_LIMIT", "MEMORY_LIMIT", "OUTPUT_LIMIT", "SYSTEM_ERROR", "CANCELLED":
	default:
		return "", nil, errors.New("unsupported Judge outcome")
	}
	return result.Outcome, &Summary{PassedCount: result.PassedCount, TotalCount: result.TotalCount, TimeMS: result.TimeMS, MemoryKiB: result.MemoryKiB}, nil
}
