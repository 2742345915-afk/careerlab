# Retrieval Ranking

The search service builds authorized candidates from three independent lanes:
Qdrant dense vectors, MySQL BM25, and a local sparse lexical index. BM25
statistics and all candidate hydration use the same SQL authorization filters
for source validity, purpose, current approved version and readiness. Qdrant
payloads contain identifiers and source metadata only; result text is loaded
from MySQL and checked again before return.

Production fusion is weighted reciprocal rank fusion with dense weight 0.7,
BM25 weight 0.3, and smoothing constant 60. The application selects its local
Qwen/Ollama and Qdrant defaults; clients cannot select a model or stage. The
local sparse lane is a degraded compatibility path, not a semantic embedding.
Dense and keyword failures are reported independently; one healthy lane can
serve results, while two failed lanes return an error. Ollama scoring is a
structured relevance adapter, not a specialized cross-encoder.

`go run ./cmd/rag-eval -cases <json> -k 5` compares VECTOR, LINEAR and RRF
against operator-supplied labels. See [RAG pipeline documentation](../../../../docs/rag-pipeline.md)
for configuration, parsing constraints, evaluation and deployment limitations.
