// Package resume owns versioned, source-anchored experience analysis. Proposed
// statements remain distinct from a user's confirmed claims.
package resume

import (
	"errors"
	"strings"
	"time"
)

type ProposedClaim struct {
	ID                 string   `json:"id"`
	Quote              string   `json:"quote"`
	Anchor             string   `json:"anchor"`
	Project            string   `json:"project"`
	Skills             []string `json:"skills"`
	Responsibility     string   `json:"responsibility"`
	Outcome            string   `json:"outcome"`
	FollowUpDirections []string `json:"followUpDirections"`
	Uncertainty        string   `json:"uncertainty"`
}
type Analysis struct {
	RequestID     string          `json:"requestId"`
	SourceHash    string          `json:"sourceHash"`
	Model         string          `json:"model"`
	PromptVersion string          `json:"promptVersion"`
	ParameterHash string          `json:"parameterHash"`
	Claims        []ProposedClaim `json:"claims"`
	CreatedAt     time.Time       `json:"createdAt"`
}

func Validate(a Analysis, text, hash string) error {
	if a.SourceHash != hash || len(a.RequestID) < 8 || len(a.RequestID) > 128 || a.Model == "" || len(a.Model) > 160 || len(a.ParameterHash) != 64 || a.PromptVersion != "resume-analysis-v1" || len(a.Claims) > 100 {
		return errors.New("invalid analysis metadata")
	}
	seen := map[string]bool{}
	for _, claim := range a.Claims {
		if claim.ID == "" || seen[claim.ID] || claim.Quote == "" || !strings.Contains(text, claim.Quote) || strings.TrimSpace(claim.Anchor) == "" {
			return errors.New("experience must quote exact source text with unique ID and anchor")
		}
		seen[claim.ID] = true
		if len([]rune(claim.Quote)) > 2000 || len([]rune(claim.Responsibility)) > 2000 || len([]rune(claim.Outcome)) > 1000 || len([]rune(claim.Uncertainty)) > 1000 || len(claim.Skills) > 30 || len(claim.FollowUpDirections) > 12 {
			return errors.New("experience analysis exceeds bounds")
		}
		if strings.TrimSpace(claim.Outcome) == "" {
			return errors.New("missing outcome must explicitly say source provides no quantified evidence")
		}
		if claim.Outcome != "原文未提供量化依据" && !strings.Contains(text, claim.Outcome) {
			return errors.New("outcome must quote exact source text")
		}
	}
	return nil
}
