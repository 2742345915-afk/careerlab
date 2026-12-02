package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"

	"careerlab/server/internal/modules/catalog"
	planmodule "careerlab/server/internal/modules/interview"
)

type runResponse struct {
	Interview       *Interview       `json:"interview"`
	Run             *Run             `json:"run"`
	Replayed        bool             `json:"replayed"`
	TurnPersisted   bool             `json:"turnPersisted,omitempty"`
	GenerationError *GenerationIssue `json:"generationError,omitempty"`
}

func ensureSources(d *Data, i *Interview) error {
	if i.RetrievalInvalidated {
		return fail(409, "RETRIEVAL_SOURCE_UNAVAILABLE", "本场使用的检索来源已失效，派生内容已遮蔽；原始回答保留，可新建练习")
	}
	if i.Deleted {
		return fail(404, "NOT_FOUND", "记录不存在或无权访问")
	}
	if !i.Consent {
		return fail(403, "CONSENT_REQUIRED", "尚未允许本场模型处理")
	}
	if i.ResumeVersionID != "" {
		v := d.Resumes[i.ResumeVersionID]
		if v == nil || v.Deleted || !v.Consent {
			return fail(403, "SOURCE_UNAVAILABLE", "资料已删除或模型处理授权已撤销")
		}
	}
	return nil
}
func (s *Server) claimRun(ctx context.Context, d *Data, i *Interview, rid string) (*Run, error) {
	if err := requestID(rid); err != nil {
		return nil, err
	}
	if i.CancelledRequests[rid] {
		return nil, fail(409, "REQUEST_CANCELLED", "此请求已取消")
	}
	now := time.Now().UTC()
	for _, other := range d.Interviews {
		if other.OwnerID != i.OwnerID {
			continue
		}
		expireRuns(other, now)
		for _, run := range other.Runs {
			if run.Status == "RUNNING" {
				return nil, fail(409, "RUN_IN_PROGRESS", "本账号已有有效生成，请等待、取消或超时后重试")
			}
		}
	}
	run := &Run{ID: id("run"), RequestID: rid, Status: "RUNNING", CreatedAt: now, ExpiresAt: now.Add(120 * time.Second)}
	p, err := freezeEvidence(ctx, d, i, "QUESTION", run.ID)
	if err != nil {
		return nil, err
	}
	run.RetrievalPackage = p
	run.InputVersion = i.Version
	i.Runs[run.ID] = run
	return run, nil
}
func expireRuns(i *Interview, now time.Time) {
	changed := false
	for _, run := range i.Runs {
		if run.Status == "RUNNING" && !now.Before(run.ExpiresAt) {
			run.Status = "EXPIRED"
			run.ErrorCode = "RUN_EXPIRED"
			changed = true
		}
	}
	if changed {
		if i.Status == "PREPARING" {
			i.Status = "PREP_FAILED"
		}
		i.Version++
	}
}
func requestFingerprint(action string, v any) string {
	b, _ := json.Marshal(v)
	return digest(action + ":" + string(b))
}
func replay(i *Interview, rid, fingerprint string) (any, bool, error) {
	if rec, ok := i.Requests[rid]; ok {
		if rec.Fingerprint == "" || rec.Fingerprint != fingerprint {
			return nil, true, fail(409, "IDEMPOTENCY_CONFLICT", "requestId 已用于不同动作或内容，请生成新标识")
		}
		return runResponse{Interview: i, Run: i.Runs[rec.RunID], Replayed: true, TurnPersisted: rec.TurnID != "", GenerationError: rec.GenerationError}, true, nil
	}
	return nil, false, nil
}
func currentQuestion(i *Interview) *Question {
	if len(i.Questions) == 0 {
		return nil
	}
	return &i.Questions[len(i.Questions)-1]
}
func mainCount(i *Interview) int {
	n := 0
	for _, q := range i.Questions {
		if q.Kind == "MAIN" {
			n++
		}
	}
	return n
}

