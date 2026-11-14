package assessment

import (
	"errors"
	"fmt"
	"math/big"
	"strings"

	planmodule "careerlab/server/internal/modules/interview"
)

var codingWeights = map[string]*big.Rat{
	"algorithm": big.NewRat(15, 4), "implementation": big.NewRat(10, 4), "timeComplexity": big.NewRat(15, 8), "spaceComplexity": big.NewRat(15, 8),
}

func textValid(s string, limit int) bool {
	return strings.TrimSpace(s) != "" && len([]rune(s)) <= limit
}

func ValidateRecord(record Record, facts Facts) error {
	if !facts.SourceAvailable {
		return errors.New("source unavailable")
	}
	if record.PlanHash != facts.Plan.Hash || record.Metadata.RubricVersion != facts.Plan.RubricVersion {
		return errors.New("assessment plan or rubric version mismatch")
	}
	if len(facts.Plan.RubricDimensions) > 0 {
		if err := planmodule.ValidateRubricDimensions(facts.Plan.RubricDimensions); err != nil {
			return err
		}
	}
	if !textValid(record.Metadata.Model, 200) || !textValid(record.Metadata.PromptVersion, 128) || !textValid(record.Metadata.ParameterHash, 128) {
		return errors.New("assessment model provenance required")
	}
	slots := map[string]planmodule.Slot{}
	for _, slot := range facts.Plan.Slots {
		slots[slot.ID] = slot
	}
	seen := map[string]bool{}
	for _, group := range record.Groups {
		slot, ok := slots[group.GroupID]
		fact := facts.Groups[group.GroupID]
		if !ok || seen[group.GroupID] || !fact.Assigned || !fact.Answered {
			return errors.New("assessment references an unassigned, unanswered or duplicate group")
		}
		seen[group.GroupID] = true
		if err := validateDimensions(group.Dimensions, planmodule.RubricWeights(facts.Plan, slot.Stage), fact.AllowedEvidence); err != nil {
			return fmt.Errorf("group %s: %w", group.GroupID, err)
		}
		if !textValid(group.Reference, 8000) || !textValid(group.ReferenceConditions, 1500) {
			return errors.New("reference and applicable conditions required")
		}
		if slot.Stage == "FOUNDATION" && group.ReferenceKind != "TECHNICAL_REFERENCE" {
			return errors.New("foundation reference kind invalid")
		}
		if slot.Stage == "EXPERIENCE" && group.ReferenceKind != "ANSWER_STRUCTURE" {
			return errors.New("project review must describe answer structure, not invent a standard project implementation")
		}
		if err := validateLists(group.Alternatives, group.Gaps, group.Suggestions); err != nil {
			return err
		}
		if fact.SkippedWithoutAnswer {
			for _, rating := range group.Dimensions {
				if *rating.Level != 0 {
					return errors.New("an explicitly skipped empty group cannot receive nonzero levels")
				}
			}
		}
	}
	if record.Coding != nil {
		coding := record.Coding
		if !facts.Coding.Enabled || facts.Coding.Skipped || coding.SubmissionID != facts.Coding.SubmissionID || coding.AttemptID != facts.Coding.AttemptID {
			return errors.New("coding assessment must bind the explicitly selected submission and attempt")
		}
		weights := map[string]int64{}
		for name := range codingWeights {
			weights[name] = 1
		}
		if err := validateDimensions(coding.Dimensions, weights, facts.Coding.AllowedEvidence); err != nil {
			return err
		}
		if !textValid(coding.Reference, 8000) {
			return errors.New("coding reference explanation required")
		}
		if err := validateLists(coding.Alternatives, coding.Gaps, coding.Suggestions); err != nil {
			return err
		}
	}
	return nil
}

