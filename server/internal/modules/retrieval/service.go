// Package retrieval selects currently authorized public knowledge evidence.
// The application owns the hybrid policy and every fallback; clients do not
// select stages. No vector score is invented.
package retrieval

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

type Evidence struct {
	ID            string   `json:"id"`
	VersionID     string   `json:"versionId"`
	DocumentID    string   `json:"documentId"`
	SourceID      string   `json:"sourceId"`
	SourceVersion int      `json:"sourceVersion"`
	AllowDerived  bool     `json:"allowDerived"`
	Title         string   `json:"title"`
	ContentType   string   `json:"contentType"`
	Text          string   `json:"text"`
	Ordinal       int      `json:"ordinal"`
	Version       int      `json:"version"`
	OriginalURL   string   `json:"originalUrl"`
	Score         float64  `json:"score"`
	VectorScore   float64  `json:"vectorScore"`
	FusionScore   float64  `json:"fusionScore"`
	RankSources   []string `json:"rankSources"`
}

// Ref is a frozen dependency, never a stored copy of source text. Source
// permissions have an independent revision even when document text is unchanged.
type Ref struct {
	ID            string `json:"id"`
	VersionID     string `json:"versionId"`
	DocumentID    string `json:"documentId"`
	SourceID      string `json:"sourceId"`
	SourceVersion int    `json:"sourceVersion"`
	Version       int    `json:"version"`
	TextHash      string `json:"textHash"`
	Purpose       string `json:"purpose"`
	DerivedUse    bool   `json:"derivedUse,omitempty"`
}

func Reference(e Evidence, purpose string) Ref {
	h := sha256.Sum256([]byte(e.Text))
	return Ref{ID: e.ID, VersionID: e.VersionID, DocumentID: e.DocumentID, SourceID: e.SourceID, SourceVersion: e.SourceVersion, Version: e.Version, TextHash: hex.EncodeToString(h[:]), Purpose: purpose}
}

type Queryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}
type Result struct {
	Items           []Evidence `json:"items"`
	Strategy        string     `json:"strategy"`
	Purpose         string     `json:"purpose"`
	VectorAvailable bool       `json:"vectorAvailable"`
	DenseAvailable  bool       `json:"denseAvailable"`
	Reranked        bool       `json:"reranked"`
	Degraded        []string   `json:"degraded,omitempty"`
}
type Service struct {
	DB       *sql.DB
	Pipeline *Pipeline
}

const Strategy = "HYBRID_WEIGHTED_RRF"

// Search checks source dates, current version, purpose and readiness in the
// SQL query, then rechecks returned IDs immediately before response. A source
// revoke never waits for chunk cleanup or a cache TTL. Private resumes are absent.
func (s *Service) Search(ctx context.Context, query, purpose, contentType string, limit int) (Result, error) {
	return SearchTx(WithPipeline(ctx, s.Pipeline), s.DB, query, purpose, contentType, limit)
}

