package app

import (
	"net/http"
	"slices"
	"strings"
	"time"
)

type Assistance struct {
	RetrievalPackage  *EvidencePackage `json:"retrievalPackage,omitempty"`
	SourceUnavailable bool             `json:"sourceUnavailable,omitempty"`
	RequestID         string           `json:"requestId"`
	QuestionID        string           `json:"questionId"`
	Kind              string           `json:"kind"`
	Text              string           `json:"text"`
	EvidenceIDs       []string         `json:"evidenceIds"`
	Model             string           `json:"model"`
	PromptVersion     string           `json:"promptVersion"`
	CreatedAt         time.Time        `json:"createdAt"`
}

func assistanceAllowed(d *Data, i *Interview, kind string) error {
	if !oneOf(kind, "CLARIFY", "HINT", "REFERENCE", "FEEDBACK") {
		return fail(400, "INVALID_ASSISTANCE", "辅助类型无效")
	}
	if i.Mode != "TRAINING" && kind != "CLARIFY" {
		return fail(403, "FORMAL_MODE_RESTRICTION", "正式模式不能查看提示或参考，请先明确转为训练模式")
	}
	if i.Status != "IN_PROGRESS" || i.Stage == "CODING" || currentQuestion(i) == nil {
		return fail(409, "INVALID_STATE", "仅可对进行中的当前问答题请求辅助")
	}
	return ensureSources(d, i)
}
func (s *Server) assistanceRoutes() {
	s.route("GET /api/v1/internal/interviews/{id}/assistance-context", true, true, func(w http.ResponseWriter, r *http.Request, d *Data, u userRecord) (any, error) {
		i, err := ownedInterview(d, u.ID, r.PathValue("id"))
		if err != nil {
			return nil, err
		}
		kind := r.URL.Query().Get("kind")
		if kind == "" {
			kind = "HINT"
		}
		if err = assistanceAllowed(d, i, kind); err != nil {
			return nil, err
		}
		if kind == "CLARIFY" {
			q := currentQuestion(i)
			records := []Assistance{}
			for _, a := range i.Assistance {
				if a.Kind == "CLARIFY" {
					records = append(records, a)
				} else {
					// Only request metadata is needed to reject a reused ID
					// across kinds before another provider call.
					records = append(records, Assistance{RequestID: a.RequestID, Kind: a.Kind, QuestionID: a.QuestionID})
				}
			}
			// Clarification has no access to saved answers, source documents,
			// reference material, memory or assessment evidence.
			return map[string]any{"interview": map[string]any{"id": i.ID, "version": i.Version, "mode": i.Mode, "assistance": records}, "question": map[string]any{"id": q.ID, "text": q.Text}, "allowedEvidenceIds": []string{q.ID}}, nil
		}
		out := planContext(d, i)
		allowed := out["allowedEvidenceIds"].([]string)
		for _, t := range i.Turns {
			allowed = append(allowed, t.ID)
		}
		out["allowedEvidenceIds"] = allowed
		out["question"] = currentQuestion(i)
		if err := contextEvidence(r.Context(), d, i, "TRAINING", out); err != nil {
			return nil, err
		}
		return out, nil
	})
	s.route("POST /api/v1/internal/interviews/{id}/assistance", true, true, func(w http.ResponseWriter, r *http.Request, d *Data, u userRecord) (any, error) {
		i, err := ownedInterview(d, u.ID, r.PathValue("id"))
		if err != nil {
			return nil, err
		}
		var b struct {
			Assistance
			ExpectedVersion int
		}
		if err = decode(w, r, &b); err != nil {
			return nil, err
		}
		if err = assistanceAllowed(d, i, b.Kind); err != nil {
			return nil, err
		}
		if err = requestID(b.RequestID); err != nil {
			return nil, err
		}
		for _, a := range i.Assistance {
			if a.RequestID == b.RequestID {
				if a.Kind != b.Kind || a.QuestionID != b.QuestionID || a.Text != b.Text || a.Model != b.Model || a.PromptVersion != b.PromptVersion || !slices.Equal(a.EvidenceIDs, b.EvidenceIDs) {
					return nil, fail(409, "IDEMPOTENCY_CONFLICT", "辅助请求已用于不同内容")
				}
				return map[string]any{"interview": i, "assistance": a, "persisted": true, "replayed": true}, nil
			}
		}
		if err = expected(i, b.ExpectedVersion); err != nil {
			return nil, err
		}
		promptVersion, maxText := "training-assistance-v1", 6000
		if b.Kind == "CLARIFY" {
			promptVersion, maxText = "question-clarification-v1", 1200
		}
		if b.QuestionID != currentQuestion(i).ID || strings.TrimSpace(b.Text) == "" || len([]rune(b.Text)) > maxText || b.Model == "" || len(b.Model) > 160 || b.PromptVersion != promptVersion || len(b.EvidenceIDs) > 12 || len(i.Assistance) >= 100 {
			return nil, fail(400, "INVALID_ASSISTANCE", "辅助须绑定当前题目和固定结构，单场最多100次")
		}
		if b.Kind == "FEEDBACK" && !currentQuestion(i).Answered {
			return nil, fail(409, "ANSWER_REQUIRED", "反馈须基于已保存回答")
		}
		allowed := map[string]bool{}
		if b.Kind == "CLARIFY" {
			allowed[b.QuestionID] = true
			count := 0
			for _, a := range i.Assistance {
				if a.QuestionID == b.QuestionID && a.Kind == "CLARIFY" {
					count++
				}
			}
			if count >= 3 {
				return nil, fail(409, "CLARIFICATION_LIMIT", "每题最多澄清3次；可重复查看已有记录")
			}
		} else {
			p, public, err := validateContextEvidence(r.Context(), d, i, "TRAINING")
			if err != nil {
				return nil, err
			}
			b.RetrievalPackage = p
			for id := range public {
				allowed[id] = true
			}
			for _, v := range planContext(d, i)["allowedEvidenceIds"].([]string) {
				allowed[v] = true
			}
			for _, t := range i.Turns {
				allowed[t.ID] = true
			}
		}
		for _, v := range b.EvidenceIDs {
			if !allowed[v] {
				return nil, fail(400, "INVALID_EVIDENCE", "辅助引用了未授权资料")
			}
		}
		if b.Kind == "CLARIFY" {
			b.RetrievalPackage = nil
		}
		b.SourceUnavailable = false
		b.CreatedAt = time.Now().UTC()
		i.Assistance = append(i.Assistance, b.Assistance)
		if b.Kind != "CLARIFY" {
			i.Assisted = true
		}
		i.Version++
		return map[string]any{"interview": i, "assistance": b.Assistance, "persisted": true}, nil
	})
}
