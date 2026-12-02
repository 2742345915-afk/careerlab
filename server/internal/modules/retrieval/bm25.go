package retrieval

import (
	"context"
	"strings"
)

// Corpus statistics use exactly the same authorization filter as candidates.
// k1=1.2, b=.75; CJK ngrams and identifiers share the index tokenizer.
func queryBM25(ctx context.Context, q Queryer, from, filter, query, contentType string, limit int) ([]RankedCandidate, error) {
	features, _ := SparseVector(query)
	if len(features) == 0 {
		return []RankedCandidate{}, nil
	}
	placeholders := make([]string, len(features))
	args := []any{contentType, contentType}
	for i, f := range features {
		placeholders[i] = "?"
		args = append(args, VectorTermHash(f.Term))
	}
	args = append(args, limit)
	sql := `WITH eligible AS (SELECT c.id,c.term_count` + from + ` WHERE ` + filter + `), stats AS (SELECT COUNT(*) AS n,AVG(term_count) AS avgdl FROM eligible), matching AS (SELECT ct.chunk_id,ct.term_hash,ct.term_frequency,e.term_count FROM knowledge_chunk_terms ct JOIN eligible e ON e.id=ct.chunk_id WHERE ct.term_hash IN (` + strings.Join(placeholders, ",") + `)), df AS (SELECT term_hash,COUNT(*) AS n FROM matching GROUP BY term_hash), ranked AS (SELECT m.chunk_id,SUM(LOG(1+(stats.n-df.n+0.5)/(df.n+0.5))*(m.term_frequency*2.2)/(m.term_frequency+1.2*(0.25+0.75*m.term_count/GREATEST(stats.avgdl,1)))) AS score FROM matching m JOIN df ON df.term_hash=m.term_hash CROSS JOIN stats GROUP BY m.chunk_id) SELECT c.id,v.id,d.id,s.id,s.version,(s.allow_summary AND s.allow_display AND v.allow_display),v.title,v.content_type,c.body,c.ordinal,v.version,v.original_url,r.score` + from + ` JOIN ranked r ON r.chunk_id=c.id ORDER BY r.score DESC,c.id LIMIT ?`
	rows, err := q.QueryContext(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []RankedCandidate{}
	for rows.Next() {
		var e Evidence
		if err = rows.Scan(&e.ID, &e.VersionID, &e.DocumentID, &e.SourceID, &e.SourceVersion, &e.AllowDerived, &e.Title, &e.ContentType, &e.Text, &e.Ordinal, &e.Version, &e.OriginalURL, &e.Score); err != nil {
			return nil, err
		}
		out = append(out, RankedCandidate{Evidence: e, Rank: len(out) + 1, Source: "BM25"})
	}
	return out, rows.Err()
}
