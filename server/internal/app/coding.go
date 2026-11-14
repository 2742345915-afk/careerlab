package app

import (
	"net/http"
	"sort"
	"time"

	"careerlab/server/internal/modules/catalog"
	codingmodule "careerlab/server/internal/modules/coding"
)

// ConfigureJudge is called during bootstrap before requests are served. A nil
// gateway preserves explicit missing-Judge errors; it never enables execution in
// the business process or falls back to a local command runner.
func (s *Server) ConfigureJudge(service *codingmodule.Service) { s.judge = service }

func (s *Server) JudgeConfigured() bool { return s.judge != nil }

func (s *Server) judgeAttempt(requestID, language, kind string) Attempt {
	if s.judge != nil {
		return s.judge.NewAttempt(requestID, language, kind)
	}
	return unavailableJudgeAttempt(requestID)
}

type submissionInput struct {
	RequestID       string `json:"requestId"`
	Kind            string `json:"kind"`
	Language        string `json:"language"`
	Code            string `json:"code"`
	ExpectedVersion int    `json:"expectedVersion,omitempty"`
}

func (s *Server) codingRoutes() {
	s.route("GET /api/v1/problems/{id}", false, false, func(w http.ResponseWriter, r *http.Request, d *Data, u userRecord) (any, error) {
		if r.PathValue("id") != "original-missing-integer" {
			return nil, fail(404, "NOT_FOUND", "题目不存在")
		}
		problem := originalProblem()
		versionID := r.URL.Query().Get("version")
		if versionID == "" && s.Pool() != nil {
			published, err := catalog.ActiveProblemTx(r.Context(), d.sqlTx)
			if err != nil {
				return nil, fail(503, "CATALOG_UNAVAILABLE", "题目配置暂不可用")
			}
			versionID = published.ID
		}
		if versionID != "" && versionID != "problem-v1" {
			config, err := catalog.ResolveProblemTx(r.Context(), d.sqlTx, versionID)
			if err != nil {
				return nil, fail(404, "PROBLEM_VERSION_UNAVAILABLE", "题目版本不可用")
			}
			problem["version"] = versionID
			problem["title"] = config.Title
			problem["rightsHolder"] = config.RightsHolder
			problem["licenseEvidence"] = config.LicenseEvidence
		}
		if s.judge != nil {
			problem["runtimeVersions"] = s.judge.RuntimeVersions()
			problem["license"] = "本项目原创开发示例题；未接入 Hot 100。执行由独立 Judge 网关受理；通过仅代表固定测试覆盖。"
		}
		return problem, nil
	})
	s.route("GET /api/v1/interviews/{id}/submissions", false, false, func(w http.ResponseWriter, r *http.Request, d *Data, u userRecord) (any, error) {
		if _, err := ownedInterview(d, u.ID, r.PathValue("id")); err != nil {
			return nil, err
		}
		items := []*Submission{}
		for _, item := range d.Submissions {
			if item.OwnerID == u.ID && item.InterviewID == r.PathValue("id") {
				items = append(items, item)
			}
		}
		sort.Slice(items, func(i, j int) bool { return items[i].CreatedAt.After(items[j].CreatedAt) })
		return map[string]any{"items": items}, nil
	})
	s.route("POST /api/v1/interviews/{id}/submissions/{submissionId}", true, false, func(w http.ResponseWriter, r *http.Request, d *Data, u userRecord) (any, error) {
		i, err := ownedInterview(d, u.ID, r.PathValue("id"))
		if err != nil {
			return nil, err
		}
		var b submissionInput
		if err = decode(w, r, &b); err != nil {
			return nil, err
		}
		submissionID := r.PathValue("submissionId")
		if len(submissionID) < 8 || len(submissionID) > 128 {
			return nil, fail(400, "INVALID_SUBMISSION_ID", "submissionId 需要8至128字符")
		}
		if err = requestID(b.RequestID); err != nil {
			return nil, err
		}
		if !i.CodingEnabled || i.ProblemID == "" || i.ProblemVersion == "" {
			return nil, fail(503, "PROBLEM_UNAVAILABLE", "本场没有可用的固定题目版本，代码未受理")
		}
		if !oneOf(b.Kind, "SAMPLE", "FORMAL") || !oneOf(b.Language, "GO", "JAVASCRIPT") || len([]rune(b.Code)) > 50000 {
			return nil, fail(400, "INVALID_SUBMISSION", "提交类型、语言无效或代码超过50000字符")
		}
		codeHash := digest(b.Code)
		if existing := d.Submissions[submissionID]; existing != nil && (existing.OwnerID != u.ID || existing.InterviewID != i.ID) {
			return nil, fail(409, "SUBMISSION_ID_UNAVAILABLE", "该提交标识不可用")
		}
		for _, existing := range d.Submissions {
			if existing.OwnerID != u.ID || existing.InterviewID != i.ID {
				continue
			}
			matches := existing.Hash == codeHash && existing.Language == b.Language && existing.Kind == b.Kind && existing.ID == submissionID
			if existing.RequestID == b.RequestID {
				if matches {
					return existing, nil
				}
				return nil, fail(409, "IDEMPOTENCY_CONFLICT", "requestId 已用于另一份提交")
			}
			for _, attempt := range existing.Attempts {
				if attempt.RequestID == b.RequestID {
					if matches {
						return existing, nil
					}
					return nil, fail(409, "IDEMPOTENCY_CONFLICT", "requestId 已用于另一份执行尝试")
				}
			}
		}
		if existing := d.Submissions[submissionID]; existing != nil {
			if existing.Hash != codeHash || existing.Language != b.Language || existing.Kind != b.Kind || existing.ProblemID != i.ProblemID || existing.ProblemVersion != i.ProblemVersion {
				return nil, fail(409, "SUBMISSION_IMMUTABLE", "提交快照不可覆盖，请创建新的提交")
			}
			if err = codingWritable(i, b); err != nil {
				return nil, err
			}
			existing.Attempts = append(existing.Attempts, s.judgeAttempt(b.RequestID, b.Language, b.Kind))
			return withStatus(http.StatusCreated, existing), nil
		}
		if submissionIDIsValid(submissionID) == "" {
			return nil, fail(400, "INVALID_SUBMISSION_ID", "submissionId 无效")
		}
		if err = codingWritable(i, b); err != nil {
			return nil, err
		}
		sub := &Submission{ID: submissionID, OwnerID: u.ID, InterviewID: i.ID, RequestID: b.RequestID, Kind: b.Kind, ProblemID: i.ProblemID, ProblemVersion: i.ProblemVersion, Language: b.Language, Code: b.Code, Hash: codeHash, Attempts: []Attempt{s.judgeAttempt(b.RequestID, b.Language, b.Kind)}, CreatedAt: time.Now().UTC()}
		d.Submissions[sub.ID] = sub
		return withStatus(http.StatusCreated, sub), nil
	})
	s.route("PUT /api/v1/interviews/{id}/complexity", true, false, func(w http.ResponseWriter, r *http.Request, d *Data, u userRecord) (any, error) {
		i, err := ownedInterview(d, u.ID, r.PathValue("id"))
		if err != nil {
			return nil, err
		}
		var b struct {
			Time, Space, Explanation string
			ExpectedVersion          int
		}
		if err = decode(w, r, &b); err != nil {
			return nil, err
		}
		if err = expected(i, b.ExpectedVersion); err != nil {
			return nil, err
		}
		if !i.CodingEnabled || i.Status != "IN_PROGRESS" || i.Stage != "CODING" {
			return nil, fail(409, "INVALID_STATE", "仅在编程阶段保存复杂度说明")
		}
		if len([]rune(b.Time)) > 200 || len([]rune(b.Space)) > 200 || len([]rune(b.Explanation)) > 8000 {
			return nil, fail(400, "INVALID_COMPLEXITY", "复杂度表达最多200字符，解释最多8000字符")
		}
		i.Complexity = Complexity{Time: b.Time, Space: b.Space, Explanation: b.Explanation}
		i.Version++
		return i, nil
	})
}

