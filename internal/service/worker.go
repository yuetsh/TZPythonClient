package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"tzpython/internal/judge"
	"tzpython/internal/model"
)

type runJob struct {
	SubmissionID int64
	QuestionID   string
	Revision     int
}

func (s *Service) enqueueRun(j runJob) {
	select {
	case s.runCh <- j:
	default:
		s.logf("运行队列已满，丢弃任务 sub=%d q=%s", j.SubmissionID, j.QuestionID)
	}
}

func (s *Service) runWorker() {
	defer s.wg.Done()
	for {
		select {
		case <-s.stopCh:
			return
		case job := <-s.runCh:
			s.processRun(job)
		}
	}
}

func (s *Service) processRun(job runJob) {
	s.mu.Lock()
	var rev int
	var subStatus, answersJSON, paperJSON string
	err := s.db.QueryRow(`SELECT s.revision, s.status, s.answers_json, e.paper_json
		FROM submissions s JOIN exams e ON e.id = s.exam_id WHERE s.id=?`, job.SubmissionID).
		Scan(&rev, &subStatus, &answersJSON, &paperJSON)
	if err != nil || subStatus != "submitted" || rev != job.Revision {
		s.mu.Unlock()
		return
	}
	paper, perr := model.ParsePaper(paperJSON)
	if perr != nil {
		s.mu.Unlock()
		return
	}
	q := s.findQuestion(paper, job.QuestionID)
	isProgram := q != nil && q.Type == "program"
	isBlank := q != nil && q.Type == "blank" && strings.TrimSpace(q.CodeTemplate) != ""
	if !isProgram && !isBlank {
		s.mu.Unlock()
		return
	}
	var st string
	if err := s.db.QueryRow(`SELECT status FROM submission_scores WHERE submission_id=? AND question_id=?`, job.SubmissionID, job.QuestionID).Scan(&st); err != nil || st != "pending_run" {
		s.mu.Unlock()
		return
	}
	var all map[string]json.RawMessage
	if json.Unmarshal([]byte(answersJSON), &all) != nil {
		all = map[string]json.RawMessage{}
	}
	raw := all[q.ID]
	qc := *q
	python, pyErr := s.PythonPath()
	if pyErr != nil {
		python = ""
	}
	s.mu.Unlock()

	if isProgram {
		var ans studentAnswerProgram
		_ = json.Unmarshal(raw, &ans)
		out := gradeProgramByRun(python, qc, ans.Code)
		s.finishProgramRun(job, qc, paper, out)
		return
	}

	// 代码填空题：先按文本答案计算基础分；未拿满分时运行学生填写的模板，
	// 若运行成功且输出与参考程序一致（如换了等价表达式/变量名），按满分计。
	var ans studentAnswerBlanks
	_ = json.Unmarshal(raw, &ans)
	exact := GradeObjective(qc, raw, paper.MultiplePartial)
	score, source, comment := exact, "objective", ""
	if exact < qc.Score-1e-6 && blankAllFilled(qc, ans.Blanks) {
		if refCode, ok := blankReferenceCode(qc); ok {
			code := fillBlankTemplate(qc.CodeTemplate, ans.Blanks)
			res := judge.RunPython(context.Background(), python, code, qc.RunInput, qc.TimeLimitMS)
			if res.Status == "success" {
				ref := judge.RunPython(context.Background(), python, refCode, qc.RunInput, qc.TimeLimitMS)
				if ref.Status == "success" && normalizeRunOutput(res.Stdout) == normalizeRunOutput(ref.Stdout) {
					score = round2(qc.Score)
					source = "run_ok"
					comment = "运行输出与参考答案一致"
				}
			}
		}
	}
	s.finishBlankRun(job, qc, paper, score, source, comment)
}

// programOutcome 程序题运行判分结果。
type programOutcome struct {
	RunStatus  string
	ExitCode   int
	Stdout     string
	Stderr     string
	DurationMS int
	Score      float64
	Source     string // run_ok / run_partial / run_fail
	Comment    string
}