func (s *Server) interviewRoutes() {
	s.planAgentRoutes()
	s.interviewDeletionRoutes()
	// Queries also reclaim expired leases durably, so a BFF crash cannot leave the
	// UI displaying an active run forever. This adapter is single-process only.
	s.route("GET /api/v1/interviews", true, false, func(w http.ResponseWriter, r *http.Request, d *Data, u userRecord) (any, error) {
		limit, cursor, paged, err := parsePage(r)
		if err != nil {
			return nil, err
		}
		items := []*Interview{}
		for _, v := range d.Interviews {
			if v.OwnerID == u.ID && !v.Deleted && isAfterPageCursor(v.CreatedAt, v.ID, cursor) {
				expireRuns(v, time.Now().UTC())
				items = append(items, v)
			}
		}
		sort.Slice(items, func(a, b int) bool {
			if items[a].CreatedAt.Equal(items[b].CreatedAt) {
				return items[a].ID > items[b].ID
			}
			return items[a].CreatedAt.After(items[b].CreatedAt)
		})
		if !paged {
			return map[string]any{"items": items}, nil
		}
		var nextCursor string
		if len(items) > limit {
			last := items[limit-1]
			nextCursor = encodePageCursor(last.CreatedAt, last.ID)
			items = items[:limit]
		}
		return map[string]any{"items": items, "nextCursor": nextCursor}, nil
	})
	s.route("GET /api/v1/interviews/{id}", true, false, func(w http.ResponseWriter, r *http.Request, d *Data, u userRecord) (any, error) {
		i, err := ownedInterview(d, u.ID, r.PathValue("id"))
		if err != nil {
			return nil, err
		}
		expireRuns(i, time.Now().UTC())
		return i, nil
	})
	s.route("POST /api/v1/interviews", true, false, func(w http.ResponseWriter, r *http.Request, d *Data, u userRecord) (any, error) {
		var b struct {
			ResumeVersionID, JobID, Mode       string
			Direction, TargetLevel, Difficulty string
			Topics                             []string
			Duration, QuestionCount            int
			CodingEnabled, Consent             bool
		}
		if err := decode(w, r, &b); err != nil {
			return nil, err
		}
		if b.Direction == "" {
			b.Direction = "通用技术"
		}
		if b.TargetLevel == "" {
			b.TargetLevel = "INTERNSHIP"
		}
		if b.Difficulty == "" {
			b.Difficulty = "STANDARD"
		}
		if len([]rune(b.Direction)) > 100 || !oneOf(b.TargetLevel, "INTERNSHIP", "JUNIOR", "MID", "SENIOR") || !oneOf(b.Difficulty, "BASIC", "STANDARD", "ADVANCED") || len(b.Topics) > 12 {
			return nil, fail(400, "INVALID_PLAN_INPUT", "方向最多100字符，级别/难度需有效，主题最多12项")
		}
		for _, topic := range b.Topics {
			if strings.TrimSpace(topic) == "" || len([]rune(topic)) > 100 {
				return nil, fail(400, "INVALID_PLAN_INPUT", "每项主题需1至100字符")
			}
		}
		if b.Mode == "" {
			b.Mode = "FORMAL"
		}
		if !oneOf(b.Mode, "FORMAL", "TRAINING") {
			return nil, fail(400, "INVALID_MODE", "面试模式必须为FORMAL或TRAINING")
		}
		if b.Duration == 0 {
			b.Duration = 45
		}
		if b.Duration != 15 && b.Duration != 30 && b.Duration != 45 {
			return nil, fail(400, "INVALID_DURATION", "时长必须为15、30或45分钟")
		}
		if b.QuestionCount == 0 {
			b.QuestionCount = 5
		}
		if b.QuestionCount != 3 && b.QuestionCount != 5 && b.QuestionCount != 8 {
			return nil, fail(400, "INVALID_QUESTION_COUNT", "主问题数量必须为3、5或8")
		}
		if b.ResumeVersionID != "" {
			v := d.Resumes[b.ResumeVersionID]
			if v == nil || v.OwnerID != u.ID || v.Deleted {
				return nil, fail(404, "NOT_FOUND", "简历版本不存在或无权访问")
			}
			if v.Status != "CONFIRMED" {
				return nil, fail(409, "RESUME_UNCONFIRMED", "请先确认经历声明再建立定制计划")
			}
		}
		if b.JobID != "" {
			j := d.Jobs[b.JobID]
			if j == nil || j.OwnerID != u.ID {
				return nil, fail(404, "NOT_FOUND", "岗位不存在或无权访问")
			}
		}
		rubric := "rubric-full-v1"
		if !b.CodingEnabled {
			rubric = "rubric-no-coding-v1"
		}
		i := &Interview{ID: id("interview"), OwnerID: u.ID, Version: 1, Mode: b.Mode, Duration: b.Duration, QuestionCount: b.QuestionCount, CodingEnabled: b.CodingEnabled, ResumeVersionID: b.ResumeVersionID, JobID: b.JobID, RubricVersion: rubric, TemplateVersion: "template-technical-v1", Status: "DRAFT", Stage: "FOUNDATION", Consent: b.Consent, Questions: []Question{}, Turns: []Turn{}, Runs: map[string]*Run{}, Requests: map[string]Receipt{}, CancelledRequests: map[string]bool{}, CreatedAt: time.Now().UTC()}
		i.Direction = b.Direction
		i.TargetLevel = b.TargetLevel
		i.Difficulty = b.Difficulty
		i.Topics = b.Topics
		i.Plan = planmodule.DefaultPlan(i.ID, b.QuestionCount, b.CodingEnabled)
		frozen, err := catalog.FreezePlanTx(r.Context(), d.sqlTx, i.Plan)
		if err != nil {
			return nil, fail(503, "CATALOG_UNAVAILABLE", "发布模板或评分规则暂不可用，面试尚未创建")
		}
		i.Plan = frozen
		i.RubricVersion = frozen.RubricVersion
		i.TemplateVersion = frozen.TemplateVersion
		i.OriginalMode = b.Mode
		if b.CodingEnabled {
			problemVersion := ""
			published, err := catalog.ActiveProblemTx(r.Context(), d.sqlTx)
			if err != nil {
				return nil, fail(503, "CATALOG_UNAVAILABLE", "发布题目暂不可用，面试尚未创建")
			}
			if published.ID != "" {
				problemVersion = published.ID
			}
			var problems []catalog.Problem
			if problemVersion != "" {
				problems, err = catalog.ResolveProblemsTx(r.Context(), d.sqlTx, problemVersion)
			} else {
				problems, err = catalog.BuiltInProblems()
			}
			if err != nil || len(problems) == 0 {
				return nil, fail(503, "CATALOG_UNAVAILABLE", "没有可用的已注册原创题目，面试尚未创建")
			}
			recent := make([]*Interview, 0, 5)
			for _, other := range d.Interviews {
				if other.OwnerID == u.ID && other.CodingEnabled && other.ProblemID != "" && !other.Deleted {
					recent = append(recent, other)
				}
			}
			sort.Slice(recent, func(a, b int) bool {
				if recent[a].CreatedAt.Equal(recent[b].CreatedAt) {
					return recent[a].ID > recent[b].ID
				}
				return recent[a].CreatedAt.After(recent[b].CreatedAt)
			})
			recentIDs := make([]string, 0, len(recent))
			for n, other := range recent {
				if n >= 5 {
					break
				}
				recentIDs = append(recentIDs, other.ProblemID)
			}
			selection, selectErr := catalog.SelectProblem(problems, i.ID, b.Topics, b.Difficulty, recentIDs)
			if selectErr != nil {
				return nil, fail(503, "PROBLEM_UNAVAILABLE", "没有符合当前难度的已注册题目")
			}
			i.ProblemID = selection.Problem.ProblemID
			i.ProblemSelectionFallback = selection.Fallback
			if problemVersion == "" {
				i.ProblemVersion = selection.Problem.ProtocolVersion
			} else {
				i.ProblemVersion = problemVersion
			}
		}
		d.Interviews[i.ID] = i
		return i, nil
	})
	s.route("POST /api/v1/interviews/{id}/start", true, false, func(w http.ResponseWriter, r *http.Request, d *Data, u userRecord) (any, error) {
		i, err := ownedInterview(d, u.ID, r.PathValue("id"))
		if err != nil {
			return nil, err
		}
		var b struct {
			RequestID       string
			ExpectedVersion int
		}
		if err = decode(w, r, &b); err != nil {
			return nil, err
		}
		fingerprint := requestFingerprint("START", struct{}{})
		if result, ok, err := replay(i, b.RequestID, fingerprint); ok {
			return result, err
		}
		if err = expected(i, b.ExpectedVersion); err != nil {
			return nil, err
		}
		if err = ensureSources(d, i); err != nil {
			return nil, err
		}
		if !oneOf(i.Status, "DRAFT", "PREP_FAILED", "IN_PROGRESS") {
			return nil, fail(409, "INVALID_STATE", "当前状态不可生成问题")
		}
		if q := currentQuestion(i); q != nil && !q.Answered {
			return nil, fail(409, "AWAITING_ANSWER", "请先回答或跳过当前题")
		}
		if mainCount(i) >= i.QuestionCount {
			return nil, fail(409, "QUESTION_BUDGET_EXHAUSTED", "主问题预算已用完，请进入编程或结束")
		}
		if i.Plan.Hash == "" {
			return nil, fail(409, "PLAN_REQUIRED", "旧记录缺少预先冻结的计划，须建立新面试；不能事后补权重")
		}
		if i.Plan.ConfirmedAt == nil {
			return nil, fail(409, "PLAN_CONFIRMATION_REQUIRED", "请先核对并明确确认当前计划")
		}
		run, err := s.claimRun(r.Context(), d, i, b.RequestID)
		if err != nil {
			return nil, err
		}
		if len(i.Questions) == 0 {
			i.Status = "PREPARING"
		}
		i.Version++
		run.InputVersion = i.Version
		run.RetrievalPackage.InterviewVersion = i.Version
		i.Requests[b.RequestID] = Receipt{RunID: run.ID, Version: i.Version, Fingerprint: fingerprint}
		return runResponse{Interview: i, Run: run}, nil
	})
	s.route("POST /api/v1/interviews/{id}/turns", true, false, func(w http.ResponseWriter, r *http.Request, d *Data, u userRecord) (any, error) {
		i, err := ownedInterview(d, u.ID, r.PathValue("id"))
		if err != nil {
			return nil, err
		}
		var b struct {
			RequestID, Intent, Text string
			ExpectedVersion         int
		}
		if err = decode(w, r, &b); err != nil {
			return nil, err
		}
		if b.Intent == "" {
			b.Intent = "ANSWER"
		}
		fingerprint := requestFingerprint("TURN", struct{ Intent, Text string }{b.Intent, b.Text})
		if result, ok, err := replay(i, b.RequestID, fingerprint); ok {
			return result, err
		}
		if err = expected(i, b.ExpectedVersion); err != nil {
			return nil, err
		}
		if i.Status != "IN_PROGRESS" || i.Stage == "CODING" || i.Stage == "WRAP_UP" {
			return nil, fail(409, "INVALID_STATE", "当前状态不能提交问答")
		}
		if err = requestID(b.RequestID); err != nil {
			return nil, err
		}
		if i.CancelledRequests[b.RequestID] {
			return nil, fail(409, "REQUEST_CANCELLED", "此请求已取消")
		}
		if b.Intent == "" {
			b.Intent = "ANSWER"
		}
		q := currentQuestion(i)
		if q == nil || q.Answered {
			return nil, fail(409, "NO_ACTIVE_QUESTION", "没有等待回答的问题")
		}
		if b.Intent == "REPEAT" {
			return map[string]any{"interview": i, "question": q, "replayed": true}, nil
		}
		if oneOf(b.Intent, "HINT", "REFERENCE", "FEEDBACK") {
			if i.Mode == "FORMAL" {
				return nil, fail(403, "FORMAL_MODE_RESTRICTION", "正式模拟不能查看提示或答案，请明确切换为训练模式")
			}
			return nil, fail(501, "ASSISTANCE_NOT_CONNECTED", "训练辅助尚未接入，当前不会伪造提示")
		}
		if !oneOf(b.Intent, "ANSWER", "SKIP") {
			return nil, fail(400, "INVALID_INTENT", "此接口仅接受ANSWER、SKIP、REPEAT；暂停结束请调用control")
		}
		if len([]rune(b.Text)) > 8000 {
			return nil, fail(400, "ANSWER_TOO_LONG", "回答最多8000字符")
		}
		if b.Intent == "ANSWER" && strings.TrimSpace(b.Text) == "" {
			return nil, fail(400, "EMPTY_ANSWER", "回答不能为空，可显式选择跳过")
		}
		turn := Turn{ID: id("turn"), QuestionID: q.ID, GroupID: q.GroupID, Intent: b.Intent, Text: b.Text, Assisted: i.Assisted, CreatedAt: time.Now().UTC()}
		i.Turns = append(i.Turns, turn)
		q.Answered = true
		i.Version++
		var run *Run
		var generationError *GenerationIssue
		// The answer is a business fact independent from accepting the next model
		// request. Busy runs or withdrawn source consent must not roll it back.
		if mainCount(i) < i.QuestionCount || b.Intent != "SKIP" {
			err = ensureSources(d, i)
			if err == nil {
				run, err = s.claimRun(r.Context(), d, i, b.RequestID)
			}
			if err != nil {
				var apiError *APIError
				if !errors.As(err, &apiError) {
					return nil, err
				}
				generationError = &GenerationIssue{Code: apiError.Code, Message: apiError.Message + "；本次回答已保存。处理完成后请使用新requestId重试生成。"}
			}
		}
		runID := ""
		if run != nil {
			runID = run.ID
		}
		i.Requests[b.RequestID] = Receipt{RunID: runID, TurnID: turn.ID, Version: i.Version, Fingerprint: fingerprint, GenerationError: generationError}
		return runResponse{Interview: i, Run: run, TurnPersisted: true, GenerationError: generationError}, nil
	})
	s.route("POST /api/v1/interviews/{id}/control", true, false, s.control)
	s.route("GET /api/v1/internal/interviews/{id}/context", false, true, func(w http.ResponseWriter, r *http.Request, d *Data, u userRecord) (any, error) {
		i, err := ownedInterview(d, u.ID, r.PathValue("id"))
		if err != nil {
			return nil, err
		}
		if err = ensureSources(d, i); err != nil {
			return nil, err
		}
		allowed := []string{}
		out := map[string]any{"interview": i}
		if i.ResumeVersionID != "" {
			v := d.Resumes[i.ResumeVersionID]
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
		}
		for _, t := range i.Turns {
			allowed = append(allowed, t.ID)
		}
		out["allowedEvidenceIds"] = allowed
		assigned := map[string]bool{}
		for _, q := range i.Questions {
			if q.Kind == "MAIN" {
				assigned[q.GroupID] = true
			}
		}
		out["nextRequiredSlot"] = i.Plan.NextSlot(assigned)
		for _, run := range i.Runs {
			if run.Status == "RUNNING" {
				if run.InputVersion != 0 && run.InputVersion != i.Version {
					return nil, fail(409, "RUN_CONTEXT_CHANGED", "生成输入版本已变化")
				}
				if err := addEvidence(r.Context(), d, i, run.RetrievalPackage, "QUESTION", run.ID, out); err != nil {
					return nil, err
				}
				break
			}
		}
		return out, nil
	})
	s.route("POST /api/v1/interviews/{id}/runs/{runId}/result", true, true, s.commitRun)
	s.route("POST /api/v1/interviews/{id}/runs/{runId}/failure", true, true, func(w http.ResponseWriter, r *http.Request, d *Data, u userRecord) (any, error) {
		i, err := ownedInterview(d, u.ID, r.PathValue("id"))
		if err != nil {
			return nil, err
		}
		run := i.Runs[r.PathValue("runId")]
		if run == nil {
			return nil, fail(404, "NOT_FOUND", "生成记录不存在")
		}
		var b struct{ Code, Message string }
		if err = decode(w, r, &b); err != nil {
			return nil, err
		}
		expireRuns(i, time.Now().UTC())
		if run.Status != "RUNNING" {
			return map[string]any{"interview": i, "run": run}, nil
		}
		run.Status = "FAILED"
		run.ErrorCode = b.Code
		if len(i.Questions) == 0 {
			i.Status = "PREP_FAILED"
		}
		i.Version++
		return map[string]any{"interview": i, "run": run}, nil
	})
	s.route("POST /api/v1/interviews/{id}/report", true, false, s.report)
	s.route("GET /api/v1/reports", false, false, func(w http.ResponseWriter, r *http.Request, d *Data, u userRecord) (any, error) {
		limit, cursor, paged, err := parsePage(r)
		if err != nil {
			return nil, err
		}
		items := []*Report{}
		for _, v := range d.Reports {
			if v.OwnerID == u.ID && visibleReport(d, v) && isAfterPageCursor(v.CreatedAt, v.ID, cursor) {
				items = append(items, reportView(d, v))
			}
		}
		sort.Slice(items, func(a, b int) bool {
			if items[a].CreatedAt.Equal(items[b].CreatedAt) {
				return items[a].ID > items[b].ID
			}
			return items[a].CreatedAt.After(items[b].CreatedAt)
		})
		if !paged {
			return map[string]any{"items": items}, nil
		}
		var nextCursor string
		if len(items) > limit {
			last := items[limit-1]
			nextCursor = encodePageCursor(last.CreatedAt, last.ID)
			items = items[:limit]
		}
		return map[string]any{"items": items, "nextCursor": nextCursor}, nil
	})
	s.assessmentRoutes()
}

