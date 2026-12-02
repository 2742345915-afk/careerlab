package retrieval

import (
	"crypto/sha256"
	"encoding/hex"
	"math"
	"sort"
	"strings"
	"unicode"
)

const maxVectorFeatures = 512

// VectorFeature is a normalized lexical feature stored in MySQL's sparse
// posting table. This is a local sparse vector, not a neural embedding.
type VectorFeature struct {
	Term   string
	Weight float64
}

// SparseVector builds stable CJK character n-grams and whole identifier
// tokens. The bounded feature set keeps index growth predictable.
func SparseVector(text string) ([]VectorFeature, float64) {
	counts := map[string]int{}
	runes := []rune(strings.ToLower(text))
	for i := 0; i < len(runes); {
		if isCJK(runes[i]) {
			start := i
			for i < len(runes) && isCJK(runes[i]) {
				counts[string(runes[i])]++
				i++
			}
			for n := start; n+1 < i; n++ {
				counts[string(runes[n:n+2])]++
			}
			continue
		}
		if unicode.IsLetter(runes[i]) || unicode.IsDigit(runes[i]) {
			start := i
			for i < len(runes) && (unicode.IsLetter(runes[i]) || unicode.IsDigit(runes[i]) || runes[i] == '_' || runes[i] == '-') {
				i++
			}
			term := strings.Trim(string(runes[start:i]), "_-")
			if term != "" {
				counts[term]++
			}
			continue
		}
		i++
	}
	features := make([]VectorFeature, 0, len(counts))
	for term, count := range counts {
		features = append(features, VectorFeature{Term: term, Weight: math.Log1p(float64(count))})
	}
	if len(features) > maxVectorFeatures {
		sort.Slice(features, func(i, j int) bool {
			if features[i].Weight != features[j].Weight {
				return features[i].Weight > features[j].Weight
			}
			return features[i].Term < features[j].Term
		})
		features = features[:maxVectorFeatures]
	}
	sort.Slice(features, func(i, j int) bool { return features[i].Term < features[j].Term })
	var normSquared float64
	for _, feature := range features {
		normSquared += feature.Weight * feature.Weight
	}
	return features, math.Sqrt(normSquared)
}

func VectorTermHash(term string) string {
	digest := sha256.Sum256([]byte(strings.ToLower(term)))
	return hex.EncodeToString(digest[:16])
}

func normalizedVector(text string) ([]VectorFeature, float64) {
	features, norm := SparseVector(text)
	if norm == 0 {
		return features, 0
	}
	for i := range features {
		features[i].Weight /= norm
	}
	return features, norm
}

func isCJK(r rune) bool {
	return (r >= 0x3400 && r <= 0x4dbf) || (r >= 0x4e00 && r <= 0x9fff) ||
		(r >= 0xf900 && r <= 0xfaff) || (r >= 0x20000 && r <= 0x3134f)
}
