package bootstrap

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"careerlab/server/internal/app"
	"careerlab/server/internal/modules/memory"
)

// modelContextHandler returns confirmed personal goals and preferences only.
// The BFF must keep them separate from question/report scoring evidence.
func modelContextHandler(api *app.Server, memories *memory.Service, serviceToken string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		problem := func(status int, code, message string) {
			w.WriteHeader(status)
			json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": code, "message": message}})
		}
		if serviceToken == "" || subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Service-Token")), []byte(serviceToken)) != 1 {
			problem(403, "SERVICE_AUTH_REQUIRED", "内部服务身份无效")
			return
		}
		owner, err := api.Authenticate(r)
		if err != nil || owner == "" {
			problem(401, "UNAUTHENTICATED", "请先登录")
			return
		}
		interviewID := r.URL.Query().Get("interviewId")
		if interviewID == "" || len(interviewID) > 96 {
			problem(400, "INTERVIEW_REQUIRED", "需要本人的面试编号")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		validate := func() bool {
			if err := api.ValidateModelInterview(ctx, owner, interviewID); err != nil {
				var ae *app.APIError
				if errors.As(err, &ae) {
					problem(ae.Status, ae.Code, ae.Message)
				} else {
					problem(503, "MODEL_CONTEXT_UNAVAILABLE", "练习授权暂无法确认")
				}
				return false
			}
			return true
		}
		if !validate() {
			return
		}
		items, err := memories.ActiveForModel(ctx, owner)
		if err != nil {
			problem(503, "MODEL_CONTEXT_UNAVAILABLE", "已确认偏好暂不可用")
			return
		}
		if len(items) > 20 {
			items = items[:20]
		}
		if !validate() {
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"interviewId": interviewID, "items": items, "usage": "PREFERENCES_ONLY_NOT_ASSESSMENT_EVIDENCE"})
	})
}
