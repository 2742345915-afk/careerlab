// Package catalog owns immutable, validated configuration snapshots. Only
// supported question stages and the registered original coding protocol can be
// published; an operator cannot introduce arbitrary executables through JSON.
package catalog

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"sort"
	"strings"
	"time"

	"careerlab/server/internal/modules/codingprotocol"
	planmodule "careerlab/server/internal/modules/interview"
)

const TemplateKind = "TEMPLATE"
const RubricKind = "RUBRIC"
const ProblemKind = "PROBLEM"
const OriginalProblem = "original-missing-integer"
const OriginalProtocol = "problem-v1"

type Template struct {
	FoundationTarget string `json:"foundationTarget"`
	ExperienceTarget string `json:"experienceTarget"`
	FollowUpLimit    int    `json:"followUpLimit"`
}
type Rubric struct {
	Dimensions         map[string]map[string]int64 `json:"dimensions"`
	TextStageWeights   map[string]planmodule.Ratio `json:"textStageWeights"`
	CodingStageWeights map[string]planmodule.Ratio `json:"codingStageWeights"`
}
type Problem struct {
	ProblemID       string   `json:"problemId"`
	ProtocolVersion string   `json:"protocolVersion"`
	Title           string   `json:"title"`
	EditorialNotes  string   `json:"editorialNotes"`
	RightsHolder    string   `json:"rightsHolder"`
	LicenseEvidence string   `json:"licenseEvidence"`
	Topics          []string `json:"topics"`
	Difficulty      string   `json:"difficulty"`
}
type ProblemPool struct {
	Problems []Problem `json:"problems"`
}
type Version struct {
	ID          string          `json:"id"`
	Kind        string          `json:"kind"`
	Name        string          `json:"name"`
	State       string          `json:"state"`
	Payload     json.RawMessage `json:"payload"`
	ContentHash string          `json:"contentHash"`
	Validation  []string        `json:"validation"`
	CreatedBy   string          `json:"createdBy"`
	CreatedAt   time.Time       `json:"createdAt"`
	Active      bool            `json:"active"`
}
type Head struct {
	Kind            string  `json:"kind"`
	ActiveVersionID *string `json:"activeVersionId"`
	Revision        int     `json:"revision"`
}
type Input struct {
	Kind    string          `json:"kind"`
	Name    string          `json:"name"`
	Payload json.RawMessage `json:"payload"`
}
type Error struct {
	Status        int
	Code, Message string
}

