package model

import (
	"encoding/json"
	"fmt"
)

type Option struct {
	Key  string `json:"key"`
	Text string `json:"text"`
}

type BlankSpec struct {
	Accept     []string `json:"accept"`
	IgnoreCase bool     `json:"ignore_case"`
	Trim       *bool    `json:"trim,omitempty"`
}

// TestCase 程序题测试用例：运行输入 stdin 与期望输出 stdout。
type TestCase struct {
	Input  string `json:"input"`
	Output string `json:"output"`
}

type Question struct {
	Scoring      string            `json:"scoring,omitempty"` // 空为正常判分，full_credit 全员给分，void 作废
	ID           string            `json:"id"`
	Type         string            `json:"type"` // single / multiple / judge / blank / program
	Stem         string            `json:"stem"` // 富文本 HTML（服务端清洗后）
	Score        float64           `json:"score"`
	Options      []Option          `json:"options,omitempty"`
	Answer       json.RawMessage   `json:"answer,omitempty"` // 选择题: ["A"]；判断题: true/false
	Blanks       []BlankSpec       `json:"blanks,omitempty"`
	CodeTemplate string            `json:"code_template,omitempty"` // 仅 blank：代码模板，用 {{1}}、{{2}} 表示第 1、2 空
	Language     string            `json:"language,omitempty"`      // 仅 program，固定 python
	StarterCode  string            `json:"starter_code,omitempty"`  // 仅 program
	RunInput     string            `json:"run_input,omitempty"`     // 仅 blank：运行代码模板时的输入 stdin
	TestCases    []TestCase        `json:"test_cases,omitempty"`    // 仅 program：测试用例（必填），按输出比对判分
	TimeLimitMS  int               `json:"time_limit_ms,omitempty"` // 仅 program / blank，默认 2000
	Reference    string            `json:"reference,omitempty"`     // 仅 program，参考答案/评分要点
	Images       map[string]string `json:"images,omitempty"`        // 仅试卷 JSON 导入：图片名称 → data URI 或压缩包内路径
}

type Paper struct {
	MultiplePartial bool              `json:"multiple_partial"`
	Questions       []Question        `json:"questions"`
	Images          map[string]string `json:"images,omitempty"` // 仅试卷 JSON 导入：图片名称 → data URI 或压缩包内路径
}

func ParsePaper(raw string) (*Paper, error) {
	var p Paper
	if raw == "" || raw == "null" {
		return &Paper{}, nil
	}
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		return nil, fmt.Errorf("试卷 JSON 解析失败: %w", err)
	}
	return &p, nil
}

func (q *Question) Choices() []string {
	var arr []string
	if len(q.Answer) > 0 {
		_ = json.Unmarshal(q.Answer, &arr)
	}
	return arr
}

func (q *Question) BoolAnswer() (bool, error) {
	var b bool
	if len(q.Answer) == 0 {
		return false, fmt.Errorf("缺少答案")
	}
	if err := json.Unmarshal(q.Answer, &b); err != nil {
		return false, fmt.Errorf("判断题答案必须为 true/false")
	}
	return b, nil
}

func (b BlankSpec) ShouldTrim() bool {
	if b.Trim == nil {
		return true
	}
	return *b.Trim
}
