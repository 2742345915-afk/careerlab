package retrieval

import (
	"math"
	"testing"
)

func TestEvaluationUsesKnownRelevanceAndDoesNotRewardDuplicates(t *testing.T) {
	m := EvaluateRanking([]string{"wrong", "a", "a", "b"}, []string{"a", "b"}, 4)
	if m.Recall != 1 || m.Precision != .5 || m.MRR != .5 || math.Abs(m.NDCG-((1/math.Log2(3)+1/math.Log2(5))/(1+1/math.Log2(3)))) > 1e-12 {
		t.Fatalf("metrics incorrect: %#v", m)
	}
}
