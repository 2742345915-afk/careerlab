package app

import (
	planmodule "careerlab/server/internal/modules/interview"
	"net/http"
	"strings"
	"time"
)

type PlanTarget struct {
	SlotID      string   `json:"slotId"`
	Stage       string   `json:"stage"`
	Target      string   `json:"target"`
	EvidenceIDs []string `json:"evidenceIds"`
}
type PlanProposal struct {
	RetrievalPackage  *EvidencePackage `json:"retrievalPackage,omitempty"`
	SourceUnavailable bool             `json:"sourceUnavailable,omitempty"`
	RequestID         string           `json:"requestId"`
	ExpectedVersion   int              `json:"expectedVersion"`
	InputPlanHash     string           `json:"inputPlanHash"`
	Model             string           `json:"model"`
	PromptVersion     string           `json:"promptVersion"`
	ParameterHash     string           `json:"parameterHash"`
	Targets           []PlanTarget     `json:"targets"`
	CreatedAt         time.Time        `json:"createdAt"`
}

func planContext(d *Data, i *Interview) map[string]any {
	allowed := []string{}
	out := map[string]any{"interview": i}
	if v := d.Resumes[i.ResumeVersionID]; v != nil {
		out["resume"] = v
		allowed = append(allowed, v.ID)
		for _, c := range v.Claims {
			if c.Confirmed {
				allowed = append(allowed, c.ID)
			}
		}
	}
	if j := d.Jobs[i.JobID]; j != nil {
		out["job"] = j
		allowed = append(allowed, j.ID)
		if j.RequirementsConfirmed {
			for _, v := range j.Requirements {
				allowed = append(allowed, v.ID)
			}
		}
	}
	out["allowedEvidenceIds"] = allowed
	return out
}
func (s *Server) planAgentRoutes() {
	s.retrievalValidationRoutes()
	s.assistanceRoutes()
	s.route("GET /api/v1/internal/interviews/{id}/plan-context", true, true, func(w http.ResponseWriter, r *http.Request, d *Data, u userRecord) (any, error) {
		i, err := ownedInterview(d, u.ID, r.PathValue("id"))
		if err != nil {
			return nil, err
		}
		if err = ensureSources(d, i); err != nil {
			return nil, err
		}
		if i.Status != "DRAFT" || i.Plan.ConfirmedAt != nil {
			return nil, fail(409, "PLAN_FROZEN", "计划已确认或面试已开始")
		}
		out := planContext(d, i)
		if err := contextEvidence(r.Context(), d, i, "PLAN", out); err != nil {
			return nil, err
		}
		return out, nil
	})
	s.route("POST /api/v1/internal/interviews/{id}/plan", true, true, func(w http.ResponseWriter, r *http.Request, d *Data, u userRecord) (any, error) {
		i, err := ownedInterview(d, u.ID, r.PathValue("id"))
		if err != nil {
			return nil, err
		}
		if err = ensureSources(d, i); err != nil {
			return nil, err
		}
		var b PlanProposal
		if err = decode(w, r, &b); err != nil {
			return nil, err
		}
		if err = requestID(b.RequestID); err != nil {
			return nil, err
		}
		if i.PlanProposal != nil && i.PlanProposal.RequestID == b.RequestID {
			if requestFingerprint("PLAN", i.PlanProposal.Targets) != requestFingerprint("PLAN", b.Targets) {
				return nil, fail(409, "IDEMPOTENCY_CONFLICT", "相同规划请求不能保存不同结果")
			}
			return map[string]any{"interview": i, "persisted": true, "replayed": true}, nil
		}
		if err = expected(i, b.ExpectedVersion); err != nil {
			return nil, err
		}
		if i.Status != "DRAFT" || i.Plan.ConfirmedAt != nil || b.InputPlanHash != i.Plan.Hash {
			return nil, fail(409, "PLAN_FROZEN", "计划输入版本已变化或已确认")
		}
		if len(b.Targets) != len(i.Plan.Slots) || strings.TrimSpace(b.Model) == "" || len(b.Model) > 160 || strings.TrimSpace(b.PromptVersion) == "" || len(b.PromptVersion) > 160 || len(b.ParameterHash) != 64 {
			return nil, fail(400, "INVALID_PLAN", "规划需绑定模型版本、参数哈希和全部固定槽位")
		}
		p, allow, err := validateContextEvidence(r.Context(), d, i, "PLAN")
		if err != nil {
			return nil, err
		}
		for _, v := range planContext(d, i)["allowedEvidenceIds"].([]string) {
			allow[v] = true
		}
		for n, t := range b.Targets {
			slot := i.Plan.Slots[n]
			if t.SlotID != slot.ID || t.Stage != slot.Stage || strings.TrimSpace(t.Target) == "" || len([]rune(t.Target)) > 1000 || len(t.EvidenceIDs) > 12 {
				return nil, fail(400, "INVALID_PLAN", "规划只能定制现有槽位目标，不能改变阶段、数量与权重")
			}
			for _, e := range t.EvidenceIDs {
				if !allow[e] {
					return nil, fail(400, "INVALID_EVIDENCE", "规划引用了未授权资料")
				}
			}
		}
		for n, t := range b.Targets {
			i.Plan.Slots[n].Target = t.Target
		}
		b.RetrievalPackage = p
		b.SourceUnavailable = false
		b.CreatedAt = time.Now().UTC()
		i.PlanProposal = &b
		i.Plan.Hash = planmodule.Rehash(i.Plan)
		i.Version++
		return map[string]any{"interview": i, "persisted": true, "requiresConfirmation": true}, nil
	})
	s.route("POST /api/v1/interviews/{id}/plan/confirm", true, false, func(w http.ResponseWriter, r *http.Request, d *Data, u userRecord) (any, error) {
		i, err := ownedInterview(d, u.ID, r.PathValue("id"))
		if err != nil {
			return nil, err
		}
		var b struct {
			ExpectedVersion int
			PlanHash        string
		}
		if err = decode(w, r, &b); err != nil {
			return nil, err
		}
		if err = expected(i, b.ExpectedVersion); err != nil {
			return nil, err
		}
		if err = ensureSources(d, i); err != nil {
			return nil, err
		}
		if i.Status != "DRAFT" || b.PlanHash != i.Plan.Hash {
			return nil, fail(409, "PLAN_FROZEN", "只可确认当前未开始的计划")
		}
		if i.Plan.ConfirmedAt == nil {
			now := time.Now().UTC()
			i.Plan.ConfirmedAt = &now
			i.Version++
		}
		return i, nil
	})
}
