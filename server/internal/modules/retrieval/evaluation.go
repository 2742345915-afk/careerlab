package retrieval

import (
	"context"
	"errors"
	"math"
	"sort"
)

type evaluationKey struct{}

// SearchForEvaluation is operator-only; public HTTP search never accepts a
// ranking mode. All variants share candidate pools and authorization checks.
func (s *Service) SearchForEvaluation(ctx context.Context, query, purpose, contentType string, k int, mode string) (Result, error) {
	if mode != "VECTOR" && mode != "LINEAR" && mode != "RRF" {
		return Result{}, errors.New("invalid evaluation mode")
	}
	ctx = context.WithValue(WithPipeline(ctx, s.Pipeline), evaluationKey{}, mode)
	return SearchTx(ctx, s.DB, query, purpose, contentType, k)
}

func linearFusion(vector, keyword []RankedCandidate) []FusedCandidate {
	out := ReciprocalRankFusion(vector, keyword)
	scores := map[string]float64{}
	for lane, list := range [][]RankedCandidate{vector, keyword} {
		max := 0.0
		for _, c := range list {
			score := c.Evidence.Score
			if lane == 0 {
				score = c.Evidence.VectorScore
			}
			if score > max {
				max = score
			}
		}
		if max == 0 {
			continue
		}
		weight := .3
		if lane == 0 {
			weight = .7
		}
		for _, c := range list {
			score := c.Evidence.Score
			if lane == 0 {
				score = c.Evidence.VectorScore
			}
			scores[c.Evidence.ID] += weight * score / max
		}
	}
	for i := range out {
		out[i].FusionScore = scores[out[i].Evidence.ID]
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].FusionScore != out[j].FusionScore {
			return out[i].FusionScore > out[j].FusionScore
		}
		return out[i].Evidence.ID < out[j].Evidence.ID
	})
	return out
}

type RankingMetrics struct {
	Recall    float64 `json:"recallAtK"`
	Precision float64 `json:"precisionAtK"`
	MRR       float64 `json:"mrr"`
	NDCG      float64 `json:"ndcgAtK"`
}

func EvaluateRanking(ids, relevant []string, k int) RankingMetrics {
	m := RankingMetrics{}
	if k <= 0 || len(relevant) == 0 {
		return m
	}
	truth := map[string]bool{}
	for _, id := range relevant {
		if id != "" {
			truth[id] = true
		}
	}
	if len(truth) == 0 {
		return m
	}
	seen := map[string]bool{}
	hits := 0
	dcg := 0.0
	for i, id := range ids {
		if i >= k {
			break
		}
		if truth[id] && !seen[id] {
			hits++
			dcg += 1 / math.Log2(float64(i+2))
			if m.MRR == 0 {
				m.MRR = 1 / float64(i+1)
			}
		}
		seen[id] = true
	}
	m.Recall = float64(hits) / float64(len(truth))
	m.Precision = float64(hits) / float64(k)
	ideal := 0.0
	for i := 0; i < k && i < len(truth); i++ {
		ideal += 1 / math.Log2(float64(i+2))
	}
	if ideal > 0 {
		m.NDCG = dcg / ideal
	}
	return m
}
