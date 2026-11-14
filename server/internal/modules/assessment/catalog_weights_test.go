package assessment

import (
	planmodule "careerlab/server/internal/modules/interview"
	"testing"
)

func TestPublishedRubricWeightsChangeActualScoresAndStayFrozen(t *testing.T) {
	facts, record := fixture(false)
	for n := range record.Groups {
		if facts.Plan.Slots[n].Stage != "FOUNDATION" {
			continue
		}
		for name, rating := range record.Groups[n].Dimensions {
			level := 0
			if name == "technicalCorrectness" {
				level = 4
			}
			rating.Level = &level
			record.Groups[n].Dimensions[name] = rating
		}
	}
	legacy, err := AggregateScores(facts, &record)
	if err != nil {
		t.Fatal(err)
	}
	weights := map[string]map[string]int64{"FOUNDATION": {"technicalCorrectness": 70, "completeness": 10, "application": 10, "expression": 10}, "EXPERIENCE": {"design": 30, "tradeoffs": 30, "responsibility": 20, "validation": 20}}
	facts.Plan.RubricDimensions = planmodule.CloneRubricDimensions(weights)
	facts.Plan.RubricVersion = "published-fixture"
	facts.Plan.Hash = planmodule.Rehash(facts.Plan)
	record.PlanHash = facts.Plan.Hash
	record.Metadata.RubricVersion = facts.Plan.RubricVersion
	weights["FOUNDATION"]["technicalCorrectness"] = 1
	published, err := AggregateScores(facts, &record)
	if err != nil {
		t.Fatal(err)
	}
	if legacy.TotalScore == nil || published.TotalScore == nil || *legacy.TotalScore != 61 || *published.TotalScore != 73 {
		t.Fatalf("published frozen weights were ignored or changed by later edit: before=%+v after=%+v", legacy, published)
	}
	facts.Plan.RubricDimensions["FOUNDATION"]["technicalCorrectness"] = 101
	if _, err = AggregateScores(facts, &record); err == nil {
		t.Fatal("invalid frozen rubric accepted")
	}
}
