package judgegateway

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math"
	"strconv"
	"strings"

	"careerlab/server/internal/modules/codingprotocol"
	"careerlab/server/internal/platform/judge"
)

const goDriver = "package main\nimport (\"encoding/json\";\"os\")\n/*{{CANDIDATE_CODE}}*/\nfunc main(){ var nums []int; if json.NewDecoder(os.Stdin).Decode(&nums)!=nil { os.Exit(2) }; json.NewEncoder(os.Stdout).Encode(missingInteger(nums)) }\n"
const jsDriver = "'use strict';\n/*{{CANDIDATE_CODE}}*/\nconst nums=JSON.parse(require('node:fs').readFileSync(0,'utf8')); const result=missingInteger(nums); if(!Number.isSafeInteger(result)) throw new Error('integer result required'); process.stdout.write(JSON.stringify(result));\n"

func validate(spec judge.ExecutionSpec, cfg Config) error {
	protocolVersion := spec.ProtocolVersion
	if protocolVersion == "" {
		protocolVersion = spec.ProblemVersion
	}
	definition, ok := codingprotocol.LookupProtocol(spec.ProblemID, protocolVersion)
	if len(spec.AttemptID) < 8 || len(spec.AttemptID) > 96 || spec.IdempotencyKey != spec.AttemptID || !ok || spec.ComparatorVersion != definition.ComparatorVersion || len(spec.Code) == 0 || len(spec.Code) > 200000 || digest([]byte(spec.Code)) != spec.CodeHash {
		return errors.New("unsupported frozen protocol")
	}
	expectedDriver, driverOK := definition.Driver(spec.Language)
	if spec.Language == "GO" {
		if !driverOK || spec.RuntimeVersion != cfg.GoRuntime || spec.Driver != expectedDriver {
			return errors.New("Go runtime/driver mismatch")
		}
	} else if spec.Language == "JAVASCRIPT" {
		if !driverOK || spec.RuntimeVersion != cfg.JavaScriptRuntime || spec.Driver != expectedDriver {
			return errors.New("JavaScript runtime/driver mismatch")
		}
	} else {
		return errors.New("unsupported language")
	}
	expected, testSet, testsOK := definition.Tests(spec.Kind)
	if !testsOK || spec.TestSetVersion != testSet {
		return errors.New("test protocol mismatch")
	}
	a, _ := json.Marshal(expected)
	b, _ := json.Marshal(spec.Tests)
	if !bytes.Equal(a, b) {
		return errors.New("test set mismatch")
	}
	l := spec.Limits
	if l != definition.Limits {
		return errors.New("resource policy mismatch")
	}
	return nil
}
func (g *Gateway) submitTest(ctx context.Context, spec judge.ExecutionSpec, index int) (string, error) {
	language := g.cfg.GoLanguageID
	if spec.Language == "JAVASCRIPT" {
		language = g.cfg.JavaScriptLanguageID
	}
	input, _ := json.Marshal(spec.Tests[index].Input)
	// Exactly one input enters the candidate sandbox. Expected answers, other
	// tests, comparison code, service secrets and host paths are never sent.
	request := map[string]any{"source_code": base64.StdEncoding.EncodeToString([]byte(strings.Replace(spec.Driver, "/*{{CANDIDATE_CODE}}*/", spec.Code, 1))), "language_id": language, "stdin": base64.StdEncoding.EncodeToString(input), "cpu_time_limit": float64(spec.Limits.CPUTimeMS) / 1000, "wall_time_limit": float64(spec.Limits.WallTimeMS) / 1000, "memory_limit": spec.Limits.MemoryKiB, "stack_limit": min(spec.Limits.MemoryKiB, 65536), "max_processes_and_or_threads": spec.Limits.Processes, "max_file_size": max(1, min(spec.Limits.FilesBytes, spec.Limits.OutputBytes)/1024), "number_of_runs": 1, "enable_network": false}
	var response struct {
		Token string `json:"token"`
	}
	if err := g.call(ctx, "POST", "/submissions?base64_encoded=true&wait=false", request, &response); err != nil {
		return "", err
	}
	if len(response.Token) < 8 || len(response.Token) > 128 {
		return "", errors.New("invalid Judge0 token")
	}
	for _, c := range response.Token {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-') {
			return "", errors.New("invalid Judge0 token")
		}
	}
	return response.Token, nil
}

type testResult struct {
	ready             bool
	outcome           string
	timeMS, memoryKiB int64
}

func (g *Gateway) pollTest(ctx context.Context, token string, expected, outputLimit int) (testResult, error) {
	var response struct {
		Stdout *string `json:"stdout"`
		Time   *string `json:"time"`
		Memory *int64  `json:"memory"`
		Status struct {
			ID int `json:"id"`
		} `json:"status"`
	}
	// stderr/compile_output and diagnostic messages are deliberately not
	// requested. Formal hidden stdout is consumed only by this comparator.
	if err := g.call(ctx, "GET", "/submissions/"+token+"?base64_encoded=true&fields=stdout,time,memory,status", nil, &response); err != nil {
		return testResult{}, err
	}
	if response.Status.ID == 1 || response.Status.ID == 2 {
		return testResult{}, nil
	}
	r := testResult{ready: true}
	if response.Memory != nil && *response.Memory >= 0 {
		r.memoryKiB = *response.Memory
	}
	if response.Time != nil {
		if seconds, err := strconv.ParseFloat(*response.Time, 64); err == nil && seconds >= 0 && !math.IsInf(seconds, 0) && !math.IsNaN(seconds) {
			r.timeMS = int64(seconds * 1000)
		}
	}
	switch response.Status.ID {
	case 3, 4:
		if response.Stdout == nil {
			r.outcome = "WRONG_ANSWER"
			break
		}
		if len(*response.Stdout) > base64.StdEncoding.EncodedLen(outputLimit) {
			r.outcome = "OUTPUT_LIMIT"
			break
		}
		output, err := base64.StdEncoding.DecodeString(*response.Stdout)
		if err != nil {
			return testResult{}, errors.New("invalid Judge0 output encoding")
		}
		if len(output) > outputLimit {
			r.outcome = "OUTPUT_LIMIT"
			break
		}
		dec := json.NewDecoder(bytes.NewReader(output))
		var answer int64
		if dec.Decode(&answer) != nil || dec.Decode(new(any)) != io.EOF || answer != int64(expected) {
			r.outcome = "WRONG_ANSWER"
		} else {
			r.outcome = "PASSED"
		}
	case 5:
		r.outcome = "TIME_LIMIT"
	case 6:
		r.outcome = "COMPILE_ERROR"
	case 8:
		r.outcome = "OUTPUT_LIMIT"
	case 7, 9, 10, 11, 12:
		r.outcome = "RUNTIME_ERROR"
	case 13, 14:
		r.outcome = "SYSTEM_ERROR"
	default:
		return testResult{}, errors.New("unsupported Judge0 status")
	}
	return r, nil
}