func validateDimensions(dimensions map[string]Rating, weights map[string]int64, allowed CitationSet) error {
	if len(weights) == 0 || len(dimensions) != len(weights) {
		return errors.New("rubric dimension set mismatch")
	}
	for name := range weights {
		rating, ok := dimensions[name]
		if !ok || rating.Level == nil || *rating.Level < 0 || *rating.Level > 4 {
			return errors.New("every rubric dimension requires an integer level from 0 to 4")
		}
		if !textValid(rating.Rationale, 1500) || len(rating.EvidenceIDs) == 0 || len(rating.EvidenceIDs) > 12 {
			return errors.New("dimension rationale and bounded evidence citations required")
		}
		seen := map[string]bool{}
		for _, id := range rating.EvidenceIDs {
			if !allowed[id] || seen[id] {
				return errors.New("dimension evidence outside allowed group or duplicated")
			}
			seen[id] = true
		}
	}
	return nil
}
func validateLists(alternatives, gaps, suggestions []string) error {
	for n, list := range [][]string{alternatives, gaps, suggestions} {
		if len(list) > 12 {
			return errors.New("review list exceeds limit")
		}
		limit := 2000
		if n == 2 {
			limit = 500
		}
		for _, text := range list {
			if !textValid(text, limit) {
				return errors.New("review list item invalid")
			}
		}
	}
	return nil
}

func AggregateScores(facts Facts, record *Record) (Aggregate, error) {
	result := Aggregate{Groups: []GroupScore{}, Stages: []StageScore{}, RequiredGroups: len(facts.Plan.Slots), Coverage: "0.00"}
	if facts.Coding.Enabled {
		result.RequiredGroups++
	}
	if facts.Plan.Hash == "" || len(facts.Plan.Slots) == 0 {
		return result, errors.New("missing frozen plan")
	}
	if len(facts.Plan.RubricDimensions) > 0 {
		if err := planmodule.ValidateRubricDimensions(facts.Plan.RubricDimensions); err != nil {
			return result, err
		}
	}
	if record != nil {
		if err := ValidateRecord(*record, facts); err != nil {
			return result, err
		}
	}
	evaluations := map[string]GroupEvaluation{}
	if record != nil {
		for _, group := range record.Groups {
			evaluations[group.GroupID] = group
		}
	}
	stageScores := map[string]*big.Rat{"FOUNDATION": new(big.Rat), "EXPERIENCE": new(big.Rat)}
	stageComplete := map[string]bool{"FOUNDATION": true, "EXPERIENCE": true}
	stageWeightTotals := map[string]*big.Rat{"FOUNDATION": new(big.Rat), "EXPERIENCE": new(big.Rat)}
	for _, slot := range facts.Plan.Slots {
		weight, err := ratio(slot.Weight)
		if err != nil {
			return result, err
		}
		if stageWeightTotals[slot.Stage] == nil {
			return result, errors.New("unsupported planned question stage")
		}
		stageWeightTotals[slot.Stage].Add(stageWeightTotals[slot.Stage], weight)
		fact := facts.Groups[slot.ID]
		score := (*big.Rat)(nil)
		status := "NOT_EVALUATED"
		if facts.SourceAvailable && fact.Assigned && fact.Answered {
			if fact.SkippedWithoutAnswer {
				score = new(big.Rat)
				status = "ACTIVE_SKIP"
			} else if evaluation, ok := evaluations[slot.ID]; ok {
				score = groupScore(planmodule.RubricWeights(facts.Plan, slot.Stage), evaluation)
				status = "ASSESSED"
			}
		}
		group := GroupScore{GroupID: slot.ID, Stage: slot.Stage, Status: status, Weight: slot.Weight}
		if score != nil {
			display := decimal(score, 2)
			group.Score = &display
			stageScores[slot.Stage].Add(stageScores[slot.Stage], new(big.Rat).Mul(score, weight))
			result.EvaluatedGroups++
		} else {
			stageComplete[slot.Stage] = false
		}
		result.Groups = append(result.Groups, group)
	}
	for _, stage := range []string{"FOUNDATION", "EXPERIENCE"} {
		if stageWeightTotals[stage].Cmp(big.NewRat(1, 1)) != 0 {
			return result, errors.New("required group weights must sum exactly to one per stage")
		}
	}
	for _, stage := range []string{"FOUNDATION", "EXPERIENCE"} {
		entry := StageScore{Stage: stage, Complete: stageComplete[stage], Weight: facts.Plan.StageWeights[stage]}
		if entry.Complete {
			display := decimal(stageScores[stage], 2)
			entry.Score = &display
		}
		result.Stages = append(result.Stages, entry)
	}
	if facts.Coding.Enabled {
		score := (*big.Rat)(nil)
		if facts.SourceAvailable && facts.Coding.Skipped {
			score = new(big.Rat)
		} else if facts.SourceAvailable && facts.Coding.Trusted && record != nil && record.Coding != nil {
			passed, err := ratio(facts.Coding.TestPassedWeight)
			if err != nil || passed.Cmp(big.NewRat(1, 1)) > 0 {
				return result, errors.New("trusted test weight ratio invalid")
			}
			score = new(big.Rat).Mul(big.NewRat(60, 1), passed)
			for dimension, weight := range codingWeights {
				score.Add(score, new(big.Rat).Mul(new(big.Rat).SetInt64(int64(*record.Coding.Dimensions[dimension].Level)), weight))
			}
		}
		entry := StageScore{Stage: "CODING", Complete: score != nil, Weight: facts.Plan.StageWeights["CODING"]}
		if score != nil {
			display := decimal(score, 2)
			entry.Score = &display
			stageScores["CODING"] = score
			result.EvaluatedGroups++
		}
		stageComplete["CODING"] = entry.Complete
		result.Stages = append(result.Stages, entry)
	}
	if result.RequiredGroups > 0 {
		result.Coverage = decimal(big.NewRat(int64(result.EvaluatedGroups*100), int64(result.RequiredGroups)), 2)
	}
	complete := facts.SourceAvailable
	total := new(big.Rat)
	totalWeight := new(big.Rat)
	for _, stage := range result.Stages {
		weight, err := ratio(stage.Weight)
		if err != nil {
			return result, err
		}
		totalWeight.Add(totalWeight, weight)
		if !stage.Complete {
			complete = false
			continue
		}
		total.Add(total, new(big.Rat).Mul(stageScores[stage.Stage], weight))
	}
	if totalWeight.Cmp(big.NewRat(1, 1)) != 0 {
		return result, errors.New("frozen stage weights must sum exactly to one")
	}
	if complete {
		score := int(roundScaled(total, 0).Int64())
		detail := decimal(total, 2)
		result.TotalScore = &score
		result.DetailedScore = &detail
		result.Complete = true
	}
	return result, nil
}