func (s *Server) commitRun(w http.ResponseWriter, r *http.Request, d *Data, u userRecord) (any, error) {
	i, err := ownedInterview(d, u.ID, r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	run := i.Runs[r.PathValue("runId")]
	if run == nil {
		return nil, fail(404, "NOT_FOUND", "生成记录不存在")
	}
	if run.Status != "RUNNING" || i.CancelledRequests[run.RequestID] || time.Now().After(run.ExpiresAt) || oneOf(i.Status, "PAUSED", "COMPLETED") {
		return nil, fail(409, "RUN_NOT_ACTIVE", "生成已取消、超时或面试状态已改变")
	}
	if err = ensureSources(d, i); err != nil {
		return nil, err
	}
	if run.InputVersion != 0 && run.InputVersion != i.Version {
		return nil, fail(409, "RUN_CONTEXT_CHANGED", "生成输入版本已变化")
	}
	items, err := packageEvidence(r.Context(), d, i, run.RetrievalPackage, "QUESTION", run.ID, true)
	if err != nil {
		return nil, err
	}
	var b struct {
		Question, Stage, Kind string
		EvidenceIDs           []string
	}
	if err = decode(w, r, &b); err != nil {
		return nil, err
	}
	if strings.TrimSpace(b.Question) == "" || len([]rune(b.Question)) > 4000 {
		return nil, fail(400, "INVALID_MODEL_OUTPUT", "问题必须为1至4000字符")
	}
	if !oneOf(b.Stage, "FOUNDATION", "EXPERIENCE") {
		return nil, fail(400, "INVALID_MODEL_OUTPUT", "模型不能自行创建非问答阶段")
	}
	if b.Kind == "" {
		b.Kind = "MAIN"
	}
	if !oneOf(b.Kind, "MAIN", "FOLLOW_UP") {
		return nil, fail(400, "INVALID_MODEL_OUTPUT", "问题类型无效")
	}
	if i.Stage == "EXPERIENCE" && b.Stage == "FOUNDATION" {
		return nil, fail(409, "INVALID_STAGE", "不能退回已经结束的阶段")
	}
	allowed := map[string]bool{}
	if v := d.Resumes[i.ResumeVersionID]; v != nil && !v.Deleted {
		allowed[v.ID] = true
		for _, c := range v.Claims {
			if c.Confirmed {
				allowed[c.ID] = true
			}
		}
	}
	if i.JobID != "" {
		allowed[i.JobID] = true
	}
	for _, t := range i.Turns {
		allowed[t.ID] = true
	}
	for _, e := range items {
		allowed[e.ID] = true
	}
	for _, v := range b.EvidenceIDs {
		if !allowed[v] {
			return nil, fail(400, "INVALID_EVIDENCE", "模型引用了允许范围外的证据")
		}
	}
	group := id("group")
	if b.Kind == "FOLLOW_UP" {
		q := currentQuestion(i)
		if q == nil || !q.Answered || q.Stage != b.Stage {
			return nil, fail(409, "INVALID_FOLLOW_UP", "追问必须依附已回答的当前题")
		}
		group = q.GroupID
		count := 0
		for _, other := range i.Questions {
			if other.GroupID == group && other.Kind == "FOLLOW_UP" {
				count++
			}
		}
		if count >= i.Plan.FollowUpLimit {
			return nil, fail(409, "FOLLOW_UP_LIMIT", "已达到本场冻结模板的追问上限")
		}
		if len(b.EvidenceIDs) == 0 {
			return nil, fail(400, "MISSING_EVIDENCE", "追问必须引用本次实际回答或资料")
		}
	} else {
		if mainCount(i) >= i.QuestionCount {
			return nil, fail(409, "QUESTION_BUDGET_EXHAUSTED", "必要题组预算已用完")
		}
		for _, q := range i.Questions {
			if q.Text == b.Question {
				return nil, fail(409, "DUPLICATE_QUESTION", "不能重复同一问题")
			}
		}
		if i.Plan.Hash == "" || i.Plan.ConfirmedAt == nil {
			return nil, fail(409, "PLAN_REQUIRED", "必要题组计划未确认")
		}
		assigned := map[string]bool{}
		for _, q := range i.Questions {
			if q.Kind == "MAIN" {
				assigned[q.GroupID] = true
			}
		}
		slot := i.Plan.NextSlot(assigned)
		if slot == nil {
			return nil, fail(409, "QUESTION_BUDGET_EXHAUSTED", "必要题组槽位已用完")
		}
		if slot.Stage != b.Stage {
			return nil, fail(409, "PLAN_STAGE_MISMATCH", "主问题必须遵守已冻结的下一题组阶段")
		}
		group = slot.ID
	}
	q := Question{RetrievalPackage: run.RetrievalPackage, ID: id("question"), GroupID: group, Text: b.Question, Stage: b.Stage, Kind: b.Kind, EvidenceIDs: b.EvidenceIDs, CreatedAt: time.Now().UTC()}
	i.Questions = append(i.Questions, q)
	i.Stage = b.Stage
	i.Status = "IN_PROGRESS"
	run.Status = "SUCCEEDED"
	i.Version++
	return map[string]any{"interview": i, "run": run, "question": q, "persisted": true}, nil
}

func (s *Server) control(w http.ResponseWriter, r *http.Request, d *Data, u userRecord) (any, error) {
	i, err := ownedInterview(d, u.ID, r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	var b struct {
		Action, RequestID, SelectedSubmissionID, SelectedAttemptID string
		CodingSkipped                                              bool
		ExpectedVersion                                            int
	}
	if err = decode(w, r, &b); err != nil {
		return nil, err
	}
	if b.Action == "CANCEL" {
		if err = requestID(b.RequestID); err != nil {
			return nil, err
		}
		if i.CancelledRequests[b.RequestID] {
			return i, nil
		}
		for _, run := range i.Runs {
			if run.RequestID == b.RequestID && run.Status != "RUNNING" {
				return i, nil
			}
		}
		if i.Status == "COMPLETED" {
			return nil, fail(409, "INTERVIEW_COMPLETED", "已完成的面试不能继续修改")
		}
		i.CancelledRequests[b.RequestID] = true
		cancelledActive := false
		for _, run := range i.Runs {
			if run.RequestID == b.RequestID && run.Status == "RUNNING" {
				run.Status = "CANCELLED"
				cancelledActive = true
			}
		}
		if cancelledActive && i.Status == "PREPARING" {
			i.Status = "PREP_FAILED"
		}
		i.Version++
		return i, nil
	}
	if b.ExpectedVersion != 0 {
		if err = expected(i, b.ExpectedVersion); err != nil {
			return nil, err
		}
	}
	if i.Status == "COMPLETED" {
		return nil, fail(409, "INTERVIEW_COMPLETED", "已完成的面试不能继续修改")
	}
	switch b.Action {
	case "PAUSE":
		if !oneOf(i.Status, "IN_PROGRESS", "PREPARING") {
			return nil, fail(409, "INVALID_STATE", "当前不可暂停")
		}
		i.Status = "PAUSED"
	case "RESUME":
		if i.Status != "PAUSED" {
			return nil, fail(409, "INVALID_STATE", "仅暂停的面试可恢复")
		}
		if len(i.Questions) == 0 {
			i.Status = "DRAFT"
		} else {
			i.Status = "IN_PROGRESS"
		}
	case "SWITCH_TO_TRAINING":
		i.Mode = "TRAINING"
		i.Assisted = true
	case "CODING":
		if !i.CodingEnabled {
			return nil, fail(409, "CODING_DISABLED", "本场模板未启用编程")
		}
		i.Status = "IN_PROGRESS"
		i.Stage = "CODING"
	case "FINISH":
		if i.CodingEnabled {
			if b.CodingSkipped {
				if b.SelectedSubmissionID != "" {
					return nil, fail(400, "INVALID_SELECTION", "跳过编程与选定提交不能同时选择")
				}
				i.CodingSkipped = true
			} else {
				sub := d.Submissions[b.SelectedSubmissionID]
				if sub == nil || sub.OwnerID != u.ID || sub.InterviewID != i.ID || sub.Kind != "FORMAL" {
					return nil, fail(409, "SUBMISSION_SELECTION_REQUIRED", "结束前须明确选定正式提交和执行尝试，或明确跳过")
				}
				found := false
				for _, a := range sub.Attempts {
					if a.ID == b.SelectedAttemptID {
						found = true
					}
				}
				if !found {
					return nil, fail(409, "ATTEMPT_SELECTION_REQUIRED", "请选择本提交的一次执行尝试")
				}
				i.SelectedSubmissionID = sub.ID
				i.SelectedAttemptID = b.SelectedAttemptID
			}
		}
		i.Status = "COMPLETED"
		i.Stage = "WRAP_UP"
	default:
		return nil, fail(400, "INVALID_ACTION", "不支持的控制动作")
	}
	for _, run := range i.Runs {
		if run.Status == "RUNNING" {
			run.Status = "CANCELLED"
		}
	}
	i.Version++
	return i, nil
}

func (s *Server) report(w http.ResponseWriter, r *http.Request, d *Data, u userRecord) (any, error) {
	i, err := ownedInterview(d, u.ID, r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	if i.Status != "COMPLETED" {
		return nil, fail(409, "INTERVIEW_NOT_COMPLETED", "请先完成面试并确认计分提交")
	}
	var input struct{ AssessmentID string }
	if r.Body != nil && r.ContentLength != 0 {
		if err := decode(w, r, &input); err != nil {
			return nil, err
		}
	}
	report, err := buildReport(d, i, input.AssessmentID)
	if err != nil {
		return nil, fail(409, "ASSESSMENT_EVIDENCE_INVALID", err.Error())
	}
	d.Reports[report.ID] = report
	return reportView(d, report), nil
}