func codingWritable(i *Interview, b submissionInput) error {
	if b.ExpectedVersion != 0 {
		if err := expected(i, b.ExpectedVersion); err != nil {
			return err
		}
	}
	if i.Status != "IN_PROGRESS" || i.Stage != "CODING" {
		return fail(409, "INVALID_STATE", "代码执行请求仅在编程阶段受理")
	}
	return nil
}

func originalProblem() map[string]any {
	return map[string]any{
		"id": "original-missing-integer", "version": "problem-v1", "title": "找到缺失的最小非负整数",
		"statement":       "给定一个包含非负整数的数组，返回没有出现在数组中的最小非负整数。输入可以为空，也可以包含重复值。请独立实现函数，并说明时间与空间复杂度。",
		"constraints":     []string{"0 ≤ nums.length ≤ 100000", "0 ≤ nums[i] ≤ 1000000", "允许修改输入；请在解释中说明"},
		"examples":        []map[string]any{{"input": []int{0, 2, 2, 4}, "output": 1}, {"input": []int{1, 2, 3}, "output": 0}, {"input": []int{}, "output": 0}},
		"templates":       map[string]string{"GO": "func missingInteger(nums []int) int {\n    // 在此独立实现\n    return 0\n}", "JAVASCRIPT": "function missingInteger(nums) {\n  // 在此独立实现\n  return 0;\n}"},
		"license":         "本项目原创开发示例题；未接入 Hot 100。代码提交会保存快照，执行设施未配置时不会伪造测试结果。",
		"runtimeVersions": map[string]string{"GO": "unconfigured", "JAVASCRIPT": "unconfigured"},
	}
}

func unavailableJudgeAttempt(requestID string) Attempt {
	return Attempt{ID: id("attempt"), RequestID: requestID, Status: "SYSTEM_ERROR", ErrorCode: "JUDGE_NOT_CONFIGURED", Message: "执行设施未配置；代码快照已保存，但没有产生测试结果", RuntimeVersion: "unconfigured", TestSetVersion: "unconfigured", ComparatorVersion: "unconfigured", CreatedAt: time.Now().UTC()}
}

func submissionIDIsValid(id string) string {
	for _, r := range id {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return ""
		}
	}
	return id
}