// SearchTx reuses the owning operation's connection; it never borrows another
// pool connection while the core transaction is held.
func SearchTx(ctx context.Context, q Queryer, query, purpose, contentType string, limit int) (Result, error) {
	result := Result{Items: []Evidence{}, Strategy: Strategy, Purpose: purpose}
	query = strings.TrimSpace(query)
	if query == "" || len([]rune(query)) > 300 {
		return result, &Error{400, "INVALID_QUERY", "查询需为1至300字符"}
	}
	if purpose != "DISPLAY" && purpose != "MODEL" {
		return result, &Error{400, "INVALID_PURPOSE", "检索用途需为DISPLAY或MODEL"}
	}
	if contentType != "" && contentType != "EXPERIENCE" && contentType != "TECHNICAL" {
		return result, &Error{400, "INVALID_TYPE", "资料类型无效"}
	}
	if limit < 1 || limit > 20 {
		limit = 8
	}
	condition := "s.allow_display=TRUE AND v.allow_display=TRUE"
	if purpose == "MODEL" {
		condition = "s.allow_model=TRUE AND v.allow_model=TRUE"
	}
	joinsClause := ` JOIN knowledge_versions v ON v.id=c.version_id JOIN knowledge_documents d ON d.id=v.document_id JOIN knowledge_sources s ON s.id=d.source_id `
	fromClause := ` FROM knowledge_chunks c` + joinsClause
	filterClause := `d.state='ACTIVE' AND s.state='ACTIVE' AND s.allow_storage=TRUE AND (s.valid_from IS NULL OR s.valid_from<=UTC_TIMESTAMP(6)) AND (s.valid_until IS NULL OR s.valid_until>UTC_TIMESTAMP(6)) AND v.version=d.current_version AND v.review_status='APPROVED' AND v.index_status='READY' AND ` + condition + ` AND (?='' OR v.content_type=?)`
	pool := limit * 4
	if pool < 24 {
		pool = 24
	}
	if pool > 80 {
		pool = 80
	}
	pipeline := pipelineFrom(ctx)
	original := query
	if purpose == "MODEL" && pipeline != nil && pipeline.RewriteModel != "" {
		stage, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
		rewritten, rewriteErr := pipeline.Rewrite(stage, query)
		cancel()
		if rewriteErr == nil {
			query = rewritten
		} else {
			result.Degraded = append(result.Degraded, "REWRITE_FAILED")
		}
	}
	keyword, keywordErr := queryBM25(ctx, q, fromClause, filterClause, original, contentType, pool)
	if keywordErr != nil || len(keyword) == 0 {
		if keywordErr != nil {
			result.Degraded = append(result.Degraded, "BM25_FAILED")
		}
		keyword, keywordErr = queryCandidates(ctx, q, fromClause, filterClause, original, contentType, pool, true)
	}
	like := "%" + escapeLike(original) + "%"
	if len(keyword) == 0 {
		keyword, keywordErr = queryCandidates(ctx, q, fromClause, filterClause, like, contentType, pool, false)
	}
	var vector []RankedCandidate
	var vectorErr error
	useDense := purpose == "MODEL" && pipeline != nil && pipeline.Dense != nil
	if useDense {
		stage, cancel := context.WithTimeout(ctx, 2*time.Second)
		vector, vectorErr = queryDenseCandidates(stage, q, pipeline.Dense, fromClause, filterClause, query, contentType, pool)
		cancel()
		result.DenseAvailable = vectorErr == nil
		if vectorErr != nil {
			result.Degraded = append(result.Degraded, "DENSE_FAILED")
		}
	}
	// A failed dense lane must not quietly become a lexical vector and then
	// receive the 70% semantic weight. In the configured pipeline, the healthy
	// keyword lane alone serves a dense failure (and vice versa). Local sparse
	// retrieval remains the compatibility path for DISPLAY/isolated services.
	if !useDense {
		vector, vectorErr = queryVectorCandidates(ctx, q, joinsClause, filterClause, original, contentType, pool)
	}
	result.VectorAvailable = vectorErr == nil
	if keywordErr != nil {
		result.Degraded = append(result.Degraded, "KEYWORD_FAILED")
	}
	if vectorErr != nil {
		if !useDense {
			result.Degraded = append(result.Degraded, "SPARSE_FAILED")
		}
	}
	if keywordErr != nil && vectorErr != nil {
		return result, &Error{503, "RETRIEVAL_UNAVAILABLE", "全部检索通道不可用"}
	}
	fused := WeightedReciprocalRankFusion([]float64{.7, .3}, vector, keyword)
	mode, _ := ctx.Value(evaluationKey{}).(string)
	if mode == "VECTOR" {
		fused = WeightedReciprocalRankFusion([]float64{1}, vector)
	}
	if mode == "LINEAR" {
		fused = linearFusion(vector, keyword)
	}
	// Revalidate before sending text to the reranker. Resolve is also repeated
	// at model generation/commit by the existing evidence-package boundary.
	verified := []FusedCandidate{}
	for _, candidate := range fused {
		e := candidate.Evidence
		if _, resolveErr := Resolve(ctx, q, []Ref{Reference(e, purpose)}, purpose, false); resolveErr == nil {
			verified = append(verified, candidate)
		} else if _, typed := resolveErr.(*Error); !typed {
			return result, resolveErr
		}
	}
	fused = verified
	if len(fused) > 24 {
		fused = fused[:24]
	}
	if mode == "" && purpose == "MODEL" && pipeline != nil && pipeline.RerankModel != "" && len(fused) > 0 {
		stage, cancel := context.WithTimeout(ctx, 2*time.Second)
		ranked, rankErr := pipeline.Rerank(stage, original, fused)
		cancel()
		if rankErr == nil {
			fused = ranked
			result.Reranked = true
		} else {
			result.Degraded = append(result.Degraded, "RERANK_FAILED")
		}
	}
	if len(fused) > limit {
		fused = fused[:limit]
	}
	for _, candidate := range fused {
		evidence := candidate.Evidence
		evidence.FusionScore = candidate.FusionScore
		evidence.RankSources = candidate.Sources
		result.Items = append(result.Items, evidence)
	}
	current := []Evidence{}
	for _, e := range result.Items {
		var ok int
		err := q.QueryRowContext(ctx, `SELECT COUNT(*)`+fromClause+` WHERE `+filterClause+` AND c.id=? AND s.version=?`, contentType, contentType, e.ID, e.SourceVersion).Scan(&ok)
		if err != nil {
			return result, err
		}
		if ok == 1 {
			current = append(current, e)
		}
	}
	result.Items = current
	return result, nil
}

