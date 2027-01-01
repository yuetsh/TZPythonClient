package service

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"

	"tzpython/internal/judge"
)

// CodeRunResult 学生试运行结果（不计入成绩，不写入提交记录）。
type CodeRunResult struct {
	Status     string `json:"status"` // success / failed / timeout / error
	ExitCode   int    `json:"exit_code"`
	Stdout     string `json:"stdout"`
	Stderr     string `json:"stderr"`
	DurationMS int    `json:"duration_ms"`
	Reason     string `json:"reason,omitempty"`
}

var blankPlaceholderRe = regexp.MustCompile(`\{\{\s*(\d+)\s*\}\}`)

// fillBlankTemplate 将代码模板中的 {{n}} 替换为学生填写的第 n 空。
func fillBlankTemplate(tpl string, blanks []string) string {
	return blankPlaceholderRe.ReplaceAllStringFunc(tpl, func(m string) string {
		sub := blankPlaceholderRe.FindStringSubmatch(m)
		if len(sub) < 2 {
			return ""
		}
		idx, err := strconv.Atoi(sub[1])
		if err != nil || idx < 1 || idx > len(blanks) {
			return ""
		}
		return blanks[idx-1]
	})
}

// RunStudentCode 学生在答题过程中试运行代码：
// 程序题运行学生当前编写的代码（使用题目配置的输入与时限）；
// 代码填空题将填写内容代入代码模板后运行。仅限考试进行中且未提交时使用。
// input 为学生自填的测试输入（stdin）：程序题留空时使用第一个测试用例的输入，代码填空题留空时使用题目配置的 run_input。
func (s *Service) RunStudentCode(examNo, questionID, code string, blanks []string, testInput string) (*CodeRunResult, error) {
	examNo = strings.TrimSpace(examNo)
	questionID = strings.TrimSpace(questionID)
	if questionID == "" {
		return nil, errors.New("缺少题号")
	}
	now := time.Now().UTC()
	s.mu.Lock()
	sess, exam, state, err := s.resolveStudentExam(examNo, now)
	if err != nil || sess == nil || exam == nil {
		s.mu.Unlock()
		return nil, errors.New("当前没有考试")
	}
	if state != "running" {
		s.mu.Unlock()
		return nil, errors.New("考试未在进行中，不能试运行")
	}
	// 截止后的宽限期只用于保存草稿与提交，不再允许试运行
	if t, ok := parseTime(sess.EndAt); ok && now.After(t) {
		s.mu.Unlock()
		return nil, errors.New("考试已结束，不能试运行")
	}
	var subStatus string
	if err := s.db.QueryRow(`SELECT status FROM submissions WHERE session_id=? AND exam_no=?`, sess.ID, examNo).Scan(&subStatus); err == nil && subStatus == "submitted" {
		s.mu.Unlock()
		return nil, errors.New("试卷已提交，不能试运行")
	}
	q := s.findQuestion(exam.Paper, questionID)
	if q == nil {
		s.mu.Unlock()
		return nil, errors.New("题目不存在")
	}
	qc := *q
	s.mu.Unlock()

	var runCode, input string
	timeout := qc.TimeLimitMS
	switch qc.Type {
	case "program":
		runCode = code
		if len(qc.TestCases) > 0 {
			input = qc.TestCases[0].Input
		}
		if testInput != "" {
			input = testInput
		}
		if strings.TrimSpace(runCode) == "" {
			return nil, errors.New("请先编写代码再运行")
		}
	case "blank":
		if strings.TrimSpace(qc.CodeTemplate) == "" {
			return nil, errors.New("该题没有可运行的代码模板")
		}
		hasBlank := blankPlaceholderRe.MatchString(qc.CodeTemplate)
		if hasBlank {
			anyFilled := false
			for _, b := range blanks {
				if strings.TrimSpace(b) != "" {
					anyFilled = true
					break
				}
			}
			if !anyFilled {
				return nil, errors.New("请先填写空格再运行")
			}
		}
		runCode = fillBlankTemplate(qc.CodeTemplate, blanks)
		input = qc.RunInput
		if testInput != "" {
			input = testInput
		}
	default:
		return nil, errors.New("该题型不支持试运行")
	}
	if len(runCode) > 100*1024 {
		return nil, errors.New("代码过长，无法运行")
	}

	python, pyErr := s.PythonPath()
	if pyErr != nil {
		python = ""
	}
	// 限制同时运行的试运行进程数量，避免多人同时点击拖慢教师机
	if s.runSem != nil {
		select {
		case s.runSem <- struct{}{}:
			defer func() { <-s.runSem }()
		case <-time.After(30 * time.Second):
			return nil, errors.New("试运行人数较多，请稍后再试")
		}
	}
	res := judge.RunPython(context.Background(), python, runCode, input, timeout)
	return &CodeRunResult{
		Status:     res.Status,
		ExitCode:   res.ExitCode,
		Stdout:     res.Stdout,
		Stderr:     res.Stderr,
		DurationMS: res.DurationMS,
		Reason:     res.Reason,
	}, nil
}