// gradeProgramByRun 按测试用例运行并比对输出（OJ 方式）。
// 配置了 test_cases 时逐个用例运行，按通过比例给分；未配置时兼容旧试卷，仅按能否运行成功判分。
func gradeProgramByRun(python string, q model.Question, code string) programOutcome {
	if len(q.TestCases) == 0 {
		res := judge.RunPython(context.Background(), python, code, q.RunInput, q.TimeLimitMS)
		out := programOutcome{RunStatus: res.Status, ExitCode: res.ExitCode, Stdout: res.Stdout, Stderr: res.Stderr, DurationMS: res.DurationMS}
		if res.Status == "success" {
			out.Score = round2(q.Score)
			out.Source = "run_ok"
			out.Comment = "未配置测试用例，按运行是否成功判分"
		} else {
			out.Source = "run_fail"
			out.Comment = "未配置测试用例，运行未成功"
		}
		return out
	}
	total := len(q.TestCases)
	passed := 0
	totalDur := 0
	var failOut *programOutcome
	failReason := ""
	for i, tc := range q.TestCases {
		res := judge.RunPython(context.Background(), python, code, tc.Input, q.TimeLimitMS)
		totalDur += res.DurationMS
		if res.Status == "success" && normalizeRunOutput(res.Stdout) == normalizeRunOutput(tc.Output) {
			passed++
			continue
		}
		if failOut != nil {
			continue
		}
		status := res.Status
		reason := ""
		if res.Status == "success" {
			status = "wrong_answer"
			reason = fmt.Sprintf("第 %d 个测试用例输出不一致（期望 %s，实际 %s）", i+1, shortQuote(normalizeRunOutput(tc.Output)), shortQuote(normalizeRunOutput(res.Stdout)))
		} else {
			label := "运行失败"
			switch res.Status {
			case "timeout":
				label = "运行超时"
			case "error":
				label = "运行出错"
			}
			reason = fmt.Sprintf("第 %d 个测试用例%s", i+1, label)
		}
		failOut = &programOutcome{RunStatus: status, ExitCode: res.ExitCode, Stdout: res.Stdout, Stderr: res.Stderr, DurationMS: res.DurationMS}
		failReason = reason
	}
	if passed == total {
		return programOutcome{
			RunStatus:  "success",
			DurationMS: totalDur,
			Score:      round2(q.Score),
			Source:     "run_ok",
			Comment:    fmt.Sprintf("通过全部 %d 个测试用例", total),
		}
	}
	out := *failOut
	out.DurationMS = totalDur
	if passed > 0 {
		out.Score = round2(q.Score * float64(passed) / float64(total))
		out.Source = "run_partial"
		out.Comment = fmt.Sprintf("通过 %d/%d 个测试用例；%s", passed, total, failReason)
	} else {
		out.Source = "run_fail"
		out.Comment = fmt.Sprintf("通过 0/%d 个测试用例；%s", total, failReason)
	}
	return out
}

// shortQuote 将输出转成便于展示的单行字符串，过长截断。
func shortQuote(s string) string {
	q := strconv.Quote(s)
	r := []rune(q)
	if len(r) > 80 {
		return string(r[:80]) + "…"
	}
	return q
}

func (s *Service) finishProgramRun(job runJob, q model.Question, paper *model.Paper, out programOutcome) {
	s.mu.Lock()
	defer s.mu.Unlock()
	// 执行期间提交可能被终止或重置，需再次校验版本与状态
	var rev int
	var subStatus, st string
	if err := s.db.QueryRow(`SELECT s.revision, s.status FROM submissions s WHERE s.id=?`, job.SubmissionID).Scan(&rev, &subStatus); err != nil || subStatus != "submitted" || rev != job.Revision {
		return
	}
	if err := s.db.QueryRow(`SELECT status FROM submission_scores WHERE submission_id=? AND question_id=?`, job.SubmissionID, job.QuestionID).Scan(&st); err != nil || st != "pending_run" {
		return
	}
	now := nowStr()
	_, _ = s.db.Exec(`INSERT INTO program_runs(submission_id, question_id, run_status, exit_code, stdout, stderr, duration_ms, ran_at)
		VALUES(?,?,?,?,?,?,?,?)
		ON CONFLICT(submission_id, question_id) DO UPDATE SET run_status=excluded.run_status, exit_code=excluded.exit_code,
		stdout=excluded.stdout, stderr=excluded.stderr, duration_ms=excluded.duration_ms, ran_at=excluded.ran_at`,
		job.SubmissionID, job.QuestionID, out.RunStatus, out.ExitCode, out.Stdout, out.Stderr, out.DurationMS, now)

	_, _ = s.db.Exec(`UPDATE submission_scores SET status='graded', score=?, source=?, run_status=?, comment=?, ai_error='', updated_at=?
		WHERE submission_id=? AND question_id=?`, out.Score, out.Source, out.RunStatus, out.Comment, now, job.SubmissionID, job.QuestionID)
	s.recomputeLocked(job.SubmissionID, paper)
}

func (s *Service) finishBlankRun(job runJob, q model.Question, paper *model.Paper, score float64, source, comment string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var rev int
	var subStatus, st string
	if err := s.db.QueryRow(`SELECT s.revision, s.status FROM submissions s WHERE s.id=?`, job.SubmissionID).Scan(&rev, &subStatus); err != nil || subStatus != "submitted" || rev != job.Revision {
		return
	}
	if err := s.db.QueryRow(`SELECT status FROM submission_scores WHERE submission_id=? AND question_id=?`, job.SubmissionID, job.QuestionID).Scan(&st); err != nil || st != "pending_run" {
		return
	}
	_, _ = s.db.Exec(`UPDATE submission_scores SET score=?, status='auto', source=?, comment=?, run_status='', ai_error='', updated_at=?
		WHERE submission_id=? AND question_id=?`, score, source, comment, nowStr(), job.SubmissionID, job.QuestionID)
	s.recomputeLocked(job.SubmissionID, paper)
}

var _ = sql.ErrNoRows
