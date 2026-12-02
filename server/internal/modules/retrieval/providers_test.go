package retrieval

import (
	"context"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/http/httptest"

	"sync/atomic"
	"testing"
)

func TestDenseEmbeddingRejectsWrongDimensionsAndNonFiniteValues(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.Write([]byte(`{"data":[{"index":0,"embedding":[1]}]}`))
	}))
	defer server.Close()
	d := &Dense{BaseURL: server.URL, Model: "test", Dimensions: 2}
	if _, err := d.Embed(context.Background(), []string{"x"}); err == nil {
		t.Fatal("wrong-dimensional embedding accepted")
	}
}

func TestEmbeddingValidatesEveryBatchIndexAndValue(t *testing.T) {
	for _, body := range []string{`{"data":[{"index":0,"embedding":[1,null]}]}`, `{"data":[{"index":0,"embedding":[0,0]}]}`, `{"data":[{"index":8,"embedding":[1,2]}]}`, `{"data":[]}`} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, body) }))
		d := &Dense{BaseURL: server.URL, Dimensions: 2}
		if _, err := d.Embed(context.Background(), []string{"x"}); err == nil {
			t.Fatalf("bad embedding accepted: %s", body)
		}
		server.Close()
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-key" {
			t.Error("embedding credentials omitted")
		}
		io.WriteString(w, `{"data":[{"index":1,"embedding":[3,4]},{"index":0,"embedding":[1,2]}]}`)
	}))
	defer server.Close()
	d := &Dense{BaseURL: server.URL, Key: "test-key", Dimensions: 2}
	out, err := d.Embed(context.Background(), []string{"a", "b"})
	if err != nil || out[0][0] != 1 || out[1][0] != 3 {
		t.Fatalf("embedding batch order wrong: %v %v", out, err)
	}
}

func TestProviderRetryOnlyTransientErrors(t *testing.T) {
	for _, status := range []int{400, 401, 429, 500} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1); w.WriteHeader(status) }))
			defer server.Close()
			err := jsonRequest(context.Background(), nil, "POST", server.URL, "", "", nil, nil)
			want := int32(1)
			if status == 429 || status >= 500 {
				want = 2
			}
			if err == nil || calls.Load() != want {
				t.Fatalf("unexpected retry: %v %d", err, calls.Load())
			}
		})
	}
}

func TestOllamaRerankPreservesEvidenceAndRejectsMalformedScores(t *testing.T) {
	input := []FusedCandidate{{Evidence: Evidence{ID: "a", Text: "a body", SourceVersion: 7}, FusionScore: .1}, {Evidence: Evidence{ID: "b", Text: "direct comparison"}, FusionScore: .05}}
	for _, payload := range []string{`{"scores":[{"id":"a","score":0.1},{"id":"b","score":0.9}]}`, `{"scores":[{"id":"a"},{"id":"b","score":0.9}]}`, `{"scores":[{"id":"a","score":0.1},{"id":"a","score":0.9}]}`, `{"scores":[{"id":"x","score":0.1},{"id":"b","score":0.9}]}`, `{"scores":[{"id":"a","score":-1},{"id":"b","score":0.9}]}`} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			if body["stream"] != false || body["format"] == nil {
				t.Error("structured non-streaming request missing")
			}
			json.NewEncoder(w).Encode(map[string]any{"message": map[string]string{"content": payload}})
		}))
		p := &Pipeline{OllamaURL: server.URL, RerankModel: "rerank"}
		out, err := p.Rerank(context.Background(), "query", input)
		server.Close()
		if payload == `{"scores":[{"id":"a","score":0.1},{"id":"b","score":0.9}]}` {
			if err != nil || out[0].Evidence.ID != "b" || out[1].Evidence.SourceVersion != 7 || out[1].FusionScore != .1 {
				t.Fatalf("valid rerank changed evidence: %#v %v", out, err)
			}
		} else if err == nil || out[0].Evidence.ID != "a" {
			t.Fatal("malformed rerank changed fusion order")
		}
	}
}

func TestWeightedRRFMatchesDocumentExample(t *testing.T) {
	out := WeightedReciprocalRankFusion([]float64{.7, .3}, []RankedCandidate{{Evidence: candidate("x"), Rank: 2, Source: "DENSE_VECTOR"}}, []RankedCandidate{{Evidence: candidate("x"), Rank: 5, Source: "BM25"}})
	want := .7/62 + .3/65
	if len(out) != 1 || math.Abs(out[0].FusionScore-want) > 1e-12 {
		t.Fatalf("weighted RRF: %#v", out)
	}
}

func TestQdrantCollectionValidationAndBoundedCreation(t *testing.T) {
	for _, status := range []int{200, 404} {
		var calls atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			if r.Method == "PUT" {
				w.Write([]byte(`{}`))
				return
			}
			if status == 404 {
				w.WriteHeader(404)
				return
			}
			io.WriteString(w, `{"result":{"config":{"params":{"vectors":{"size":999,"distance":"Cosine"}}}}}`)
		}))
		d := &Dense{QdrantURL: server.URL, Dimensions: 2}
		if err := d.Ensure(context.Background()); err == nil {
			t.Fatal("invalid collection accepted")
		}
		if calls.Load() > 3 {
			t.Fatal("collection creation retried indefinitely")
		}
		server.Close()
	}
}

func TestPipelineProfileChangesWithModelAndDimensions(t *testing.T) {
	a := &Dense{BaseURL: "https://embed.example", Model: "qwen", Dimensions: 1024}
	b := &Dense{BaseURL: "https://embed.example", Model: "qwen", Dimensions: 1536}
	if a.Profile() == b.Profile() {
		t.Fatal("different dimensions share vector profile")
	}
}

func TestPipelineUsesFixedApplicationDefaults(t *testing.T) {
	for _, key := range []string{"RAG_EMBEDDING_URL", "RAG_EMBEDDING_API_KEY", "RAG_EMBEDDING_MODEL", "RAG_EMBEDDING_DIMENSIONS", "RAG_QDRANT_URL", "RAG_QDRANT_API_KEY", "RAG_OLLAMA_URL", "RAG_REWRITE_MODEL", "RAG_RERANK_MODEL"} {
		t.Setenv(key, "")
	}
	p, err := PipelineFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	if p.Dense == nil || p.Dense.Model == "" || p.Dense.Dimensions == 0 || p.RewriteModel == "" || p.RerankModel == "" {
		t.Fatalf("application pipeline defaults are incomplete: %#v", p)
	}
}
