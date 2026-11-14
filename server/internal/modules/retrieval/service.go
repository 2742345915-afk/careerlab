// Package retrieval selects currently authorized public knowledge evidence.
// MySQL FULLTEXT/ngram is the active implementation; no vector score is invented.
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
	ID            string  `json:"id"`
	VersionID     string  `json:"versionId"`
	DocumentID    string  `json:"documentId"`
	SourceID      string  `json:"sourceId"`
	SourceVersion int     `json:"sourceVersion"`
	AllowDerived  bool    `json:"allowDerived"`
	Title         string  `json:"title"`
	ContentType   string  `json:"contentType"`
	Text          string  `json:"text"`
	Ordinal       int     `json:"ordinal"`
	Version       int     `json:"version"`
	OriginalURL   string  `json:"originalUrl"`
	Score         float64 `json:"score"`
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
}
type Service struct{ DB *sql.DB }

// Search checks source dates, current version, purpose and readiness in the
// SQL query, then rechecks returned IDs immediately before response. A source
// revoke never waits for chunk cleanup or a cache TTL. Private resumes are absent.
func (s *Service) Search(ctx context.Context, query, purpose, contentType string, limit int) (Result, error) {
	return SearchTx(ctx, s.DB, query, purpose, contentType, limit)
}

// SearchTx reuses the owning operation's connection; it never borrows another
// pool connection while the core transaction is held.
func SearchTx(ctx context.Context, q Queryer, query, purpose, contentType string, limit int) (Result, error) {
	result := Result{Items: []Evidence{}, Strategy: "MYSQL_FULLTEXT_NGRAM_KEYWORD", Purpose: purpose, VectorAvailable: false}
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
	where := ` FROM knowledge_chunks c JOIN knowledge_versions v ON v.id=c.version_id JOIN knowledge_documents d ON d.id=v.document_id JOIN knowledge_sources s ON s.id=d.source_id WHERE d.state='ACTIVE' AND s.state='ACTIVE' AND s.allow_storage=TRUE AND (s.valid_from IS NULL OR s.valid_from<=UTC_TIMESTAMP(6)) AND (s.valid_until IS NULL OR s.valid_until>UTC_TIMESTAMP(6)) AND v.version=d.current_version AND v.review_status='APPROVED' AND v.index_status='READY' AND ` + condition + ` AND (?='' OR v.content_type=?) `
	// LIKE is a bounded keyword fallback for one-character Chinese/technical
	// identifiers that the configured ngram token size cannot emit.
	like := "%" + escapeLike(query) + "%"
	rows, err := q.QueryContext(ctx, `SELECT c.id,v.id,d.id,s.id,s.version,(s.allow_summary AND s.allow_display AND v.allow_display),v.title,v.content_type,c.body,c.ordinal,v.version,v.original_url,MATCH(c.body) AGAINST(? IN NATURAL LANGUAGE MODE) AS score`+where+` AND (MATCH(c.body) AGAINST(? IN NATURAL LANGUAGE MODE)>0 OR c.body LIKE ? ESCAPE '!') ORDER BY score DESC,v.id,c.ordinal LIMIT ?`, query, contentType, contentType, query, like, limit)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	for rows.Next() {
		var e Evidence
		if err = rows.Scan(&e.ID, &e.VersionID, &e.DocumentID, &e.SourceID, &e.SourceVersion, &e.AllowDerived, &e.Title, &e.ContentType, &e.Text, &e.Ordinal, &e.Version, &e.OriginalURL, &e.Score); err != nil {
			return result, err
		}
		result.Items = append(result.Items, e)
	}
	if err = rows.Err(); err != nil {
		return result, err
	}
	rows.Close()
	current := []Evidence{}
	for _, e := range result.Items {
		var ok int
		err = q.QueryRowContext(ctx, `SELECT COUNT(*)`+where+` AND c.id=? AND s.version=?`, contentType, contentType, e.ID, e.SourceVersion).Scan(&ok)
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
func New(db *sql.DB, authenticate func(*http.Request) (string, error), token string) http.Handler {
	service := &Service{DB: db}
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
