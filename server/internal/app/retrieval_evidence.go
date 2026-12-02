package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"careerlab/server/internal/modules/retrieval"
)

// EvidencePackage freezes every source sent to one role and one stable input.
// It contains dependencies only; source text is resolved afresh before sending.
type EvidencePackage struct {
	InterviewID      string          `json:"interviewId"`
	InterviewVersion int             `json:"interviewVersion"`
	Role             string          `json:"role"`
	Scope            string          `json:"scope"`
	Purpose          string          `json:"purpose"`
	Strategy         string          `json:"strategy"`
	VectorAvailable  bool            `json:"vectorAvailable"`
	DenseAvailable   bool            `json:"denseAvailable"`
	Reranked         bool            `json:"reranked"`
	Degraded         []string        `json:"degraded,omitempty"`
	Refs             []retrieval.Ref `json:"refs"`
}

func retrievalFailure(err error) error {
	var e *retrieval.Error
	if errors.As(err, &e) {
		return fail(e.Status, e.Code, e.Message)
	}
	return fail(503, "RETRIEVAL_UNAVAILABLE", "授权检索暂不可用，未使用未经复核的证据")
}
func retrievalScope(i *Interview, role string) string {
	switch role {
	case "PLAN":
		return i.Plan.Hash
	case "TRAINING":
		if q := currentQuestion(i); q != nil {
			return q.ID
		}
	}
	return fmt.Sprint(i.Version)
}
func retrievalQueries(i *Interview, role string) []string {
	queries := append([]string{}, i.Topics...)
	if role == "TRAINING" || role == "QUESTION" {
		if q := currentQuestion(i); q != nil {
			queries = append([]string{q.Text}, queries...)
		}
	}
	if len(queries) == 0 {
		queries = append(queries, i.Direction)
	}
	out := []string{}
	for _, query := range queries {
		runes := []rune(strings.TrimSpace(query))
		if len(runes) > 300 {
			runes = runes[:300]
		}
		if len(runes) > 0 {
			out = append(out, string(runes))
		}
		if len(out) == 3 {
			break
		}
	}
	return out
}
func freezeEvidence(ctx context.Context, d *Data, i *Interview, role, scope string) (*EvidencePackage, error) {
	p := &EvidencePackage{InterviewID: i.ID, InterviewVersion: i.Version, Role: role, Scope: scope, Purpose: "MODEL", Strategy: retrieval.Strategy, Refs: []retrieval.Ref{}}
	if d.sqlTx == nil {
		return p, nil
	} // explicit file adapter tests have no knowledge store
	contentType := "TECHNICAL"
	if role == "PLAN" {
		contentType = "EXPERIENCE"
	} // coverage inspiration, never scoring truth
	seen := map[string]bool{}
	seenText := map[string]bool{}
	characters := 0
	queries := retrievalQueries(i, role)
	if len(queries) > 1 && retrieval.HasExternalPipeline(ctx) {
		combined := []rune(strings.Join(queries, "；"))
		if len(combined) > 300 {
			combined = combined[:300]
		}
		queries = []string{string(combined)}
	}
	for _, query := range queries {
		result, err := retrieval.SearchTx(ctx, d.sqlTx, query, "MODEL", contentType, 4)
		if err != nil {
			return nil, retrievalFailure(err)
		}
		p.VectorAvailable = p.VectorAvailable || result.VectorAvailable
		p.DenseAvailable = p.DenseAvailable || result.DenseAvailable
		p.Reranked = p.Reranked || result.Reranked
		for _, code := range result.Degraded {
			found := false
			for _, old := range p.Degraded {
				if old == code {
					found = true
				}
			}
			if !found {
				p.Degraded = append(p.Degraded, code)
			}
		}
		for _, e := range result.Items {
			if e.AllowDerived && !seen[e.ID] && !seenText[e.Text] && len(p.Refs) < 6 && characters+len([]rune(e.Text)) <= 6000 {
				seen[e.ID] = true
				seenText[e.Text] = true
				characters += len([]rune(e.Text))
				ref := retrieval.Reference(e, "MODEL")
				ref.DerivedUse = true
				p.Refs = append(p.Refs, ref)
			}
		}
	}
	return p, nil
}
func packageEvidence(ctx context.Context, d *Data, i *Interview, p *EvidencePackage, role, scope string, lock bool) ([]retrieval.Evidence, error) {
	if p == nil {
		return []retrieval.Evidence{}, nil
	}
	if p.InterviewID != i.ID || p.Role != role || p.Purpose != "MODEL" || p.Scope != scope {
		return nil, fail(409, "RETRIEVAL_SCOPE_CHANGED", "检索证据不对应本次面试、用途或运行")
	}
	if len(p.Refs) == 0 {
		return []retrieval.Evidence{}, nil
	}
	if d.sqlTx == nil {
		return nil, fail(409, "RETRIEVAL_EVIDENCE_CHANGED", "检索证据存储不可用")
	}
	items, err := retrieval.Resolve(ctx, d.sqlTx, p.Refs, "MODEL", lock)
	if err != nil {
		return nil, retrievalFailure(err)
	}
	return items, nil
}
func contextEvidence(ctx context.Context, d *Data, i *Interview, role string, out map[string]any) error {
	scope := retrievalScope(i, role)
	if i.RetrievalPackages == nil {
		i.RetrievalPackages = map[string]*EvidencePackage{}
	}
	p := i.RetrievalPackages[role]
	if p == nil || p.InterviewVersion != i.Version || p.Scope != scope {
		var err error
		p, err = freezeEvidence(ctx, d, i, role, scope)
		if err != nil {
			return err
		}
		i.RetrievalPackages[role] = p
	}
	return addEvidence(ctx, d, i, p, role, scope, out)
}
func addEvidence(ctx context.Context, d *Data, i *Interview, p *EvidencePackage, role, scope string, out map[string]any) error {
	items, err := packageEvidence(ctx, d, i, p, role, scope, true)
	if err != nil {
		return err
	}
	out["retrievalEvidence"] = map[string]any{"purpose": "MODEL", "role": role, "strategy": p.Strategy, "vectorAvailable": p.VectorAvailable, "denseAvailable": p.DenseAvailable, "reranked": p.Reranked, "degraded": p.Degraded, "items": items}
	allowed, _ := out["allowedEvidenceIds"].([]string)
	for _, item := range items {
		allowed = append(allowed, item.ID)
	}
	out["allowedEvidenceIds"] = allowed
	out["retrievalValidation"] = map[string]any{"role": role, "scope": scope, "expectedVersion": i.Version, "packageHash": requestFingerprint("RETRIEVAL_PACKAGE", p)}
	return nil
}

