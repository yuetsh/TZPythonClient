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

// StudentRunStatus 学生端试运行排队状态。
type StudentRunStatus struct {
	Queue    PythonRuntimeStatus `json:"queue"`
	State    string              `json:"state"` // idle / queued / running
	Position int                 `json:"position"`
}

const runQueueTimeout = 30 * time.Second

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
// 程序题运行学生当前编写的代码（使用学生提供的输入和题目配置的时限）；
// 代码填空题将填写内容代入代码模板后运行。仅限考试进行中且未提交时使用。
// input 为学生自填的测试输入（stdin）：判分用例和参考输入不传给试运行。
func (s *Service) RunStudentCode(examNo, sessionID, questionID, code string, blanks []string, testInput string) (*CodeRunResult, error) {
	examNo = strings.TrimSpace(examNo)
	questionID = strings.TrimSpace(questionID)
	if questionID == "" {
		return nil, errors.New("缺少题号")
	}
	if !s.claimStudentRun(examNo) {
		return nil, errors.New("已有试运行正在执行，请等待结果后再运行")
	}
	defer s.releaseStudentRun(examNo)
	// 先做一次便宜校验，明显无效或已交卷的请求不进入排队。
	prepared, err := s.prepareStudentRun(examNo, sessionID, questionID, code, blanks, testInput)
	if err != nil {
		return nil, err
	}
	if !s.waitForPython() {
		return nil, errors.New("服务正在关闭")
	}
	// 排队或预热期间可能已交卷或到达截止时间，获得执行名额后再校验。
	queueCtx, cancel := context.WithTimeout(context.Background(), runQueueTimeout)
	ticket, ok := s.python.acquire(queueCtx, true, examNo)
	queueErr := queueCtx.Err()
	cancel()
	if !ok {
		if errors.Is(queueErr, context.DeadlineExceeded) {
			return nil, errors.New("试运行人数较多，请稍后再试")
		}
		return nil, errors.New("试运行已取消")
	}
	defer s.python.release(ticket)
	if errors.Is(queueErr, context.DeadlineExceeded) {
		return nil, errors.New("试运行人数较多，请稍后再试")
	}
	prepared, err = s.prepareStudentRun(examNo, sessionID, questionID, code, blanks, testInput)
	if err != nil {
		return nil, err
	}

	python, pyErr := s.PythonPath()
	if pyErr != nil {
		python = ""
	}
	res := judge.RunPython(context.Background(), python, prepared.code, prepared.input, prepared.timeoutMS)
	return &CodeRunResult{
		Status:     res.Status,
		ExitCode:   res.ExitCode,
		Stdout:     res.Stdout,
		Stderr:     res.Stderr,
		DurationMS: res.DurationMS,
		Reason:     res.Reason,
	}, nil
}

type preparedStudentRun struct {
	code      string
	input     string
	timeoutMS int
}

// prepareStudentRun 校验场次、交卷状态与题目，并生成实际执行的代码。
// 排队前后各调用一次，避免排队期间考试结束或交卷后继续运行。
func (s *Service) prepareStudentRun(examNo, sessionID, questionID, code string, blanks []string, testInput string) (*preparedStudentRun, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, exam, err := s.studentWriteSession(examNo, sessionID, false)
	if err != nil {
		return nil, err
	}
	var subStatus string
	if err := s.db.QueryRow(`SELECT status FROM submissions WHERE session_id=? AND exam_no=?`, sess.ID, examNo).Scan(&subStatus); err == nil && subStatus == "submitted" {
		return nil, errors.New("试卷已提交，不能试运行")
	}
	q := s.findQuestion(exam.Paper, questionID)
	if q == nil {
		return nil, errors.New("题目不存在")
	}
	qc := *q

	var runCode, input string
	timeout := qc.TimeLimitMS
	switch qc.Type {
	case "program":
		runCode = code
		input = testInput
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
		input = testInput
	default:
		return nil, errors.New("该题型不支持试运行")
	}
	if len(runCode) > 100*1024 {
		return nil, errors.New("代码过长，无法运行")
	}
	return &preparedStudentRun{code: runCode, input: input, timeoutMS: timeout}, nil
}

func (s *Service) claimStudentRun(examNo string) bool {
	s.runStudentMu.Lock()
	defer s.runStudentMu.Unlock()
	if s.runStudents[examNo] {
		return false
	}
	s.runStudents[examNo] = true
	return true
}

func (s *Service) releaseStudentRun(examNo string) {
	s.runStudentMu.Lock()
	delete(s.runStudents, examNo)
	s.runStudentMu.Unlock()
}

// StudentRunStatus 返回当前考生的试运行状态与全局 Python 队列快照。
func (s *Service) StudentRunStatus(examNo string) StudentRunStatus {
	examNo = strings.TrimSpace(examNo)
	state, position := s.python.trialStatus(examNo)
	return StudentRunStatus{
		Queue:    s.python.status(),
		State:    state,
		Position: position,
	}
}
