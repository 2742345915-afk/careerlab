package retrieval

import (
	"math"
	"strings"
	"testing"
)

func TestSparseVectorIsStableAndSeparatesIdentifiers(t *testing.T) {
	a, normA := SparseVector("Redis 缓存 cache-key")
	b, normB := SparseVector("Redis 缓存 cache_key")
	if normA == 0 || normB == 0 || len(a) == 0 || len(b) == 0 {
		t.Fatal("expected non-empty vectors")
	}
	if VectorTermHash("Redis") != VectorTermHash("redis") {
		t.Fatal("identifier normalization should be case insensitive")
	}
	if VectorTermHash("user_id") == VectorTermHash("userid") {
		t.Fatal("distinct identifiers unexpectedly collided")
	}
	first, _ := SparseVector("MySQL 事务")
	second, _ := SparseVector("MySQL 事务")
	if len(first) != len(second) {
		t.Fatal("same text produced different dimensions")
	}
	for i := range first {
		if first[i] != second[i] {
			t.Fatalf("same text produced unstable feature %d", i)
		}
	}
}

func TestSparseVectorBoundsFeatureCountAndNormalizesQuery(t *testing.T) {
	text := strings.Repeat("中文检索特征MysqlRedisRabbitMQ事务一致性", 120)
	features, norm := SparseVector(text)
	if len(features) > maxVectorFeatures || norm <= 0 {
		t.Fatalf("vector bound or norm failed: count=%d norm=%f", len(features), norm)
	}
	query, _ := normalizedVector("中文检索")
	var length float64
	for _, feature := range query {
		length += feature.Weight * feature.Weight
	}
	if math.Abs(length-1) > 1e-12 {
		t.Fatalf("query vector is not unit normalized: %f", length)
	}
}

func TestSparseVectorIgnoresPunctuationOnlyInput(t *testing.T) {
	features, norm := SparseVector("...---___!!!")
	if len(features) != 0 || norm != 0 {
		t.Fatalf("punctuation generated vector features: %#v %f", features, norm)
	}
}
