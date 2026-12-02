package retrieval

import "sort"

// RankedCandidate is one result from an independent retrieval strategy. Rank
// is one-based; a zero rank is treated as the first position for callers that
// only have a zero-based slice index.
type RankedCandidate struct {
	Evidence Evidence
	Rank     int
	Source   string
}

// FusedCandidate is the deterministic output of reciprocal-rank fusion. The
// evidence body and authorization metadata remain unchanged; FusionScore is
// only a ranking signal and never represents a vector similarity score.
type FusedCandidate struct {
	Evidence    Evidence
	FusionScore float64
	Sources     []string
}

// ReciprocalRankFusion merges ranked lists while preserving the first
// candidate for each chunk ID. A candidate appearing in multiple lists gets
// the sum of 1/(k+rank), with k=60 from the standard RRF formulation. The
// result is deterministic for equal scores (chunk ID is the final tie-break).
// Empty or duplicate entries in one list do not inflate the score.
func ReciprocalRankFusion(lists ...[]RankedCandidate) []FusedCandidate {
	weights := make([]float64, len(lists))
	for i := range weights {
		weights[i] = 1
	}
	return WeightedReciprocalRankFusion(weights, lists...)
}

// WeightedReciprocalRankFusion compares ranks rather than incompatible raw
// scores. Production uses dense:BM25 = .7:.3; each lane contributes once.
func WeightedReciprocalRankFusion(weights []float64, lists ...[]RankedCandidate) []FusedCandidate {
	const k = 60.0
	byID := make(map[string]*FusedCandidate)
	seen := make(map[string]map[string]struct{})
	for listIndex, list := range lists {
		weight := 1.0
		if listIndex < len(weights) {
			weight = weights[listIndex]
		}
		if weight <= 0 {
			continue
		}
		for index, candidate := range list {
			id := candidate.Evidence.ID
			if id == "" {
				continue
			}
			source := candidate.Source
			if source == "" {
				source = "default"
			}
			if seen[id] == nil {
				seen[id] = make(map[string]struct{})
			}
			if _, exists := seen[id][source]; exists {
				continue
			}
			seen[id][source] = struct{}{}
			rank := candidate.Rank
			if rank <= 0 {
				rank = index + 1
			}
			fused := byID[id]
			if fused == nil {
				copyEvidence := candidate.Evidence
				fused = &FusedCandidate{Evidence: copyEvidence}
				byID[id] = fused
			}
			fused.FusionScore += weight / (k + float64(rank))
			if source == "SPARSE_VECTOR" || source == "DENSE_VECTOR" {
				fused.Evidence.VectorScore = candidate.Evidence.VectorScore
			}
			if source == "FULLTEXT" || source == "BM25" {
				fused.Evidence.Score = candidate.Evidence.Score
			}
			if !contains(fused.Sources, source) {
				fused.Sources = append(fused.Sources, source)
			}
		}
	}
	out := make([]FusedCandidate, 0, len(byID))
	for _, candidate := range byID {
		sort.Strings(candidate.Sources)
		out = append(out, *candidate)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].FusionScore != out[j].FusionScore {
			return out[i].FusionScore > out[j].FusionScore
		}
		return out[i].Evidence.ID < out[j].Evidence.ID
	})
	return out
}

func contains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
