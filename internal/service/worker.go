package service

import (
	"context"
	"database/sql"
	"encoding/json"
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
		res := judge.RunPython(context.Background(), python, ans.Code, qc.RunInput, qc.TimeLimitMS)
		s.finishProgramRun(job, qc, paper, res)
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

func (s *Service) finishProgramRun(job runJob, q model.Question, paper *model.Paper, res judge.RunResult) {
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
		job.SubmissionID, job.QuestionID, res.Status, res.ExitCode, res.Stdout, res.Stderr, res.DurationMS, now)

	if res.Status == "success" {
		_, _ = s.db.Exec(`UPDATE submission_scores SET status='graded', score=?, source='run_ok', run_status='success', comment='', ai_error='', updated_at=?
			WHERE submission_id=? AND question_id=?`, q.Score, now, job.SubmissionID, job.QuestionID)
		s.recomputeLocked(job.SubmissionID, paper)
	} else {
		_, _ = s.db.Exec(`UPDATE submission_scores SET status='graded', score=0, source='run_fail', run_status=?, comment='', ai_error='', updated_at=?
			WHERE submission_id=? AND question_id=?`, res.Status, now, job.SubmissionID, job.QuestionID)
		s.recomputeLocked(job.SubmissionID, paper)
	}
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
