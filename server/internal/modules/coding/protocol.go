package coding

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"time"

	"careerlab/server/internal/platform/judge"
)

const (
	OriginalProblem   = "original-missing-integer"
	ProblemVersion    = "problem-v1"
	SampleTestSet     = "missing-integer-sample-v1"
	FormalTestSet     = "missing-integer-formal-v1"
	ComparatorVersion = "json-integer-exact-v1"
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
	runtime := s.options.JavaScriptRuntimeVersion
	if language == "GO" {
		runtime = s.options.GoRuntimeVersion
	}
	testSet := FormalTestSet
	if kind == "SAMPLE" {
		testSet = SampleTestSet
	}
	return Attempt{ID: newID("attempt"), RequestID: requestID, Status: "QUEUED", RuntimeVersion: runtime, TestSetVersion: testSet, ComparatorVersion: ComparatorVersion, CreatedAt: time.Now().UTC()}
}

func specFor(sub submission, attempt Attempt) (judge.ExecutionSpec, error) {
	if sub.ProblemID != OriginalProblem || sub.ProblemVersion != ProblemVersion || attempt.ComparatorVersion != ComparatorVersion {
		return judge.ExecutionSpec{}, errors.New("unsupported frozen execution protocol")
	}
	if len(sub.Code) > 200000 || len(sub.Hash) != 64 || attempt.RuntimeVersion == "" {
		return judge.ExecutionSpec{}, errors.New("invalid frozen code/runtime")
	}
	if sourceHash(sub.Code) != sub.Hash {
		return judge.ExecutionSpec{}, errors.New("frozen code hash mismatch")
	}
	tests := []judge.Test{{Input: []int{0, 2, 2, 4}, Expected: 1}, {Input: []int{1, 2, 3}, Expected: 0}, {Input: []int{}, Expected: 0}}
	if sub.Kind == "FORMAL" {
		if attempt.TestSetVersion != FormalTestSet {
			return judge.ExecutionSpec{}, errors.New("invalid formal test protocol")
		}
		tests = append(tests, judge.Test{Input: []int{0}, Expected: 1}, judge.Test{Input: []int{0, 0, 0}, Expected: 1}, judge.Test{Input: []int{4, 3, 2, 1, 0}, Expected: 5}, judge.Test{Input: []int{1000000, 0, 1, 2, 4}, Expected: 3}, judge.Test{Input: []int{9, 7, 5, 3, 1}, Expected: 0})
	} else if sub.Kind != "SAMPLE" || attempt.TestSetVersion != SampleTestSet {
		return judge.ExecutionSpec{}, errors.New("invalid sample test protocol")
	}
	driver := ""
	switch sub.Language {
	case "GO":
		// The external gateway compiles Driver with CandidateCode in the
		// designated placeholder; candidate code cannot set host build flags.
		driver = "package main\nimport (\"encoding/json\";\"os\")\n/*{{CANDIDATE_CODE}}*/\nfunc main(){ var nums []int; if json.NewDecoder(os.Stdin).Decode(&nums)!=nil { os.Exit(2) }; json.NewEncoder(os.Stdout).Encode(missingInteger(nums)) }\n"
	case "JAVASCRIPT":
		driver = "'use strict';\n/*{{CANDIDATE_CODE}}*/\nconst nums=JSON.parse(require('node:fs').readFileSync(0,'utf8')); const result=missingInteger(nums); if(!Number.isSafeInteger(result)) throw new Error('integer result required'); process.stdout.write(JSON.stringify(result));\n"
	default:
		return judge.ExecutionSpec{}, errors.New("unsupported frozen language")
	}
	return judge.ExecutionSpec{AttemptID: attempt.ID, IdempotencyKey: attempt.ID, ProblemID: sub.ProblemID, ProblemVersion: sub.ProblemVersion, Language: sub.Language, Code: sub.Code, CodeHash: sub.Hash, Kind: sub.Kind, RuntimeVersion: attempt.RuntimeVersion, TestSetVersion: attempt.TestSetVersion, ComparatorVersion: attempt.ComparatorVersion, Driver: driver, Tests: tests, Limits: judge.Limits{CPUTimeMS: 2000, WallTimeMS: 5000, MemoryKiB: 262144, Processes: 16, FilesBytes: 1048576, OutputBytes: 4096, Network: false}}, nil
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
