package retrieval

import (
	"context"
	"database/sql"
	"errors"
)

func isNoRows(err error) bool { return errors.Is(err, sql.ErrNoRows) }

// Qdrant contains identifiers and vectors only. Never trust payload text or
// permissions: hydrate every hit through current authorized MySQL rows.
func queryDenseCandidates(ctx context.Context, q Queryer, d *Dense, from, filter, query, contentType string, limit int) ([]RankedCandidate, error) {
	hits, err := d.Search(ctx, query, limit*3)
	if err != nil {
		return nil, err
	}
	out := []RankedCandidate{}
	for _, hit := range hits {
		var e Evidence
		err = q.QueryRowContext(ctx, `SELECT c.id,v.id,d.id,s.id,s.version,(s.allow_summary AND s.allow_display AND v.allow_display),v.title,v.content_type,c.body,c.ordinal,v.version,v.original_url`+from+` JOIN knowledge_dense_jobs dj ON dj.chunk_id=c.id AND dj.profile=? AND dj.state='DONE' WHERE `+filter+` AND c.id=?`, d.Profile(), contentType, contentType, hit.ID).Scan(&e.ID, &e.VersionID, &e.DocumentID, &e.SourceID, &e.SourceVersion, &e.AllowDerived, &e.Title, &e.ContentType, &e.Text, &e.Ordinal, &e.Version, &e.OriginalURL)
		if err != nil {
			if isNoRows(err) {
				continue
			}
			return nil, err
		}
		e.VectorScore = hit.Score
		out = append(out, RankedCandidate{Evidence: e, Rank: len(out) + 1, Source: "DENSE_VECTOR"})
		if len(out) == limit {
			break
		}
	}
	return out, nil
}
