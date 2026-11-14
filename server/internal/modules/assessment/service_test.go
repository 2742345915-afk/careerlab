package assessment

import (
	"math/big"
	"strings"
	"testing"

	planmodule "careerlab/server/internal/modules/interview"
)

func fixture(coding bool) (Facts, Record) {
	plan := planmodule.DefaultPlan("fixture-interview", 3, coding)
	facts := Facts{Plan: plan, Groups: map[string]GroupFacts{}, SourceAvailable: true, Coding: CodingFacts{Enabled: coding, SubmissionID: "selected-submission", AttemptID: "selected-attempt", Trusted: true, TestPassedWeight: planmodule.Ratio{Numerator: 1, Denominator: 2}, AllowedEvidence: CitationSet{"selected-submission": true, "selected-attempt": true}}}
	record := Record{PlanHash: plan.Hash, Metadata: Metadata{Model: "explicit-test-double", PromptVersion: "fixture-v1", RubricVersion: plan.RubricVersion, ParameterHash: strings.Repeat("a", 64)}}
	for _, slot := range plan.Slots {
		evidence := "answer-" + slot.ID
		facts.Groups[slot.ID] = GroupFacts{Assigned: true, Answered: true, AllowedEvidence: CitationSet{evidence: true}}
		dimensions := map[string]Rating{}
		for name := range planmodule.RubricWeights(plan, slot.Stage) {
			level := 3
			dimensions[name] = Rating{Level: &level, EvidenceIDs: []string{evidence}, Rationale: "Explicit assessment fixture rationale"}
		}
		kind := "TECHNICAL_REFERENCE"
		if slot.Stage == "EXPERIENCE" {
			kind = "ANSWER_STRUCTURE"
		}
		record.Groups = append(record.Groups, GroupEvaluation{GroupID: slot.ID, Dimensions: dimensions, Reference: "Example reference for deterministic tests", ReferenceKind: kind, ReferenceConditions: "Only this fixture; not an external model judgment"})
	}
	if coding {
		dimensions := map[string]Rating{}
		for name := range codingWeights {
			level := 3
			dimensions[name] = Rating{Level: &level, EvidenceIDs: []string{"selected-submission"}, Rationale: "Explicit coding fixture rationale"}
		}
		record.Coding = &CodingEvaluation{SubmissionID: "selected-submission", AttemptID: "selected-attempt", Dimensions: dimensions, Reference: "Only this fixture"}
	}
	return facts, record
}

func TestExactAggregationMissingCoverageAndNoRenormalization(t *testing.T) {
	facts, record := fixture(true)
	result, err := AggregateScores(facts, &record)
	if err != nil {
		t.Fatal(err)
	}
	// Foundation/project are 75, coding is 30+11.25+7.5+5.625+5.625=60.
	if result.TotalScore == nil || *result.TotalScore != 69 || result.DetailedScore == nil || *result.DetailedScore != "69.00" || result.Coverage != "100.00" {
		t.Fatalf("wrong exact aggregate %+v", result)
	}
	record.Groups = record.Groups[:2]
	result, err = AggregateScores(facts, &record)
	if err != nil {
		t.Fatal(err)
	}
	if result.TotalScore != nil || result.Coverage != "75.00" || result.Stages[0].Score == nil || *result.Stages[0].Score != "75.00" || result.Stages[1].Score != nil {
		t.Fatalf("missing group was normalized or zeroed %+v", result)
	}
	fact := facts.Groups[facts.Plan.Slots[2].ID]
	fact.SkippedWithoutAnswer = true
	facts.Groups[facts.Plan.Slots[2].ID] = fact
	result, err = AggregateScores(facts, &record)
	if err != nil {
		t.Fatal(err)
	}
	if result.TotalScore == nil || *result.TotalScore != 47 || *result.DetailedScore != "46.50" {
		t.Fatalf("explicit skip or decimal half-up incorrect %+v", result)
	}
	facts.Coding.Trusted = false
	result, err = AggregateScores(facts, &record)
	if err != nil {
		t.Fatal(err)
	}
	if result.TotalScore != nil || result.Stages[2].Score != nil {
		t.Fatal("system/unknown judge evidence became a user zero")
	}
	if got := decimal(big.NewRat(201, 200), 2); got != "1.01" {
		t.Fatal("decimal rounding used binary float", got)
	}
}

func TestRejectsMissingLevelsForeignCitationsAndGroupDoubleCounting(t *testing.T) {
	facts, record := fixture(false)
	first := record.Groups[0]
	name := "technicalCorrectness"
	rating := first.Dimensions[name]
	rating.Level = nil
	first.Dimensions[name] = rating
	record.Groups[0] = first
	if err := ValidateRecord(record, facts); err == nil {
		t.Fatal("missing zero-level field accepted")
	}
	facts, record = fixture(false)
	rating = record.Groups[0].Dimensions[name]
	rating.EvidenceIDs = []string{"answer-" + facts.Plan.Slots[1].ID}
	record.Groups[0].Dimensions[name] = rating
	if err := ValidateRecord(record, facts); err == nil {
		t.Fatal("foreign group evidence accepted")
	}
	facts, record = fixture(false)
	record.Groups = append(record.Groups, record.Groups[0])
	if err := ValidateRecord(record, facts); err == nil {
		t.Fatal("same follow-up group counted twice")
	}
	facts, record = fixture(false)
	record.Groups[2].ReferenceKind = "TECHNICAL_REFERENCE"
	if err := ValidateRecord(record, facts); err == nil {
		t.Fatal("project standard implementation reference accepted")
	}
}
