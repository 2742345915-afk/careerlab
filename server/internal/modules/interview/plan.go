// Package interview owns deterministic, versioned interview plan invariants.
package interview

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"
)

type Ratio struct {
	Numerator   int64 `json:"numerator"`
	Denominator int64 `json:"denominator"`
}
type Slot struct {
	ID     string `json:"id"`
	Stage  string `json:"stage"`
	Target string `json:"target"`
	Weight Ratio  `json:"weight"`
}
type Plan struct {
	Version         string           `json:"version"`
	RubricVersion   string           `json:"rubricVersion"`
	TemplateVersion string           `json:"templateVersion"`
	Slots           []Slot           `json:"slots"`
	StageWeights    map[string]Ratio `json:"stageWeights"`
	// RubricDimensions is copied into each frozen plan at interview creation.
	// Empty maps retain the v1 rubric for backwards-compatible historical plans.
	RubricDimensions map[string]map[string]int64 `json:"rubricDimensions,omitempty"`
	CodingEnabled    bool                        `json:"codingEnabled"`
	FollowUpLimit    int                         `json:"followUpLimit"`
	Hash             string                      `json:"hash"`
	ConfirmedAt      *time.Time                  `json:"confirmedAt,omitempty"`
}

var supportedRubricDimensions = map[string][]string{
	"FOUNDATION": {"technicalCorrectness", "completeness", "application", "expression"},
	"EXPERIENCE": {"design", "tradeoffs", "responsibility", "validation"},
}

// ValidateRubricDimensions accepts only the dimensions understood by the
// assessment engine and requires an exact 100 point total per stage. The
// values are copied before being put into a Plan so later catalog edits cannot
// change an in-progress or completed interview.
func ValidateRubricDimensions(value map[string]map[string]int64) error {
	for stage, names := range supportedRubricDimensions {
		weights, ok := value[stage]
		if !ok || len(weights) != len(names) {
			return fmt.Errorf("rubric stage %s must define every supported dimension", stage)
		}
		total := int64(0)
		for _, name := range names {
			weight, ok := weights[name]
			if !ok || weight < 0 || weight > 100 {
				return fmt.Errorf("rubric dimension %s.%s is invalid", stage, name)
			}
			total += weight
		}
		if total != 100 {
			return fmt.Errorf("rubric stage %s weights must total 100", stage)
		}
	}
	for stage := range value {
		if _, ok := supportedRubricDimensions[stage]; !ok {
			return fmt.Errorf("rubric stage %s is unsupported", stage)
		}
	}
	return nil
}

func CloneRubricDimensions(value map[string]map[string]int64) map[string]map[string]int64 {
	if len(value) == 0 {
		return nil
	}
	clone := make(map[string]map[string]int64, len(value))
	for stage, weights := range value {
		clone[stage] = make(map[string]int64, len(weights))
		for name, weight := range weights {
			clone[stage][name] = weight
		}
	}
	return clone
}

// RubricWeights returns the effective immutable rubric. Empty legacy plans
// deliberately use the original v1 constants.
func RubricWeights(plan Plan, stage string) map[string]int64 {
	if len(plan.RubricDimensions) > 0 {
		return CloneRubricDimensions(plan.RubricDimensions)[stage]
	}
	if stage == "FOUNDATION" {
		return map[string]int64{"technicalCorrectness": 40, "completeness": 25, "application": 20, "expression": 15}
	}
	if stage == "EXPERIENCE" {
		return map[string]int64{"design": 30, "tradeoffs": 30, "responsibility": 20, "validation": 20}
	}
	return nil
}

func canonicalPlan(plan Plan) Plan {
	plan.Hash = ""
	plan.ConfirmedAt = nil
	plan.RubricDimensions = CloneRubricDimensions(plan.RubricDimensions)
	return plan
}

func Rehash(plan Plan) string {
	b, _ := json.Marshal(canonicalPlan(plan))
	hash := sha256.Sum256(b)
	return hex.EncodeToString(hash[:])
}

// DefaultPlan freezes required slots and denominators before any question text
// is generated. Agent-generated wording never changes these scoring weights.
func DefaultPlan(interviewID string, count int, coding bool) Plan {
	foundation := (count + 1) / 2
	experience := count - foundation
	p := Plan{Version: "technical-plan-v1", RubricVersion: "rubric-no-coding-v1", TemplateVersion: "template-technical-v1", CodingEnabled: coding, FollowUpLimit: 2, Slots: []Slot{}, StageWeights: map[string]Ratio{"FOUNDATION": {2, 5}, "EXPERIENCE": {3, 5}}}
	if coding {
		p.RubricVersion = "rubric-full-v1"
		p.StageWeights = map[string]Ratio{"FOUNDATION": {3, 10}, "EXPERIENCE": {3, 10}, "CODING": {2, 5}}
	}
	for n := 0; n < count; n++ {
		stage := "FOUNDATION"
		target := "岗位所需基础能力与应用边界"
		denominator := foundation
		if n >= foundation {
			stage = "EXPERIENCE"
			target = "经历责任、设计取舍与验证依据；无简历时只作基础设计练习"
			denominator = experience
		}
		p.Slots = append(p.Slots, Slot{ID: fmt.Sprintf("%s_slot_%02d", interviewID, n+1), Stage: stage, Target: target, Weight: Ratio{1, int64(denominator)}})
	}
	p.Hash = Rehash(p)
	return p
}

func (p Plan) NextSlot(assigned map[string]bool) *Slot {
	for _, slot := range p.Slots {
		if !assigned[slot.ID] {
			copy := slot
			return &copy
		}
	}
	return nil
}
