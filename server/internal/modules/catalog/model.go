// Package catalog owns immutable, validated configuration snapshots. Only
// supported question stages and the registered original coding protocol can be
// published; an operator cannot introduce arbitrary executables through JSON.
package catalog

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"strings"
	"time"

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
	ProblemID       string `json:"problemId"`
	ProtocolVersion string `json:"protocolVersion"`
	Title           string `json:"title"`
	EditorialNotes  string `json:"editorialNotes"`
	RightsHolder    string `json:"rightsHolder"`
	LicenseEvidence string `json:"licenseEvidence"`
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
		var config Problem
		if err := decode(data, &config); err != nil || config.ProblemID != OriginalProblem || config.ProtocolVersion != OriginalProtocol || !bounded(config.Title, 200) || len([]rune(config.EditorialNotes)) > 3000 || !bounded(config.RightsHolder, 200) || !bounded(config.LicenseEvidence, 8000) {
			return checks, fail(400, "UNSUPPORTED_PROBLEM_PROTOCOL", "当前仅发布原创缺失整数题的标题、说明与许可版本；新增算法、题面语义、测试集或比较器需实现并验证新的执行协议")
		}
		checks = append(checks, "原创缺失整数执行协议已注册", "GO/JAVASCRIPT驱动、样例/正式测试、整数比较器固定；本次未执行第三方代码")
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
	return map[string]any{
		TemplateKind: Template{FoundationTarget: "岗位所需基础能力与应用边界", ExperienceTarget: "经历责任、设计取舍与验证依据；无简历时只作基础设计练习", FollowUpLimit: 2},
		RubricKind:   Rubric{Dimensions: map[string]map[string]int64{"FOUNDATION": planmodule.RubricWeights(planmodule.Plan{}, "FOUNDATION"), "EXPERIENCE": planmodule.RubricWeights(planmodule.Plan{}, "EXPERIENCE")}, TextStageWeights: map[string]planmodule.Ratio{"FOUNDATION": {Numerator: 2, Denominator: 5}, "EXPERIENCE": {Numerator: 3, Denominator: 5}}, CodingStageWeights: map[string]planmodule.Ratio{"FOUNDATION": {Numerator: 3, Denominator: 10}, "EXPERIENCE": {Numerator: 3, Denominator: 10}, "CODING": {Numerator: 2, Denominator: 5}}},
		ProblemKind:  Problem{ProblemID: OriginalProblem, ProtocolVersion: OriginalProtocol, Title: "找到缺失的最小非负整数", RightsHolder: "CareerLab项目原创", LicenseEvidence: "项目原创示例算法题；请在正式发布前由维护者核对许可依据"},
	}
}