func (e *Error) Error() string                    { return e.Code + ": " + e.Message }
func fail(status int, code, message string) error { return &Error{status, code, message} }
func knownKind(kind string) bool {
	return kind == TemplateKind || kind == RubricKind || kind == ProblemKind
}
func decode(data []byte, value any) error {
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(value); err != nil {
		return err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return fmt.Errorf("extra JSON content")
	}
	return nil
}
func bounded(value string, limit int) bool {
	return strings.TrimSpace(value) != "" && len([]rune(value)) <= limit
}
func Validate(kind string, data json.RawMessage) ([]string, error) {
	checks := []string{}
	switch kind {
	case TemplateKind:
		var config Template
		if err := decode(data, &config); err != nil || !bounded(config.FoundationTarget, 1500) || !bounded(config.ExperienceTarget, 1500) || config.FollowUpLimit < 0 || config.FollowUpLimit > 2 {
			return checks, fail(400, "INVALID_TEMPLATE", "模板需提供基础/经历目标，追问上限为0至2；支持的主问题数量为3/5/8")
		}
		checks = append(checks, "支持的两个阶段与目标已校验", "追问上限已校验；保持预先冻结的题组预算")
	case RubricKind:
		var config Rubric
		if err := decode(data, &config); err != nil {
			return checks, fail(400, "INVALID_RUBRIC", "评分规则字段格式无效")
		}
		if err := planmodule.ValidateRubricDimensions(config.Dimensions); err != nil {
			return checks, fail(400, "INVALID_RUBRIC", err.Error())
		}
		if err := validateStageWeights(config.TextStageWeights, []string{"FOUNDATION", "EXPERIENCE"}); err != nil {
			return checks, err
		}
		if err := validateStageWeights(config.CodingStageWeights, []string{"FOUNDATION", "EXPERIENCE", "CODING"}); err != nil {
			return checks, err
		}
		checks = append(checks, "固定维度集合与每阶段100分总量已校验", "有/无编程阶段有理数权重均精确合计1", "编程内部规则固定为测试60分、人工维度40分")
	case ProblemKind:
		pool, err := decodeProblemPool(data)
		if err != nil || len(pool.Problems) == 0 || len(pool.Problems) > 100 {
			return checks, fail(400, "UNSUPPORTED_PROBLEM_PROTOCOL", "题池必须包含1至100项已注册原创题目")
		}
		seen := map[string]bool{}
		for _, problem := range pool.Problems {
			_, ok := codingprotocol.LookupProtocol(problem.ProblemID, problem.ProtocolVersion)
			if !ok || seen[problem.ProblemID] || !bounded(problem.Title, 200) || len([]rune(problem.EditorialNotes)) > 3000 || !bounded(problem.RightsHolder, 200) || !bounded(problem.LicenseEvidence, 8000) || problem.Difficulty != "BASIC" && problem.Difficulty != "STANDARD" && problem.Difficulty != "ADVANCED" || len(problem.Topics) == 0 || len(problem.Topics) > 8 {
				return checks, fail(400, "UNSUPPORTED_PROBLEM_PROTOCOL", "题目必须选择已注册原创协议，并提供唯一ID、标题、许可、1至8个主题与有效难度")
			}
			seen[problem.ProblemID] = true
			for _, topic := range problem.Topics {
				if !bounded(topic, 80) {
					return checks, fail(400, "INVALID_PROBLEM_METADATA", "题目主题需为1至80字符")
				}
			}
		}
		checks = append(checks, "所有题目均映射到服务端已注册原创协议", "GO/JAVASCRIPT驱动、样例/正式测试、比较器和资源限制由服务端注册表固定；本次未执行第三方代码")
	default:
		return checks, fail(400, "INVALID_CATALOG_KIND", "配置类型无效")
	}
	return checks, nil
}
func validateStageWeights(weights map[string]planmodule.Ratio, stages []string) error {
	if len(weights) != len(stages) {
		return fail(400, "INVALID_STAGE_WEIGHTS", "阶段权重集合不完整")
	}
	total := new(big.Rat)
	for _, stage := range stages {
		ratio, ok := weights[stage]
		if !ok || ratio.Numerator <= 0 || ratio.Denominator <= 0 || ratio.Numerator > 100000 || ratio.Denominator > 100000 {
			return fail(400, "INVALID_STAGE_WEIGHTS", "阶段权重需为正有理数且分子/分母不大于100000")
		}
		total.Add(total, big.NewRat(ratio.Numerator, ratio.Denominator))
	}
	if total.Cmp(big.NewRat(1, 1)) != 0 {
		return fail(400, "INVALID_STAGE_WEIGHTS", "阶段权重需精确合计1")
	}
	return nil
}
func Defaults() map[string]any {
	problems := make([]Problem, 0, len(codingprotocol.All()))
	for _, definition := range codingprotocol.All() {
		problems = append(problems, Problem{ProblemID: definition.ID, ProtocolVersion: definition.Version, Title: definition.Title, RightsHolder: "CareerLab项目原创", LicenseEvidence: "CareerLab原创实现与题面；发布前由维护者确认许可记录", Topics: definition.Topics, Difficulty: definition.Difficulty})
	}
	return map[string]any{
		TemplateKind: Template{FoundationTarget: "岗位所需基础能力与应用边界", ExperienceTarget: "经历责任、设计取舍与验证依据；无简历时只作基础设计练习", FollowUpLimit: 2},
		RubricKind:   Rubric{Dimensions: map[string]map[string]int64{"FOUNDATION": planmodule.RubricWeights(planmodule.Plan{}, "FOUNDATION"), "EXPERIENCE": planmodule.RubricWeights(planmodule.Plan{}, "EXPERIENCE")}, TextStageWeights: map[string]planmodule.Ratio{"FOUNDATION": {Numerator: 2, Denominator: 5}, "EXPERIENCE": {Numerator: 3, Denominator: 5}}, CodingStageWeights: map[string]planmodule.Ratio{"FOUNDATION": {Numerator: 3, Denominator: 10}, "EXPERIENCE": {Numerator: 3, Denominator: 10}, "CODING": {Numerator: 2, Denominator: 5}}},
		ProblemKind:  ProblemPool{Problems: problems},
	}
}