func (s *Server) retrievalValidationRoutes() {
	s.route("POST /api/v1/internal/interviews/{id}/retrieval/validate", true, true, func(w http.ResponseWriter, r *http.Request, d *Data, u userRecord) (any, error) {
		i, err := ownedInterview(d, u.ID, r.PathValue("id"))
		if err != nil {
			return nil, err
		}
		if err = ensureSources(d, i); err != nil {
			return nil, err
		}
		var input struct {
			Role, Scope, PackageHash string
			ExpectedVersion          int
		}
		if err = decode(w, r, &input); err != nil {
			return nil, err
		}
		if err = expected(i, input.ExpectedVersion); err != nil {
			return nil, err
		}
		var p *EvidencePackage
		if input.Role == "QUESTION" {
			run := i.Runs[input.Scope]
			if run == nil || run.Status != "RUNNING" || run.InputVersion != i.Version {
				return nil, fail(409, "RUN_NOT_ACTIVE", "生成上下文已失效")
			}
			p = run.RetrievalPackage
		} else if oneOf(input.Role, "PLAN", "TRAINING", "REVIEW") {
			p = i.RetrievalPackages[input.Role]
			if p == nil || p.InterviewVersion != i.Version {
				return nil, fail(409, "RETRIEVAL_SCOPE_CHANGED", "上下文已失效")
			}
		} else {
			return nil, fail(400, "INVALID_RETRIEVAL_ROLE", "检索角色无效")
		}
		if input.PackageHash != requestFingerprint("RETRIEVAL_PACKAGE", p) {
			return nil, fail(409, "RETRIEVAL_SCOPE_CHANGED", "证据包已变化，请重新生成")
		}
		if _, err = packageEvidence(r.Context(), d, i, p, input.Role, input.Scope, true); err != nil {
			return nil, err
		}
		return map[string]bool{"valid": true}, nil
	})
}
func validateContextEvidence(ctx context.Context, d *Data, i *Interview, role string) (*EvidencePackage, map[string]bool, error) {
	p := i.RetrievalPackages[role]
	if p != nil && p.InterviewVersion != i.Version {
		return nil, nil, fail(409, "RETRIEVAL_SCOPE_CHANGED", "检索上下文版本已变化")
	}
	items, err := packageEvidence(ctx, d, i, p, role, retrievalScope(i, role), true)
	if err != nil {
		return nil, nil, err
	}
	allowed := map[string]bool{}
	for _, e := range items {
		allowed[e.ID] = true
	}
	return p, allowed, nil
}

