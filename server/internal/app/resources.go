package app

import (
	"net/http"

	"sort"
	"strings"
	"time"
)

func (s *Server) resumeRoutes() {
	s.resumeAnalysisRoutes()
	s.route("GET /api/v1/resumes", false, false, func(w http.ResponseWriter, r *http.Request, d *Data, u userRecord) (any, error) {
		limit, cursor, paged, err := parsePage(r)
		if err != nil {
			return nil, err
		}
		items := []*Resume{}
		for _, v := range d.Resumes {
			if v.OwnerID == u.ID && !v.Deleted && isAfterPageCursor(v.CreatedAt, v.ID, cursor) {
				items = append(items, v)
			}
		}
		sort.Slice(items, func(i, j int) bool {
			if items[i].CreatedAt.Equal(items[j].CreatedAt) {
				return items[i].ID > items[j].ID
			}
			return items[i].CreatedAt.After(items[j].CreatedAt)
		})
		if paged {
			var nextCursor string
			if len(items) > limit {
				last := items[limit-1]
				nextCursor = encodePageCursor(last.CreatedAt, last.ID)
				items = items[:limit]
			}
			return map[string]any{"items": items, "nextCursor": nextCursor}, nil
		}
		return map[string]any{"items": items}, nil
	})
	s.route("POST /api/v1/resumes", true, false, func(w http.ResponseWriter, r *http.Request, d *Data, u userRecord) (any, error) {
		var b struct {
			Name, Text, DocumentID, Type string
			Consent                      bool
		}
		if err := decode(w, r, &b); err != nil {
			return nil, err
		}
		if strings.TrimSpace(b.Name) == "" || strings.TrimSpace(b.Text) == "" || len([]rune(b.Text)) > 50000 {
			return nil, fail(400, "INVALID_RESUME", "需要资料名称和1至50000字符的文本，不截断超长内容")
		}
		version := 1
		if b.Type == "" {
			b.Type = "RESUME"
		}
		if !oneOf(b.Type, "RESUME", "PROJECT", "STUDY") {
			return nil, fail(400, "INVALID_DOCUMENT_TYPE", "资料类型必须为简历、项目或学习资料")
		}
		docID := id("document")
		if b.DocumentID != "" {
			found := false
			for _, v := range d.Resumes {
				if v.DocumentID == b.DocumentID && v.OwnerID == u.ID && !v.Deleted {
					found = true
					docID = v.DocumentID
					if v.Version >= version {
						version = v.Version + 1
					}
				}
			}
			if !found {
				return nil, fail(404, "NOT_FOUND", "原资料不存在或无权访问")
			}
		}
		v := &Resume{ID: id("resume"), OwnerID: u.ID, DocumentID: docID, Name: strings.TrimSpace(b.Name), Version: version, Text: b.Text, Hash: digest(b.Text), Status: "PENDING_CONFIRMATION", Consent: b.Consent, Claims: []Claim{}, CreatedAt: time.Now().UTC()}
		d.Resumes[v.ID] = v
		v.Type = b.Type
		return v, nil
	})
	s.route("POST /api/v1/resumes/{id}/confirm", true, false, func(w http.ResponseWriter, r *http.Request, d *Data, u userRecord) (any, error) {
		v := d.Resumes[r.PathValue("id")]
		if v == nil || v.OwnerID != u.ID || v.Deleted {
			return nil, fail(404, "NOT_FOUND", "资料不存在或无权访问")
		}
		var b struct{ Claims []Claim }
		if err := decode(w, r, &b); err != nil {
			return nil, err
		}
		for _, i := range d.Interviews {
			if i.ResumeVersionID == v.ID {
				return nil, fail(409, "RESUME_VERSION_FROZEN", "本资料已用于面试，请建立新版本后修正声明")
			}
		}
		if len(b.Claims) > 100 {
			return nil, fail(400, "INVALID_CLAIMS", "最多确认100条声明")
		}
		claims := []Claim{}
		for _, c := range b.Claims {
			if strings.TrimSpace(c.Text) == "" || len([]rune(c.Text)) > 2000 {
				return nil, fail(400, "INVALID_CLAIMS", "声明不能为空或超过2000字符")
			}
			claims = append(claims, Claim{ID: id("claim"), Text: c.Text, Anchor: c.Anchor, Source: "USER_CONFIRMED", Confirmed: true})
		}
		v.Claims = claims
		v.Status = "CONFIRMED"
		return v, nil
	})
	s.route("DELETE /api/v1/resumes/{id}", true, false, func(w http.ResponseWriter, r *http.Request, d *Data, u userRecord) (any, error) {
		v := d.Resumes[r.PathValue("id")]
		if v == nil || v.OwnerID != u.ID {
			return nil, fail(404, "NOT_FOUND", "资料不存在或无权访问")
		}
		v.Deleted = true
		v.Consent = false
		v.Status = "DELETED"
		v.Text = ""
		v.Claims = []Claim{}
		v.Analysis = nil
		for _, i := range d.Interviews {
			if i.ResumeVersionID == v.ID {
				i.PlanProposal = nil
				i.Assistance = []Assistance{}
				for n := range i.Plan.Slots {
					i.Plan.Slots[n].Target = "来源已删除，原计划目标已遮蔽"
				}
				redactAssessments(d, i.ID)
				// A generated question may mix sources even when citation metadata is
				// incomplete. Redact the whole derived question; keep user-authored turns.
				for j := range i.Questions {
					i.Questions[j].Text = "来源已删除，相关问题内容已遮蔽"
					i.Questions[j].EvidenceIDs = []string{}
				}
				for _, run := range i.Runs {
					if run.Status == "RUNNING" {
						run.Status = "CANCELLED"
						run.ErrorCode = "SOURCE_DELETED"
					}
				}
				if i.Status == "PREPARING" {
					i.Status = "PREP_FAILED"
				}
				i.Version++
			}
		}
		return map[string]any{"id": v.ID, "status": "DELETED", "accessRevoked": true, "onlineTextCleared": true, "backupPolicy": "Development files have no managed backup; external copies cannot be recalled."}, nil
	})
	s.route("POST /api/v1/resumes/{id}/consent", true, false, func(w http.ResponseWriter, r *http.Request, d *Data, u userRecord) (any, error) {
		v := d.Resumes[r.PathValue("id")]
		if v == nil || v.OwnerID != u.ID || v.Deleted {
			return nil, fail(404, "NOT_FOUND", "资料不存在或无权访问")
		}
		var b struct{ Consent bool }
		if err := decode(w, r, &b); err != nil {
			return nil, err
		}
		v.Consent = b.Consent
		if !b.Consent {
			for _, i := range d.Interviews {
				if i.ResumeVersionID != v.ID {
					continue
				}
				for _, run := range i.Runs {
					if run.Status == "RUNNING" {
						run.Status = "CANCELLED"
						run.ErrorCode = "SOURCE_CONSENT_REVOKED"
					}
				}
				if i.Status == "PREPARING" {
					i.Status = "PREP_FAILED"
				}
				i.Version++
			}
		}
		return v, nil
	})
}
func oneOf(v string, allowed ...string) bool {
	for _, a := range allowed {
		if a == v {
			return true
		}
	}
	return false
}
