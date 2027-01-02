package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"tzpython/internal/judge"
	"tzpython/internal/model"
)

type runJob struct {
	SubmissionID int64
	QuestionID   string
	Revision     int
	Generation   uint64
}

// 待判题目保存在数据库，通道只负责唤醒，不因集中交卷而丢任务。
func (s *Service) wakeRunner() {
	for i := 0; i < s.python.capacity(); i++ {
		select {
		case s.runWake <- struct{}{}:
		default:
			return
		}
	}
}

func (s *Service) pendingRuns(limit int) ([]runJob, error) {
	rows, err := s.db.Query(`SELECT s.id, s.revision, sc.question_id FROM submission_scores sc
		JOIN submissions s ON s.id=sc.submission_id
		WHERE sc.status='pending_run' AND s.status='submitted' ORDER BY sc.submission_id, sc.question_id LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var jobs []runJob
	for rows.Next() {
		var j runJob
		if err := rows.Scan(&j.SubmissionID, &j.Revision, &j.QuestionID); err != nil {
			return nil, err
		}
		jobs = append(jobs, j)
	}
	return jobs, rows.Err()
}

func jobKey(j runJob) string {
	return fmt.Sprintf("%d:%s:%d:%d", j.SubmissionID, j.QuestionID, j.Revision, j.Generation)
}

// claimNextJob 从数据库持久化队列认领一个当前没有其他 Worker 在处理的任务。
// 同一任务仅由本进程内的 claim 表去重，重启后数据库中的 pending_run 任务会自动恢复。
func (s *Service) claimNextJob() (runJob, bool) {
	s.claimMu.Lock()
	defer s.claimMu.Unlock()
	// 代次必须在查询前读取：若期间发生清空，旧任务会被代次校验丢弃，而不是误认成新数据。
	generation := s.dataGen.Load()
	now := time.Now()
	for key, until := range s.runBackoff {
		if !now.Before(until) {
			delete(s.runBackoff, key)
		}
	}
	// 最多跳过正在处理和退避的任务，避免每认领一题都扫描整个队列。
	jobs, err := s.pendingRuns(len(s.runClaims) + len(s.runBackoff) + 1)
	if err != nil {
		s.logf("读取待判任务失败: %v", err)
		return runJob{}, false
	}
	for _, job := range jobs {
		job.Generation = generation
		key := jobKey(job)
		if s.runClaims[key] {
			continue
		}
		if _, ok := s.runBackoff[key]; ok {
			continue
		}
		s.runClaims[key] = true
		return job, true
	}
	return runJob{}, false
}

func (s *Service) releaseJob(job runJob, retry bool) {
	key := jobKey(job)
	s.claimMu.Lock()
	delete(s.runClaims, key)
	if retry {
		s.runBackoff[key] = time.Now().Add(2 * time.Second)
	} else {
		delete(s.runBackoff, key)
	}
	s.claimMu.Unlock()
}

func (s *Service) runWorker() {
	defer s.wg.Done()
	if !s.waitForPython() {
		return
	}
	for {
		select {
		case <-s.stopCh:
			return
		default:
		}
		if job, ok := s.claimNextJob(); ok {
			finished := s.processRun(job)
			// 任务若仍为 pending_run（例如保存失败），短暂退避后自动重试
			s.releaseJob(job, !finished)
			continue
		}
		select {
		case <-s.stopCh:
			return
		case <-s.runWake:
		case <-time.After(2 * time.Second):
		}
	}
}

func (s *Service) processRun(job runJob) bool {
	s.mu.Lock()
	if job.Generation != s.dataGen.Load() {
		s.mu.Unlock()
		return true
	}
	var rev int
	var subStatus, answersJSON, paperJSON string
	err := s.db.QueryRow(`SELECT s.revision, s.status, s.answers_json, e.paper_json
		FROM submissions s JOIN exams e ON e.id = s.exam_id WHERE s.id=?`, job.SubmissionID).
		Scan(&rev, &subStatus, &answersJSON, &paperJSON)
	if err != nil || subStatus != "submitted" || rev != job.Revision {
		s.mu.Unlock()
		return err == nil
	}
	paper, perr := model.ParsePaper(paperJSON)
	if perr != nil {
		s.mu.Unlock()
		return false
	}
	q := s.findQuestion(paper, job.QuestionID)
	isProgram := q != nil && q.Type == "program"
	isBlank := q != nil && q.Type == "blank" && strings.TrimSpace(q.CodeTemplate) != ""
	if !isProgram && !isBlank {
		s.mu.Unlock()
		return false
	}
	var st string
	if err := s.db.QueryRow(`SELECT status FROM submission_scores WHERE submission_id=? AND question_id=?`, job.SubmissionID, job.QuestionID).Scan(&st); err != nil || st != "pending_run" {
		s.mu.Unlock()
		return err == nil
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
		out := s.gradeProgramByRun(python, qc, ans.Code)
		return s.finishRun(job, paper, true, out) == nil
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
			res := s.runGradingPython(python, code, qc.RunInput, qc.TimeLimitMS)
			if res.SystemError {
				return s.finishRun(job, paper, false, judgeError(res.Stderr)) == nil
			}
			if res.Status == "success" {
				ref := s.runGradingPython(python, refCode, qc.RunInput, qc.TimeLimitMS)
				if ref.Status != "success" {
					return s.finishRun(job, paper, false, judgeError("参考程序运行失败，请检查试卷与运行环境")) == nil
				}
				if normalizeRunOutput(res.Stdout) == normalizeRunOutput(ref.Stdout) {
					score = round2(qc.Score)
					source = "run_ok"
					comment = "运行输出与参考答案一致"
				}
			}
		}
	}
	return s.finishRun(job, paper, false, programOutcome{Score: score, Source: source, Comment: comment}) == nil
}

// programOutcome 程序题和代码填空题的运行判分结果。
type programOutcome struct {
	RunStatus   string
	ExitCode    int
	Stdout      string
	Stderr      string
	DurationMS  int
	Score       float64
	Source      string
	SystemError bool
	Comment     string
}

func judgeError(message string) programOutcome {
	return programOutcome{RunStatus: "error", ExitCode: -1, SystemError: true, Comment: message}
}

// runGradingPython 正式判题执行：优先获得 Python 名额。
func (s *Service) runGradingPython(python, code, input string, timeoutMS int) judge.RunResult {
	ticket, ok := s.python.acquire(context.Background(), false, "")
	if !ok {
		return judge.RunResult{SystemError: true, Status: "error", ExitCode: -1, Stderr: "判题已取消", Reason: "判题已取消"}
	}
	defer s.python.release(ticket)
	return judge.RunPython(context.Background(), python, code, input, timeoutMS)
}

// gradeProgramByRun 按测试用例运行并比对输出（OJ 方式），按通过用例比例给分。
func (s *Service) gradeProgramByRun(python string, q model.Question, code string) programOutcome {
	if len(q.TestCases) == 0 {
		return judgeError("题目未配置测试用例，请联系考务组核对试卷")
	}
	total := len(q.TestCases)
	passed := 0
	totalDur := 0
	var failOut *programOutcome
	failReason := ""
	for i, tc := range q.TestCases {
		res := s.runGradingPython(python, code, tc.Input, q.TimeLimitMS)
		totalDur += res.DurationMS
		if res.SystemError {
			return judgeError(res.Stderr)
		}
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

// 判分期间可能重新拉取了答案，只有仍然匹配的任务才允许更新成绩。
func (s *Service) finishRun(job runJob, paper *model.Paper, program bool, out programOutcome) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	// 判题期间执行过“清空全部数据”：即使记录 ID/revision 被新数据复用，也不能写回旧结果。
	if job.Generation != s.dataGen.Load() {
		return nil
	}
	if err := s.saveRun(job, paper, program, out); err != nil {
		s.logf("保存判题结果失败 sub=%d q=%s: %v", job.SubmissionID, job.QuestionID, err)
		return err
	}
	return nil
}

func (s *Service) saveRun(job runJob, paper *model.Paper, program bool, out programOutcome) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	status := "auto"
	if program {
		status = "graded"
	}
	var score any = out.Score
	if out.SystemError {
		status, score = "judge_error", nil
	}
	now := nowStr()
	res, err := tx.Exec(`UPDATE submission_scores SET score=?, status=?, source=?, run_status=?, comment=?, updated_at=?
		WHERE submission_id=? AND question_id=? AND status='pending_run'
		AND EXISTS(SELECT 1 FROM submissions WHERE id=? AND status='submitted' AND revision=?)`,
		score, status, out.Source, out.RunStatus, out.Comment, now, job.SubmissionID, job.QuestionID, job.SubmissionID, job.Revision)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return err
	}
	if program {
		if _, err := tx.Exec(`INSERT OR REPLACE INTO program_runs(submission_id, question_id, run_status, exit_code, stdout, stderr, duration_ms, ran_at)
			VALUES(?,?,?,?,?,?,?,?)`, job.SubmissionID, job.QuestionID, out.RunStatus, out.ExitCode, out.Stdout, out.Stderr, out.DurationMS, now); err != nil {
			return err
		}
	}
	if err := recompute(tx, job.SubmissionID, paper); err != nil {
		return err
	}
	return tx.Commit()
}
