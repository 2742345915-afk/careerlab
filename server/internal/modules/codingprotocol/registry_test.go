package codingprotocol

import "testing"

func TestRegisteredProblemsHaveDistinctExecutableContracts(t *testing.T) {
	all := All()
	if len(all) < 3 {
		t.Fatalf("want at least three registered original problems, got %d", len(all))
	}
	functions := map[string]bool{}
	statements := map[string]bool{}
	for _, problem := range all {
		if problem.ID == "" || problem.Version == "" || problem.Statement == "" || len(problem.SampleTests) != 3 || len(problem.FormalTests) < 5 || problem.ComparatorVersion != ComparatorIntegerExact || problem.Limits.Network {
			t.Fatalf("incomplete trusted protocol: %+v", problem)
		}
		if functions[problem.FunctionName] || statements[problem.Statement] {
			t.Fatalf("problem protocols are not independent: %+v", problem)
		}
		functions[problem.FunctionName] = true
		statements[problem.Statement] = true
		for _, language := range []string{"GO", "JAVASCRIPT"} {
			if driver, ok := problem.Driver(language); !ok || driver == "" {
				t.Fatalf("%s lacks %s driver", problem.ID, language)
			}
			if template, ok := problem.Template(language); !ok || template == "" {
				t.Fatalf("%s lacks %s template", problem.ID, language)
			}
		}
	}
	first, _ := Lookup("original-missing-integer")
	first.SampleTests[0].Input[0] = 999
	second, _ := Lookup("original-missing-integer")
	if second.SampleTests[0].Input[0] == 999 {
		t.Fatal("registry lookup exposed mutable trusted tests")
	}
}