func decodeProblemPool(data []byte) (ProblemPool, error) {
	var shape map[string]json.RawMessage
	if err := json.Unmarshal(data, &shape); err != nil || shape == nil {
		return ProblemPool{}, fmt.Errorf("invalid problem payload")
	}
	if _, ok := shape["problems"]; ok {
		var pool ProblemPool
		if err := decode(data, &pool); err != nil {
			return ProblemPool{}, err
		}
		return pool, nil
	}
	var problem Problem
	if err := decode(data, &problem); err != nil {
		return ProblemPool{}, err
	}
	if definition, ok := codingprotocol.LookupProtocol(problem.ProblemID, problem.ProtocolVersion); ok {
		if len(problem.Topics) == 0 {
			problem.Topics = append([]string{}, definition.Topics...)
		}
		if problem.Difficulty == "" {
			problem.Difficulty = definition.Difficulty
		}
	}
	return ProblemPool{Problems: []Problem{problem}}, nil
}

func DecodeProblems(data []byte) ([]Problem, error) {
	pool, err := decodeProblemPool(data)
	if err != nil {
		return nil, err
	}
	return pool.Problems, nil
}

const (
	SelectionTopicRelaxed          = "TOPIC_RELAXED"
	SelectionRecentReused          = "RECENT_REUSED"
	SelectionTopicAndRecentRelaxed = "TOPIC_AND_RECENT_RELAXED"
)

type ProblemSelection struct {
	Problem  Problem
	Fallback string
}

// SelectProblem uses deterministic staged relaxation. Exact topic+difficulty
// avoids recently assigned problems first, then relaxes topics, then recency.
func SelectProblem(problems []Problem, interviewID string, topics []string, difficulty string, recentIDs []string) (ProblemSelection, error) {
	if len(problems) == 0 || interviewID == "" {
		return ProblemSelection{}, fmt.Errorf("no eligible registered problems")
	}
	preferred := map[string]bool{}
	for _, topic := range topics {
		if topic = strings.TrimSpace(topic); topic != "" {
			preferred[topic] = true
		}
	}
	recent := map[string]bool{}
	for _, id := range recentIDs {
		recent[id] = true
	}
	stages := []struct {
		topic, recent bool
		fallback      string
	}{{true, true, ""}, {false, true, SelectionTopicRelaxed}, {true, false, SelectionRecentReused}, {false, false, SelectionTopicAndRecentRelaxed}}
	for _, stage := range stages {
		ids := []string{}
		for _, problem := range problems {
			if problem.Difficulty != difficulty || stage.topic && !matchesTopic(problem.Topics, preferred) || stage.recent && recent[problem.ProblemID] {
				continue
			}
			ids = append(ids, problem.ProblemID)
		}
		sort.Strings(ids)
		if len(ids) == 0 {
			continue
		}
		idx := int(stableIndex(interviewID, ids))
		for _, problem := range problems {
			if problem.ProblemID == ids[idx] {
				return ProblemSelection{Problem: problem, Fallback: stage.fallback}, nil
			}
		}
	}
	return ProblemSelection{}, fmt.Errorf("no registered problem matches requested difficulty")
}

func matchesTopic(problemTopics []string, preferred map[string]bool) bool {
	if len(preferred) == 0 {
		return true
	}
	for _, topic := range problemTopics {
		if preferred[topic] {
			return true
		}
	}
	return false
}
func stableIndex(key string, ids []string) uint64 {
	h := sha256.Sum256([]byte(key))
	var n uint64
	for _, b := range h[:8] {
		n = n*256 + uint64(b)
	}
	return n % uint64(len(ids))
}
