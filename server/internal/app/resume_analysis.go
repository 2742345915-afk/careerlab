package app

import (
	"net/http"
	"time"

	resumemodule "careerlab/server/internal/modules/resume"
)

func ownedResume(d *Data, uid, id string) (*Resume, error) {
	v := d.Resumes[id]
	if v == nil || v.OwnerID != uid || v.Deleted {
		return nil, fail(404, "NOT_FOUND", "资料不存在或无权访问")
	}
	return v, nil
}
func (s *Server) resumeAnalysisRoutes() {
	s.route("GET /api/v1/resumes/{id}", false, false, func(w http.ResponseWriter, r *http.Request, d *Data, u userRecord) (any, error) {
		return ownedResume(d, u.ID, r.PathValue("id"))
	})
	s.route("GET /api/v1/internal/resumes/{id}/analysis-context", false, true, func(w http.ResponseWriter, r *http.Request, d *Data, u userRecord) (any, error) {
		v, err := ownedResume(d, u.ID, r.PathValue("id"))
		if err != nil {
			return nil, err
		}
		if !v.Consent {
			return nil, fail(403, "CONSENT_REQUIRED", "尚未允许模型处理本资料")
		}
		return map[string]any{"resume": v}, nil
	})
	s.route("POST /api/v1/internal/resumes/{id}/analysis", true, true, func(w http.ResponseWriter, r *http.Request, d *Data, u userRecord) (any, error) {
		v, err := ownedResume(d, u.ID, r.PathValue("id"))
		if err != nil {
			return nil, err
		}
		if !v.Consent {
			return nil, fail(403, "CONSENT_REQUIRED", "资料处理授权已撤销")
		}
		var analysis resumemodule.Analysis
		if err = decode(w, r, &analysis); err != nil {
			return nil, err
		}
		if err = resumemodule.Validate(analysis, v.Text, v.Hash); err != nil {
			return nil, fail(400, "INVALID_ANALYSIS", "分析必须绑定当前原文哈希、精确引句及锚点")
		}
		if v.Analysis != nil && v.Analysis.RequestID == analysis.RequestID {
			if requestFingerprint("ANALYSIS", v.Analysis.Claims) != requestFingerprint("ANALYSIS", analysis.Claims) {
				return nil, fail(409, "IDEMPOTENCY_CONFLICT", "相同分析请求不能提交不同结果")
			}
			return map[string]any{"resume": v, "persisted": true, "replayed": true}, nil
		}
		for _, i := range d.Interviews {
			if i.ResumeVersionID == v.ID {
				return nil, fail(409, "RESUME_VERSION_FROZEN", "已用于面试的资料请建立新版本后重新分析")
			}
		}
		analysis.CreatedAt = time.Now().UTC()
		v.Analysis = &analysis
		// Saving a proposal never overwrites original text or confirmed claims.
		return map[string]any{"resume": v, "persisted": true, "requiresConfirmation": true}, nil
	})
}
