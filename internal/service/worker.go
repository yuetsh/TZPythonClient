package service

import (
	"context"
	"database/sql"
	"encoding/json"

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
	if q == nil || q.Type != "program" {
		s.mu.Unlock()
		return
	}
	var st string
	if err := s.db.QueryRow(`SELECT status FROM submission_scores WHERE submission_id=? AND question_id=?`, job.SubmissionID, job.QuestionID).Scan(&st); err != nil || st != "pending_run" {
		s.mu.Unlock()
		return
	}
	var ans studentAnswerProgram
	var all map[string]json.RawMessage
	if json.Unmarshal([]byte(answersJSON), &all) == nil {
		_ = json.Unmarshal(all[q.ID], &ans)
	}
	python, pyErr := s.PythonPath()
	if pyErr != nil {
		python = ""
	}
	code, input, timeout := ans.Code, q.RunInput, q.TimeLimitMS
	s.mu.Unlock()

	res := judge.RunPython(context.Background(), python, code, input, timeout)

	s.mu.Lock()
	defer s.mu.Unlock()
	// 执行期间提交可能被终止或重置，需再次校验版本与状态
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

var _ = sql.ErrNoRows
