// rag-eval compares retrieval variants on operator-supplied relevance labels.
// It never invents labels, changes content, or sends answer text to a judge LLM.
package main

import (
	"careerlab/server/internal/modules/retrieval"
	mysqlplatform "careerlab/server/internal/platform/mysql"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"time"
)

type testCase struct {
	Query       string   `json:"query"`
	Relevant    []string `json:"relevantChunkIds"`
	ContentType string   `json:"contentType"`
}

func run() error {
	path := flag.String("cases", "", "JSON array of query/relevantChunkIds/contentType")
	k := flag.Int("k", 5, "Top K (1..20)")
	flag.Parse()
	if *path == "" || *k < 1 || *k > 20 {
		return errors.New("provide -cases and -k 1..20")
	}
	raw, err := os.ReadFile(*path)
	if err != nil {
		return errors.New("cannot read evaluation cases")
	}
	if len(raw) > 2<<20 {
		return errors.New("evaluation cases exceed 2MiB")
	}
	var cases []testCase
	if json.Unmarshal(raw, &cases) != nil || len(cases) == 0 || len(cases) > 1000 {
		return errors.New("expected 1..1000 labeled cases")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	db, err := mysqlplatform.Open(ctx, os.Getenv("MYSQL_DSN"), "", false)
	if err != nil {
		return errors.New("evaluation MySQL unavailable")
	}
	defer db.Close()
	pipeline, err := retrieval.PipelineFromEnv()
	if err != nil {
		return err
	}
	service := &retrieval.Service{DB: db, Pipeline: pipeline}
	output := map[string]any{"k": *k, "caseCount": len(cases), "denseConfigured": pipeline.Dense != nil, "rerank": false, "note": "Same labeled questions and candidate pools; no claim that 7:3 is optimal. VECTOR uses local sparse fallback when dense is absent."}
	averages := map[string]retrieval.RankingMetrics{}
	for _, mode := range []string{"VECTOR", "LINEAR", "RRF"} {
		sum := retrieval.RankingMetrics{}
		for _, c := range cases {
			if len(c.Relevant) == 0 {
				return errors.New("each case needs nonempty relevance labels")
			}
			result, e := service.SearchForEvaluation(ctx, c.Query, "MODEL", c.ContentType, *k, mode)
			if e != nil {
				return errors.New("evaluation retrieval failed")
			}
			ids := []string{}
			for _, item := range result.Items {
				ids = append(ids, item.ID)
			}
			m := retrieval.EvaluateRanking(ids, c.Relevant, *k)
			sum.Recall += m.Recall
			sum.Precision += m.Precision
			sum.MRR += m.MRR
			sum.NDCG += m.NDCG
		}
		n := float64(len(cases))
		sum.Recall /= n
		sum.Precision /= n
		sum.MRR /= n
		sum.NDCG /= n
		averages[mode] = sum
	}
	output["metrics"] = averages
	return json.NewEncoder(os.Stdout).Encode(output)
}
func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
