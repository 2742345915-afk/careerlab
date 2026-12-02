package app

import (
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

type JobRequirement struct {
	ID       string `json:"id"`
	Text     string `json:"text"`
	Quote    string `json:"quote"`
	Category string `json:"category"`
}
type JobAnalysis struct {
	RequestID            string           `json:"requestId"`
	ExpectedStateVersion int              `json:"expectedStateVersion"`
	InputHash            string           `json:"inputHash"`
	Model                string           `json:"model"`
	PromptVersion        string           `json:"promptVersion"`
	ParameterHash        string           `json:"parameterHash"`
	Requirements         []JobRequirement `json:"requirements"`
	CreatedAt            time.Time        `json:"createdAt"`
}
type jobInput struct {
	Title, Company, JD, SourceURL, Status string
	Deadline                              *string
}

func validateJob(b *jobInput) error {
	if strings.TrimSpace(b.Title) == "" || len([]rune(b.Title)) > 200 || strings.TrimSpace(b.JD) == "" || len([]rune(b.JD)) > 50000 || len([]rune(b.Company)) > 200 {
		return fail(400, "INVALID_JOB", "岗位名称1至200字符，JD需1至50000字符")
	}
	if b.SourceURL != "" {
		p, err := url.Parse(b.SourceURL)
		if err != nil || p.Host == "" || p.User != nil || len(b.SourceURL) > 2000 || (p.Scheme != "http" && p.Scheme != "https") {
			return fail(400, "INVALID_SOURCE_URL", "来源只接受HTTP/HTTPS链接，不会自动采集")
		}
	}
	if b.Status == "" {
		b.Status = "INTERESTED"
	}
	if !oneOf(b.Status, "INTERESTED", "PREPARING", "APPLIED", "INTERVIEWING", "CLOSED") {
		return fail(400, "INVALID_APPLICATION_STATUS", "无效的手动投递阶段")
	}
	if b.Deadline != nil {
		if *b.Deadline == "" {
			b.Deadline = nil
		} else if _, err := time.Parse("2006-01-02", *b.Deadline); err != nil {
			return fail(400, "INVALID_DEADLINE", "截止日期需YYYY-MM-DD；未知时留空")
		}
	}
	return nil
}
func ownedJob(d *Data, uid, jid string) (*Job, error) {
	j := d.Jobs[jid]
	if j == nil || j.OwnerID != uid || j.Deleted {
		return nil, fail(404, "NOT_FOUND", "岗位不存在或无权访问")
	}
	return j, nil
}
func jobLineage(j *Job) string {
	if j.DocumentID != "" {
		return j.DocumentID
	}
	return j.ID
}
func (s *Server) jobRoutes() {
	s.jobAnalysisRoutes()
	s.route("GET /api/v1/jobs", false, false, func(w http.ResponseWriter, r *http.Request, d *Data, u userRecord) (any, error) {
		limit, cursor, paged, err := parsePage(r)
		if err != nil {
			return nil, err
		}
		items := []*Job{}
		for _, j := range d.Jobs {
			if j.OwnerID == u.ID && !j.Deleted && isAfterPageCursor(j.CreatedAt, j.ID, cursor) {
				items = append(items, j)
			}
		}
		sort.Slice(items, func(a, b int) bool {
			if items[a].CreatedAt.Equal(items[b].CreatedAt) {
				return items[a].ID > items[b].ID
			}
			return items[a].CreatedAt.After(items[b].CreatedAt)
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
	s.route("GET /api/v1/jobs/{id}", false, false, func(w http.ResponseWriter, r *http.Request, d *Data, u userRecord) (any, error) {
		return ownedJob(d, u.ID, r.PathValue("id"))
	})
	create := func(version bool) handler {
		return func(w http.ResponseWriter, r *http.Request, d *Data, u userRecord) (any, error) {
			var b jobInput
			if err := decode(w, r, &b); err != nil {
				return nil, err
			}
			if err := validateJob(&b); err != nil {
				return nil, err
			}
			doc, number := id("job_document"), 1
			if version {
				previous, err := ownedJob(d, u.ID, r.PathValue("id"))
				if err != nil {
					return nil, err
				}
				doc = jobLineage(previous)
				for _, j := range d.Jobs {
					if j.OwnerID == u.ID && jobLineage(j) == doc && j.Version >= number {
						number = j.Version + 1
					}
				}
			}
			j := &Job{ID: id("job"), OwnerID: u.ID, DocumentID: doc, Title: strings.TrimSpace(b.Title), Company: strings.TrimSpace(b.Company), JD: b.JD, SourceURL: b.SourceURL, Status: b.Status, Deadline: b.Deadline, Version: number, StateVersion: 1, Requirements: []JobRequirement{}, CreatedAt: time.Now().UTC()}
			d.Jobs[j.ID] = j
			return j, nil
		}
	}
	s.route("POST /api/v1/jobs", true, false, create(false))
	s.route("POST /api/v1/jobs/{id}/versions", true, false, create(true))
	s.route("PATCH /api/v1/jobs/{id}/status", true, false, func(w http.ResponseWriter, r *http.Request, d *Data, u userRecord) (any, error) {
		j, err := ownedJob(d, u.ID, r.PathValue("id"))
		if err != nil {
			return nil, err
		}
		var b struct {
			Status               string
			ExpectedStateVersion int
		}
		if err = decode(w, r, &b); err != nil {
			return nil, err
		}
		if b.ExpectedStateVersion != j.StateVersion {
			return nil, fail(409, "VERSION_CONFLICT", "岗位阶段已更新，请刷新")
		}
		if !oneOf(b.Status, "INTERESTED", "PREPARING", "APPLIED", "INTERVIEWING", "CLOSED") {
			return nil, fail(400, "INVALID_APPLICATION_STATUS", "无效投递阶段")
		}
		j.Status = b.Status
		j.StateVersion++
		return j, nil
	})
	s.route("POST /api/v1/jobs/{id}/requirements/propose", false, false, func(w http.ResponseWriter, r *http.Request, d *Data, u userRecord) (any, error) {
		j, err := ownedJob(d, u.ID, r.PathValue("id"))
		if err != nil {
			return nil, err
		}
		items := []JobRequirement{}
		for _, line := range strings.Split(strings.ReplaceAll(j.JD, "\r\n", "\n"), "\n") {
			line = strings.TrimSpace(line)
			if len([]rune(line)) < 5 || len([]rune(line)) > 1000 {
				continue
			}
			items = append(items, JobRequirement{Text: line, Quote: line, Category: "UNCLASSIFIED"})
			if len(items) == 50 {
				break
			}
		}
		return map[string]any{"requirements": items, "method": "LINE_EXTRACTION", "requiresConfirmation": true, "sourceVersion": j.Version}, nil
	})
	s.route("POST /api/v1/jobs/{id}/requirements/confirm", true, false, func(w http.ResponseWriter, r *http.Request, d *Data, u userRecord) (any, error) {
		j, err := ownedJob(d, u.ID, r.PathValue("id"))
		if err != nil {
			return nil, err
		}
		var b struct {
			ExpectedStateVersion int
			Requirements         []JobRequirement
		}
		if err = decode(w, r, &b); err != nil {
			return nil, err
		}
		if b.ExpectedStateVersion != j.StateVersion {
			return nil, fail(409, "VERSION_CONFLICT", "岗位状态已更新，请刷新")
		}
		for _, i := range d.Interviews {
			if i.JobID == j.ID {
				return nil, fail(409, "JOB_VERSION_FROZEN", "本JD已用于面试，请建立新版本后修正要求")
			}
		}
		if len(b.Requirements) > 50 {
			return nil, fail(400, "INVALID_REQUIREMENTS", "最多50项岗位要求")
		}
		items := []JobRequirement{}
		for _, v := range b.Requirements {
			if strings.TrimSpace(v.Text) == "" || len([]rune(v.Text)) > 1000 || v.Quote == "" || !strings.Contains(j.JD, v.Quote) || len([]rune(v.Quote)) > 1000 || !oneOf(v.Category, "SKILL", "RESPONSIBILITY", "QUALIFICATION", "UNCLASSIFIED") {
				return nil, fail(400, "INVALID_REQUIREMENTS", "每项要求需引用原JD并确认分类，不能补造要求")
			}
			v.ID = id("requirement")
			items = append(items, v)
		}
		j.Requirements = items
		j.RequirementsConfirmed = true
		j.StateVersion++
		return j, nil
	})
}

func (s *Server) jobAnalysisRoutes() {
	s.route("GET /api/v1/internal/jobs/{id}/analysis-context", false, true, func(w http.ResponseWriter, r *http.Request, d *Data, u userRecord) (any, error) {
		j, err := ownedJob(d, u.ID, r.PathValue("id"))
		if err != nil {
			return nil, err
		}
		return map[string]any{"job": j, "inputHash": digest(j.JD)}, nil
	})
	s.route("POST /api/v1/internal/jobs/{id}/analysis", true, true, func(w http.ResponseWriter, r *http.Request, d *Data, u userRecord) (any, error) {
		j, err := ownedJob(d, u.ID, r.PathValue("id"))
		if err != nil {
			return nil, err
		}
		var b JobAnalysis
		if err = decode(w, r, &b); err != nil {
			return nil, err
		}
		if err = requestID(b.RequestID); err != nil {
			return nil, err
		}
		if j.Analysis != nil && j.Analysis.RequestID == b.RequestID {
			if requestFingerprint("JOB_ANALYSIS", j.Analysis.Requirements) != requestFingerprint("JOB_ANALYSIS", b.Requirements) {
				return nil, fail(409, "IDEMPOTENCY_CONFLICT", "同一请求不能提交不同要求")
			}
			return map[string]any{"job": j, "persisted": true, "replayed": true}, nil
		}
		if b.ExpectedStateVersion != j.StateVersion || b.InputHash != digest(j.JD) {
			return nil, fail(409, "VERSION_CONFLICT", "JD输入版本已变化")
		}
		if strings.TrimSpace(b.Model) == "" || len(b.Model) > 160 || b.PromptVersion != "job-requirements-v1" || len(b.ParameterHash) != 64 || len(b.Requirements) > 50 {
			return nil, fail(400, "INVALID_REQUIREMENTS", "无效的模型提取结构")
		}
		for n, v := range b.Requirements {
			if strings.TrimSpace(v.Text) == "" || len([]rune(v.Text)) > 1000 || v.Quote == "" || len([]rune(v.Quote)) > 1000 || !strings.Contains(j.JD, v.Quote) || !oneOf(v.Category, "SKILL", "RESPONSIBILITY", "QUALIFICATION", "UNCLASSIFIED") {
				return nil, fail(400, "INVALID_SOURCE_QUOTE", "岗位提案必须引用本版本JD原文")
			}
			b.Requirements[n].ID = ""
		}
		b.CreatedAt = time.Now().UTC()
		j.Analysis = &b
		return map[string]any{"job": j, "persisted": true, "requiresConfirmation": true}, nil
	})
}
