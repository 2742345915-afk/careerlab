package knowledge_test

import (
	"careerlab/server/internal/modules/knowledge"
	"careerlab/server/internal/modules/retrieval"
	mysqlplatform "careerlab/server/internal/platform/mysql"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type brokenLane struct {
	*sql.DB
	keyword, vector bool
}

func (q brokenLane) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	if q.keyword && (strings.HasPrefix(query, "WITH eligible") || strings.Contains(query, "MATCH(c.body)") || strings.Contains(query, "c.body LIKE")) {
		return nil, errors.New("fixture keyword failure")
	}
	if q.vector && strings.Contains(query, "knowledge_chunk_terms ct JOIN (") {
		return nil, errors.New("fixture sparse failure")
	}
	return q.DB.QueryContext(ctx, query, args...)
}

func TestMySQLDenseIndexHydrationFallbackAndDurableDeletion(t *testing.T) {
	if os.Getenv("MYSQL_TEST_DSN") == "" {
		t.Skip("MYSQL_TEST_DSN required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	db, err := mysqlplatform.Open(ctx, os.Getenv("MYSQL_TEST_DSN"), "", true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	owner, source, doc, version, chunk := knowledge.ID("rag_owner"), knowledge.ID("rag_source"), knowledge.ID("rag_doc"), knowledge.ID("rag_ver"), knowledge.ID("rag_chunk")
	body := "受控组件状态归React管理；非受控组件从DOM读取值。唯一检索标识 " + chunk
	statements := []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO account_users(id,email,payload) VALUES(?,?,JSON_OBJECT('id',?))`, []any{owner, owner + "@test.invalid", owner}},
		{`INSERT INTO knowledge_sources(id,name,kind,rights_holder,license_evidence,contact,allow_storage,allow_model,allow_display,allow_summary,created_by) VALUES(?,'fixture','ORIGINAL','fixture','test','fixture@test.invalid',TRUE,TRUE,TRUE,TRUE,?)`, []any{source, owner}},
		{`INSERT INTO knowledge_documents(id,source_id) VALUES(?,?)`, []any{doc, source}},
		{`INSERT INTO knowledge_versions(id,document_id,version,content_type,title,body,content_hash,rights_statement,job_direction,discussion,tags,allow_model,allow_display,review_status,index_status,created_by) VALUES(?,?,1,'TECHNICAL','fixture',?,?,'fixture','test','',JSON_ARRAY(),TRUE,TRUE,'APPROVED','READY',?)`, []any{version, doc, body, knowledge.Hash(body), owner}},
	}
	for _, s := range statements {
		if _, err = db.ExecContext(ctx, s.sql, s.args...); err != nil {
			t.Fatal(err)
		}
	}
	features, norm := retrieval.SparseVector(body)
	length := 0
	for _, f := range features {
		length += int(math.Round(math.Expm1(f.Weight)))
	}
	if _, err = db.ExecContext(ctx, `INSERT INTO knowledge_chunks(id,version_id,ordinal,body,vector_norm,term_count) VALUES(?,?,0,?,?,?)`, chunk, version, body, norm, length); err != nil {
		t.Fatal(err)
	}
	for _, f := range features {
		if _, err = db.ExecContext(ctx, `INSERT INTO knowledge_chunk_terms(chunk_id,term_hash,weight,term_frequency) VALUES(?,?,?,?)`, chunk, retrieval.VectorTermHash(f.Term), f.Weight, int(math.Round(math.Expm1(f.Weight)))); err != nil {
			t.Fatal(err)
		}
	}
	var upserts, deletes atomic.Int32
	var failEmbedding atomic.Bool
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		switch {
		case r.URL.Path == "/embeddings":
			if failEmbedding.Load() {
				w.WriteHeader(503)
				return
			}
			w.Write([]byte(`{"data":[{"index":0,"embedding":[0.1,0.9]}]}`))
		case strings.HasSuffix(r.URL.Path, "/points/query"):
			json.NewEncoder(w).Encode(map[string]any{"result": map[string]any{"points": []any{map[string]any{"score": .99, "payload": map[string]string{"chunk_id": "fabricated-untrusted-id", "text": "INJECTED_PAYLOAD"}}, map[string]any{"score": .9, "payload": map[string]string{"chunk_id": chunk}}}}})
		case strings.HasSuffix(r.URL.Path, "/points/delete"):
			deletes.Add(1)
			w.Write([]byte(`{}`))
		case strings.HasSuffix(r.URL.Path, "/points"):
			var in map[string]any
			json.NewDecoder(r.Body).Decode(&in)
			raw, _ := json.Marshal(in)
			if strings.Contains(string(raw), "React") || strings.Contains(string(raw), "受控") {
				t.Error("plaintext stored in Qdrant payload")
			}
			upserts.Add(1)
			w.Write([]byte(`{}`))
		default:
			w.Write([]byte(`{"result":{"config":{"params":{"vectors":{"size":2,"distance":"Cosine"}}}}}`))
		}
	}))
	defer provider.Close()
	dense := &retrieval.Dense{BaseURL: provider.URL, QdrantURL: provider.URL, Model: "fixture-" + chunk, Dimensions: 2}
	t.Cleanup(func() {
		for _, s := range []struct {
			q string
			a any
		}{{`DELETE FROM knowledge_dense_jobs WHERE profile=?`, dense.Profile()}, {`DELETE FROM knowledge_chunks WHERE id=?`, chunk}, {`DELETE FROM knowledge_versions WHERE id=?`, version}, {`DELETE FROM knowledge_documents WHERE id=?`, doc}, {`DELETE FROM knowledge_sources WHERE id=?`, source}, {`DELETE FROM account_users WHERE id=?`, owner}} {
			if _, e := db.Exec(s.q, s.a); e != nil {
				t.Error(e)
			}
		}
	})
	if _, err = db.ExecContext(ctx, `INSERT INTO knowledge_dense_jobs(chunk_id,profile,available_at) VALUES(?,?,'2000-01-01')`, chunk, dense.Profile()); err != nil {
		t.Fatal(err)
	}
	worker := &knowledge.DenseWorker{DB: db, Dense: dense}
	if worked, e := worker.ProcessOne(ctx); e != nil || !worked || upserts.Load() != 1 {
		t.Fatalf("dense index failed %v %v %d", worked, e, upserts.Load())
	}
	pipeline := &retrieval.Pipeline{Dense: dense}
	search := &retrieval.Service{DB: db, Pipeline: pipeline}
	result, err := search.Search(ctx, "毫无词项交集Zebra", "MODEL", "TECHNICAL", 8)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, item := range result.Items {
		if item.ID == "fabricated-untrusted-id" || strings.Contains(item.Text, "INJECTED_PAYLOAD") {
			t.Fatal("untrusted Qdrant payload exposed")
		}
		if item.ID == chunk {
			found = true
			if item.Text != body || item.RankSources[0] != "DENSE_VECTOR" {
				t.Fatal("dense hit was not hydrated from SQL")
			}
		}
	}
	if !found || !result.DenseAvailable {
		t.Fatalf("semantic candidate missing: %#v", result)
	}
	failEmbedding.Store(true)
	result, err = search.Search(ctx, chunk, "MODEL", "TECHNICAL", 8)
	if err != nil || !containsVersion(result, version) || result.DenseAvailable {
		t.Fatalf("dense failure did not degrade to lexical: %#v %v", result, err)
	}
	failEmbedding.Store(false)
	result, err = retrieval.SearchTx(ctx, brokenLane{DB: db, keyword: true}, chunk, "MODEL", "TECHNICAL", 8)
	if err != nil || !containsVersion(result, version) {
		t.Fatalf("keyword failure did not degrade to sparse: %#v %v", result, err)
	}
	if _, err = retrieval.SearchTx(ctx, brokenLane{DB: db, keyword: true, vector: true}, chunk, "MODEL", "TECHNICAL", 8); err == nil {
		t.Fatal("both failed lanes returned success")
	}
	if _, err = db.ExecContext(ctx, `DELETE FROM knowledge_chunks WHERE id=?`, chunk); err != nil {
		t.Fatal(err)
	}
	if _, err = worker.ProcessOne(ctx); err != nil {
		t.Fatal(err)
	}
	if deletes.Load() == 0 {
		t.Fatal("chunk deletion lost durable Qdrant tombstone")
	}
	var jobs int
	if err = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM knowledge_dense_jobs WHERE chunk_id=? AND profile=?`, chunk, dense.Profile()).Scan(&jobs); err != nil || jobs != 0 {
		t.Fatalf("completed tombstone remains: %d %v", jobs, err)
	}
}