// Each request checks current source permissions before exposing any derived
// text. Unknown mixtures are redacted as a whole; independent saved turns stay.
func maskRetrievalDependencies(ctx context.Context, d *Data) error {
	if d.sqlTx == nil {
		return nil
	}
	checked := map[string]bool{}
	valid := func(p *EvidencePackage) (bool, error) {
		if p == nil || len(p.Refs) == 0 {
			return true, nil
		}
		key := requestFingerprint("RETRIEVAL_REFS", p.Refs)
		if value, ok := checked[key]; ok {
			return value, nil
		}
		_, err := retrieval.Resolve(ctx, d.sqlTx, p.Refs, "MODEL", true)
		if err != nil {
			var e *retrieval.Error
			if !errors.As(err, &e) {
				return false, retrievalFailure(err)
			}
		}
		checked[key] = err == nil
		return err == nil, nil
	}
	for _, i := range d.Interviews {
		invalid := i.RetrievalInvalidated
		if i.PlanProposal != nil {
			ok, err := valid(i.PlanProposal.RetrievalPackage)
			if err != nil {
				return err
			}
			if !ok {
				invalid = true
				i.PlanProposal.SourceUnavailable = true
				for n := range i.PlanProposal.Targets {
					i.PlanProposal.Targets[n].Target = "检索来源失效，原规划已遮蔽"
					i.PlanProposal.Targets[n].EvidenceIDs = []string{}
				}
				for n := range i.Plan.Slots {
					i.Plan.Slots[n].Target = "检索来源失效，原规划已遮蔽"
				}
			}
		}
		for n := range i.Questions {
			q := &i.Questions[n]
			ok, err := valid(q.RetrievalPackage)
			if err != nil {
				return err
			}
			if !ok {
				invalid = true
				q.SourceUnavailable = true
				q.Text = "检索来源失效，相关问题内容已遮蔽"
				q.EvidenceIDs = []string{}
			}
		}
		for n := range i.Assistance {
			a := &i.Assistance[n]
			ok, err := valid(a.RetrievalPackage)
			if err != nil {
				return err
			}
			if !ok {
				invalid = true
				a.SourceUnavailable = true
				a.Text = "检索来源失效，相关辅助内容已遮蔽"
				a.EvidenceIDs = []string{}
			}
		}
		for _, p := range i.AssessmentDependencies {
			ok, err := valid(p)
			if err != nil {
				return err
			}
			if !ok {
				invalid = true
			}
		}
		if invalid {
			i.RetrievalInvalidated = true
			redactAssessments(d, i.ID)
		}
	}
	return nil
}
