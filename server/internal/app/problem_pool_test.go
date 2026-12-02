package app

import (
	"strings"
	"testing"

	"careerlab/server/internal/modules/catalog"
)

func TestBuiltInProblemRegistryPublicMetadataAndHiddenDataBoundary(t *testing.T) {
	s, _ := testServer(t)
	defer s.Close()
	c := account(t, s, "problem-registry-"+id("user")+"@example.test")
	defaults := catalog.Defaults()[catalog.ProblemKind].(catalog.ProblemPool)
	if len(defaults.Problems) < 3 {
		t.Fatalf("built-in pool must contain independently registered problems: %d", len(defaults.Problems))
	}
	for _, registered := range defaults.Problems {
		w := call(t, s, "GET", "/api/v1/problems/"+registered.ProblemID, nil, c, false)
		mustStatus(t, w, 200)
		body := w.Body.String()
		if strings.Contains(body, "formal") || strings.Contains(body, "editorialNotes") || strings.Contains(body, "expected") {
			t.Fatalf("public problem leaked hidden protocol data for %s: %s", registered.ProblemID, body)
		}
		problem := value[map[string]any](t, w)
		if problem["id"] != registered.ProblemID || problem["version"] != registered.ProtocolVersion || problem["difficulty"] != registered.Difficulty {
			t.Fatalf("public problem metadata mismatch for %s: %v", registered.ProblemID, problem)
		}
		topics, ok := problem["topics"].([]any)
		if !ok || len(topics) == 0 {
			t.Fatalf("public problem has no topic metadata for %s: %v", registered.ProblemID, problem)
		}
		templates, ok := problem["templates"].(map[string]any)
		if !ok {
			t.Fatalf("public problem has no language templates for %s: %v", registered.ProblemID, problem)
		}
		for _, language := range []string{"GO", "JAVASCRIPT"} {
			template, ok := templates[language].(string)
			if !ok || strings.TrimSpace(template) == "" {
				t.Fatalf("public problem has no %s template for %s: %v", language, registered.ProblemID, problem)
			}
		}
	}
}
