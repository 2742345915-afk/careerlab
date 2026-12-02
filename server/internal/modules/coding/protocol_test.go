package coding

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"

	"careerlab/server/internal/modules/codingprotocol"
	"careerlab/server/internal/platform/judge"
)

func TestFrozenProtocolAndRestrictedResultValidation(t *testing.T) {
	service := &Service{options: Options{GoRuntimeVersion: "go-test-image-sha256", JavaScriptRuntimeVersion: "node-test-image-sha256"}}
	code := "function missingInteger(nums) { return 0; }"
	hash := sha256.Sum256([]byte(code))
	sub := submission{ID: "submission-1", Kind: "FORMAL", ProblemID: OriginalProblem, ProblemVersion: ProblemVersion, Language: "JAVASCRIPT", Code: code, Hash: hex.EncodeToString(hash[:])}
	attempt := service.NewAttempt("request-1", "JAVASCRIPT", "FORMAL")
	spec, err := specFor(sub, attempt)
	if err != nil {
		t.Fatal(err)
	}
	if spec.Limits.Network || spec.Driver == "" || len(spec.Tests) <= 3 {
		t.Fatal("missing isolated protocol or formal tests")
	}
	result := judge.Result{AttemptID: attempt.ID, CodeHash: sub.Hash, State: "FINISHED", Outcome: "PASSED", RuntimeVersion: attempt.RuntimeVersion, TestSetVersion: attempt.TestSetVersion, ComparatorVersion: attempt.ComparatorVersion, PassedCount: len(spec.Tests), TotalCount: len(spec.Tests), ResultHash: strings.Repeat("a", 64)}
	status, summary, err := validatedResult(spec, result)
	if err != nil || status != "PASSED" || summary.PassedCount != len(spec.Tests) {
		t.Fatalf("%s %+v %v", status, summary, err)
	}
	result.PassedCount--
	if _, _, err = validatedResult(spec, result); err == nil {
		t.Fatal("false PASSED aggregate accepted")
	}
	result.PassedCount++
	result.RuntimeVersion = "different-runtime"
	if _, _, err = validatedResult(spec, result); err == nil {
		t.Fatal("mismatched execution protocol accepted")
	}
	sub.Code += " // changed"
	if _, err = specFor(sub, attempt); err == nil {
		t.Fatal("changed frozen code accepted")
	}
	public, err := json.Marshal(attempt)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(public), "driver") || strings.Contains(string(public), "tests") || strings.Contains(string(public), "externalToken") {
		t.Fatal("private execution protocol in public attempt")
	}
}

func TestEveryRegisteredProblemBuildsFrozenGoAndJavaScriptSpecs(t *testing.T) {
	service := &Service{options: Options{GoRuntimeVersion: "go-test-image-sha256", JavaScriptRuntimeVersion: "node-test-image-sha256"}}
	for _, definition := range codingprotocol.All() {
		for _, language := range []string{"GO", "JAVASCRIPT"} {
			code, ok := definition.Template(language)
			if !ok { t.Fatalf("%s missing %s template", definition.ID, language) }
			hash := sha256.Sum256([]byte(code))
			sub := submission{ID: "submission-" + definition.ID, Kind: "FORMAL", ProblemID: definition.ID, ProblemVersion: definition.Version, Language: language, Code: code, Hash: hex.EncodeToString(hash[:])}
			attempt := service.NewAttemptForProblem("request-"+definition.ID, language, "FORMAL", definition.ID)
			spec, err := specFor(sub, attempt)
			if err != nil { t.Fatalf("%s/%s: %v", definition.ID, language, err) }
			if spec.ProtocolVersion != definition.Version || len(spec.Tests) != 3+len(definition.FormalTests) || spec.Limits != definition.Limits {
				t.Fatalf("%s/%s spec does not match its registry contract: %+v", definition.ID, language, spec)
			}
		}
	}
}
