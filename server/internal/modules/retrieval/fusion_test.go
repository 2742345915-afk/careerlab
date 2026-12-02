package retrieval

import (
	"math"
	"testing"
)

func candidate(id string) Evidence { return Evidence{ID: id, Text: "text-" + id} }

func TestReciprocalRankFusionMergesIndependentListsDeterministically(t *testing.T) {
	out := ReciprocalRankFusion(
		[]RankedCandidate{{Evidence: candidate("a"), Source: "keyword"}, {Evidence: candidate("b"), Source: "keyword"}},
		[]RankedCandidate{{Evidence: candidate("b"), Source: "semantic"}, {Evidence: candidate("c"), Source: "semantic"}},
	)
	if len(out) != 3 || out[0].Evidence.ID != "b" {
		t.Fatalf("unexpected fused order: %#v", out)
	}
	if len(out[0].Sources) != 2 || out[0].Sources[0] != "keyword" || out[0].Sources[1] != "semantic" {
		t.Fatalf("sources were not merged deterministically: %#v", out[0].Sources)
	}
	if out[0].FusionScore <= out[1].FusionScore {
		t.Fatalf("multi-list result did not outrank single-list result: %#v", out)
	}
	want := 1.0/62.0 + 1.0/61.0
	if math.Abs(out[0].FusionScore-want) > 1e-12 {
		t.Fatalf("unexpected RRF score: got %v want %v", out[0].FusionScore, want)
	}
}

func TestReciprocalRankFusionIgnoresDuplicateSourceEntriesAndEmptyIDs(t *testing.T) {
	out := ReciprocalRankFusion([]RankedCandidate{
		{Evidence: candidate("b"), Rank: 2, Source: "keyword"},
		{Evidence: candidate("b"), Rank: 1, Source: "keyword"},
		{Evidence: Evidence{}, Source: "keyword"},
	})
	if len(out) != 1 || out[0].Evidence.ID != "b" {
		t.Fatalf("duplicate/empty candidates were not filtered: %#v", out)
	}
	if math.Abs(out[0].FusionScore-1.0/62.0) > 1e-12 {
		t.Fatalf("duplicate source changed score: %v", out[0].FusionScore)
	}
}

func TestReciprocalRankFusionTieBreaksByChunkID(t *testing.T) {
	out := ReciprocalRankFusion([]RankedCandidate{
		{Evidence: candidate("z"), Rank: 1, Source: "keyword"},
		{Evidence: candidate("a"), Rank: 1, Source: "keyword"},
	})
	if len(out) != 2 || out[0].Evidence.ID != "a" || out[1].Evidence.ID != "z" {
		t.Fatalf("tie order is not deterministic: %#v", out)
	}
}