func queryVectorCandidates(ctx context.Context, q Queryer, joinsClause, filterClause, query, contentType string, limit int) ([]RankedCandidate, error) {
	features, _ := normalizedVector(query)
	if len(features) == 0 {
		return []RankedCandidate{}, nil
	}
	values := make([]string, len(features))
	args := make([]any, 0, len(features)*2+3)
	for i, feature := range features {
		if i == 0 {
			values[i] = "SELECT ? AS term_hash, ? AS weight"
		} else {
			values[i] = "SELECT ?, ?"
		}
		args = append(args, VectorTermHash(feature.Term), feature.Weight)
	}
	args = append(args, contentType, contentType, limit)
	rows, err := q.QueryContext(ctx, `SELECT c.id,v.id,d.id,s.id,s.version,(s.allow_summary AND s.allow_display AND v.allow_display),v.title,v.content_type,c.body,c.ordinal,v.version,v.original_url,vs.score/NULLIF(c.vector_norm,0) AS score FROM knowledge_chunks c JOIN (SELECT ct.chunk_id,SUM(qv.weight*ct.weight) AS score FROM knowledge_chunk_terms ct JOIN (`+strings.Join(values, " UNION ALL ")+`) qv ON qv.term_hash=ct.term_hash GROUP BY ct.chunk_id) vs ON vs.chunk_id=c.id`+joinsClause+` WHERE `+filterClause+` AND c.vector_norm>0 AND vs.score>0 ORDER BY score DESC,c.id LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []RankedCandidate{}
	for rows.Next() {
		var e Evidence
		if err := rows.Scan(&e.ID, &e.VersionID, &e.DocumentID, &e.SourceID, &e.SourceVersion, &e.AllowDerived, &e.Title, &e.ContentType, &e.Text, &e.Ordinal, &e.Version, &e.OriginalURL, &e.Score); err != nil {
			return nil, err
		}
		e.VectorScore = e.Score
		e.Score = 0
		out = append(out, RankedCandidate{Evidence: e, Rank: len(out) + 1, Source: "SPARSE_VECTOR"})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func queryCandidates(ctx context.Context, q Queryer, fromClause, filterClause, query, contentType string, limit int, fulltext bool) ([]RankedCandidate, error) {
	selectScore := "0"
	condition := "c.body LIKE ? ESCAPE '!'"
	order := "v.id,c.ordinal"
	source := "KEYWORD"
	args := []any{contentType, contentType, query}
	if fulltext {
		selectScore = "MATCH(c.body) AGAINST(? IN NATURAL LANGUAGE MODE)"
		condition = "MATCH(c.body) AGAINST(? IN NATURAL LANGUAGE MODE)>0"
		order = "score DESC,v.id,c.ordinal"
		source = "FULLTEXT"
		args = []any{query, contentType, contentType, query}
	}
	args = append(args, limit)
	rows, err := q.QueryContext(ctx, `SELECT c.id,v.id,d.id,s.id,s.version,(s.allow_summary AND s.allow_display AND v.allow_display),v.title,v.content_type,c.body,c.ordinal,v.version,v.original_url,`+selectScore+` AS score`+fromClause+` WHERE `+filterClause+` AND `+condition+` ORDER BY `+order+` LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []RankedCandidate{}
	for rows.Next() {
		var e Evidence
		if err := rows.Scan(&e.ID, &e.VersionID, &e.DocumentID, &e.SourceID, &e.SourceVersion, &e.AllowDerived, &e.Title, &e.ContentType, &e.Text, &e.Ordinal, &e.Version, &e.OriginalURL, &e.Score); err != nil {
			return nil, err
		}
		out = append(out, RankedCandidate{Evidence: e, Rank: len(out) + 1, Source: source})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// Resolve rechecks every dependency, including material the model did not cite.
// Locking reads are used at commit so revocation and commit have a definite
// ordering; source/version/chunk rows stay shared-locked through transaction end.
func Resolve(ctx context.Context, q Queryer, refs []Ref, purpose string, lock bool) ([]Evidence, error) {
	items := []Evidence{}
	if (purpose != "MODEL" && purpose != "DISPLAY") || len(refs) > 20 {
		return nil, &Error{400, "INVALID_EVIDENCE", "证据包无效"}
	}
	condition := "s.allow_model=TRUE AND v.allow_model=TRUE"
	if purpose == "DISPLAY" {
		condition = "s.allow_display=TRUE AND v.allow_display=TRUE"
	}
	suffix := ""
	if lock {
		suffix = " FOR SHARE"
	}
	for _, ref := range refs {
		if ref.Purpose != purpose {
			return nil, &Error{409, "RETRIEVAL_EVIDENCE_CHANGED", "检索用途已变化"}
		}
		// Governance mutations lock the source first. Take the same first lock
		// before document/version/chunk locks to avoid a revoke/commit inversion.
		sourceCondition := "allow_model=TRUE"
		if purpose == "DISPLAY" {
			sourceCondition = "allow_display=TRUE"
		}
		rowCondition := condition
		if ref.DerivedUse {
			sourceCondition += " AND allow_summary=TRUE AND allow_display=TRUE"
			rowCondition += " AND v.allow_display=TRUE"
		}
		var sourceVersion int
		err := q.QueryRowContext(ctx, `SELECT version FROM knowledge_sources WHERE id=? AND state='ACTIVE' AND allow_storage=TRUE AND (valid_from IS NULL OR valid_from<=UTC_TIMESTAMP(6)) AND (valid_until IS NULL OR valid_until>UTC_TIMESTAMP(6)) AND `+sourceCondition+suffix, ref.SourceID).Scan(&sourceVersion)
		if err == sql.ErrNoRows || err == nil && sourceVersion != ref.SourceVersion {
			return nil, &Error{409, "RETRIEVAL_EVIDENCE_CHANGED", "检索来源或用途版本已变化"}
		}
		if err != nil {
			return nil, err
		}
		var e Evidence
		err = q.QueryRowContext(ctx, `SELECT c.id,v.id,d.id,s.id,s.version,v.title,v.content_type,c.body,c.ordinal,v.version,v.original_url FROM knowledge_chunks c JOIN knowledge_versions v ON v.id=c.version_id JOIN knowledge_documents d ON d.id=v.document_id JOIN knowledge_sources s ON s.id=d.source_id WHERE c.id=? AND d.state='ACTIVE' AND s.state='ACTIVE' AND s.allow_storage=TRUE AND (s.valid_from IS NULL OR s.valid_from<=UTC_TIMESTAMP(6)) AND (s.valid_until IS NULL OR s.valid_until>UTC_TIMESTAMP(6)) AND v.version=d.current_version AND v.review_status='APPROVED' AND v.index_status='READY' AND `+rowCondition+suffix, ref.ID).Scan(&e.ID, &e.VersionID, &e.DocumentID, &e.SourceID, &e.SourceVersion, &e.Title, &e.ContentType, &e.Text, &e.Ordinal, &e.Version, &e.OriginalURL)
		if err == sql.ErrNoRows {
			return nil, &Error{409, "RETRIEVAL_EVIDENCE_CHANGED", "检索来源已撤回、过期、删除或用途失效"}
		}
		if err != nil {
			return nil, err
		}
		e.AllowDerived = ref.DerivedUse
		actual := Reference(e, purpose)
		actual.DerivedUse = ref.DerivedUse
		if actual != ref {
			return nil, &Error{409, "RETRIEVAL_EVIDENCE_CHANGED", "检索来源或内容版本已变化"}
		}
		items = append(items, e)
	}
	return items, nil
}
func escapeLike(s string) string {
	return strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(s)
}

type Error struct {
	Status        int
	Code, Message string
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }
func New(db *sql.DB, authenticate func(*http.Request) (string, error), token string, pipelines ...*Pipeline) http.Handler {
	service := &Service{DB: db}
	if len(pipelines) > 0 {
		service.Pipeline = pipelines[0]
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/knowledge/search", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		deny := func(status int, code, msg string) {
			w.WriteHeader(status)
			json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": code, "message": msg}})
		}
		if db == nil {
			deny(503, "DATABASE_REQUIRED", "检索需配置MySQL")
			return
		}
		actor, err := authenticate(r)
		if err != nil || actor == "" {
			deny(401, "UNAUTHENTICATED", "请先登录")
			return
		}
		purpose := r.URL.Query().Get("purpose")
		if purpose == "" {
			purpose = "DISPLAY"
		}
		if purpose == "MODEL" && (token == "" || subtle.ConstantTimeCompare([]byte(token), []byte(r.Header.Get("X-Service-Token"))) != 1) {
			deny(403, "SERVICE_AUTH_REQUIRED", "模型证据仅向可信服务开放")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		result, err := service.Search(ctx, r.URL.Query().Get("query"), purpose, r.URL.Query().Get("contentType"), 8)
		if err != nil {
			if typed, ok := err.(*Error); ok {
				deny(typed.Status, typed.Code, typed.Message)
			} else {
				deny(503, "RETRIEVAL_UNAVAILABLE", "检索暂不可用")
			}
			return
		}
		json.NewEncoder(w).Encode(result)
	})
	return mux
}