func groupScore(weights map[string]int64, evaluation GroupEvaluation) *big.Rat {
	score := new(big.Rat)
	for name, weight := range weights {
		score.Add(score, big.NewRat(int64(*evaluation.Dimensions[name].Level)*weight, 4))
	}
	return score
}
func ratio(r planmodule.Ratio) (*big.Rat, error) {
	if r.Denominator <= 0 || r.Numerator < 0 {
		return nil, errors.New("invalid nonnegative rational weight")
	}
	return big.NewRat(r.Numerator, r.Denominator), nil
}
func roundScaled(value *big.Rat, places int) *big.Int {
	scale := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(places)), nil)
	numerator := new(big.Int).Mul(value.Num(), scale)
	quotient, remainder := new(big.Int), new(big.Int)
	quotient.QuoRem(numerator, value.Denom(), remainder)
	if new(big.Int).Lsh(remainder, 1).Cmp(value.Denom()) >= 0 {
		quotient.Add(quotient, big.NewInt(1))
	}
	return quotient
}
func decimal(value *big.Rat, places int) string {
	text := roundScaled(value, places).String()
	if places == 0 {
		return text
	}
	for len(text) <= places {
		text = "0" + text
	}
	return text[:len(text)-places] + "." + text[len(text)-places:]
}
