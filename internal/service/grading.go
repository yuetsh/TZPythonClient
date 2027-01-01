package service

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"tzpython/internal/model"
)

type studentAnswerChoice struct {
	Choice string `json:"choice"`
}
type studentAnswerChoices struct {
	Choices []string `json:"choices"`
}
type studentAnswerBool struct {
	Bool *bool `json:"bool"`
}
type studentAnswerBlanks struct {
	Blanks []string `json:"blanks"`
}
type studentAnswerProgram struct {
	Code string `json:"code"`
}

// GradeObjective 计算客观题（单选/多选/判断/填空）得分。
func GradeObjective(q model.Question, raw json.RawMessage, partial bool) float64 {
	if len(raw) == 0 {
		return 0
	}
	switch q.Type {
	case "single":
		var a studentAnswerChoice
		if json.Unmarshal(raw, &a) != nil {
			return 0
		}
		ans := q.Choices()
		if len(ans) > 0 && a.Choice == ans[0] {
			return round2(q.Score)
		}
		return 0
	case "multiple":
		var a studentAnswerChoices
		if json.Unmarshal(raw, &a) != nil {
			return 0
		}
		correct := map[string]bool{}
		for _, c := range q.Choices() {
			correct[c] = true
		}
		sel := map[string]bool{}
		for _, c := range a.Choices {
			if c != "" {
				sel[c] = true
			}
		}
		if len(sel) == 0 {
			return 0
		}
		for c := range sel {
			if !correct[c] {
				return 0 // 错选 0 分
			}
		}
		if len(sel) == len(correct) {
			return round2(q.Score)
		}
		if partial {
			return round2(q.Score * 0.5)
		}
		return 0
	case "judge":
		var a studentAnswerBool
		if json.Unmarshal(raw, &a) != nil || a.Bool == nil {
			return 0
		}
		correct, err := q.BoolAnswer()
		if err != nil {
			return 0
		}
		if *a.Bool == correct {
			return round2(q.Score)
		}
		return 0
	case "blank":
		var a studentAnswerBlanks
		if json.Unmarshal(raw, &a) != nil {
			return 0
		}
		if len(q.Blanks) == 0 {
			return 0
		}
		per := q.Score / float64(len(q.Blanks))
		got := 0.0
		for i, b := range q.Blanks {
			if i >= len(a.Blanks) {
				continue
			}
			v := a.Blanks[i]
			if b.ShouldTrim() {
				v = strings.TrimSpace(v)
			}
			for _, acc := range b.Accept {
				av := acc
				if b.ShouldTrim() {
					av = strings.TrimSpace(av)
				}
				if b.IgnoreCase {
					if strings.EqualFold(v, av) {
						got += per
						break
					}
				} else if v == av {
					got += per
					break
				}
			}
		}
		return round2(got)
	}
	return 0
}

const maxCodeBytes = 64 * 1024

// cleanAnswers 只保留试卷中存在的题号，并做基础结构校验与代码长度截断。
func cleanAnswers(p *model.Paper, answers map[string]json.RawMessage) map[string]json.RawMessage {
	out := map[string]json.RawMessage{}
	if p == nil {
		return out
	}
	qmap := map[string]model.Question{}
	for _, q := range p.Questions {
		qmap[q.ID] = q
	}
	for id, raw := range answers {
		q, ok := qmap[id]
		if !ok || len(raw) == 0 {
			continue
		}
		switch q.Type {
		case "single":
			var a studentAnswerChoice
			if json.Unmarshal(raw, &a) == nil && a.Choice != "" {
				b, _ := json.Marshal(a)
				out[id] = b
			}
		case "multiple":
			var a studentAnswerChoices
			if json.Unmarshal(raw, &a) == nil && len(a.Choices) > 0 {
				b, _ := json.Marshal(a)
				out[id] = b
			}
		case "judge":
			var a studentAnswerBool
			if json.Unmarshal(raw, &a) == nil && a.Bool != nil {
				b, _ := json.Marshal(a)
				out[id] = b
			}
		case "blank":
			var a studentAnswerBlanks
			if json.Unmarshal(raw, &a) == nil {
				b, _ := json.Marshal(a)
				out[id] = b
			}
		case "program":
			var a studentAnswerProgram
			if json.Unmarshal(raw, &a) == nil {
				if len(a.Code) > maxCodeBytes {
					cut := maxCodeBytes
					for cut > 0 && (a.Code[cut]&0xC0) == 0x80 { // 不截断 UTF-8 字符
						cut--
					}
					a.Code = a.Code[:cut]
				}
				b, _ := json.Marshal(a)
				out[id] = b
			}
		}
	}
	return out
}

func (s *Service) findQuestion(p *model.Paper, qid string) *model.Question {
	if p == nil {
		return nil
	}
	for i := range p.Questions {
		if p.Questions[i].ID == qid {
			return &p.Questions[i]
		}
	}
	return nil
}

type gradingOptions struct {
	answersReady bool
	keepPrograms bool
}

// stageScores 将整份提交的计分结果与待运行任务一起写入事务。
// 首次取答案时，程序题已按同一份试卷的用例判分，无需重复执行。
func stageScores(tx *sql.Tx, id int64, paper *model.Paper, answers map[string]json.RawMessage, opts gradingOptions) error {
	now := nowStr()
	for _, q := range paper.Questions {
		if opts.keepPrograms && q.Type == "program" {
			continue
		}
		var score any
		status, source, comment := "waiting_answers", "", ""
		maxScore := q.Score
		if q.Scoring == "void" {
			maxScore, status, source, comment = 0, "graded", "void", "本题作废，不计入试卷满分和个人总分"
		} else if q.Scoring == "full_credit" {
			score, status, source, comment = round2(q.Score), "graded", "full_credit", "全员给分，未作答也得本题满分"
		} else if q.Type == "program" {
			status = "pending_run"
		} else if opts.answersReady {
			points := GradeObjective(q, answers[q.ID], paper.MultiplePartial)
			if q.Type == "blank" && blankCanRunGrade(q) && points < q.Score-1e-6 {
				status = "pending_run"
			} else {
				score, status, source = points, "auto", "objective"
			}
		}
		_, err := tx.Exec(`INSERT INTO submission_scores(submission_id, question_id, qtype, max_score, score, status, source, comment, updated_at)
			VALUES(?,?,?,?,?,?,?,?,?)
			ON CONFLICT(submission_id,question_id) DO UPDATE SET
			max_score=excluded.max_score, score=excluded.score, status=excluded.status, source=excluded.source,
			run_status='', comment=excluded.comment, updated_at=excluded.updated_at`,
			id, q.ID, q.Type, maxScore, score, status, source, comment, now)
		if err != nil {
			return err
		}
		if q.Type == "program" {
			if _, err = tx.Exec(`DELETE FROM program_runs WHERE submission_id=? AND question_id=?`, id, q.ID); err != nil {
				return err
			}
		}
	}
	return recompute(tx, id, paper)
}

// recompute 只有所有题目都已出分才写入总分，避免把判题异常当成零分。
// 成绩（含状态）发生变化时递增 score_version 并重置待上报状态，确保改分后能再次上报。
func recompute(tx *sql.Tx, id int64, paper *model.Paper) error {
	rows, err := tx.Query(`SELECT question_id, score, status FROM submission_scores WHERE submission_id=?`, id)
	if err != nil {
		return err
	}
	defer rows.Close()
	type result struct {
		status string
		score  sql.NullFloat64
	}
	scores := make(map[string]result)
	for rows.Next() {
		var qid string
		var r result
		if err := rows.Scan(&qid, &r.score, &r.status); err != nil {
			return err
		}
		scores[qid] = r
	}
	if err := rows.Err(); err != nil {
		return err
	}
	var obj, prog float64
	var pending, waiting, failed bool
	for _, q := range paper.Questions {
		if q.Scoring == "void" {
			continue
		}
		r := scores[q.ID]
		switch r.status {
		case "pending_run":
			pending = true
		case "waiting_answers":
			waiting = true
		case "auto", "graded":
			if !r.score.Valid {
				failed = true
			} else if q.Type == "program" {
				prog += r.score.Float64
			} else {
				obj += r.score.Float64
			}
		default:
			failed = true
		}
	}
	status := "graded"
	switch {
	case failed:
		status = "judge_error"
	case waiting:
		status = "waiting_answers"
	case pending:
		status = "grading"
	}
	var total, objective, program sql.NullFloat64
	if status == "graded" {
		total = sql.NullFloat64{Float64: round2(obj + prog), Valid: true}
		objective = sql.NullFloat64{Float64: round2(obj), Valid: true}
		program = sql.NullFloat64{Float64: round2(prog), Valid: true}
	}
	var oldStatus string
	var oldTotal, oldObjective, oldProgram sql.NullFloat64
	err = tx.QueryRow(`SELECT grading_status, total_score, objective_score, program_score FROM submissions WHERE id=?`, id).
		Scan(&oldStatus, &oldTotal, &oldObjective, &oldProgram)
	if err != nil {
		return err
	}
	same := oldStatus == status && sameNullFloat(oldTotal, total) && sameNullFloat(oldObjective, objective) && sameNullFloat(oldProgram, program)
	if same {
		return nil
	}
	_, err = tx.Exec(`UPDATE submissions SET grading_status=?, total_score=?, objective_score=?, program_score=?,
		score_version=score_version+1, synced=0, sync_error='', updated_at=? WHERE id=?`,
		status, total, objective, program, nowStr(), id)
	return err
}

func sameNullFloat(a, b sql.NullFloat64) bool {
	if a.Valid != b.Valid {
		return false
	}
	if !a.Valid {
		return true
	}
	return a.Float64 == b.Float64
}

// RetryGrading 仅重试异常任务。试卷和学生答案由服务端读取，不接受指定成绩。
func (s *Service) RetryGrading(id int64, actor string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var raw string
	err = tx.QueryRow(`SELECT e.paper_json FROM submissions s JOIN exams e ON e.id=s.exam_id
		WHERE s.id=? AND s.status='submitted'`, id).Scan(&raw)
	if err == sql.ErrNoRows {
		return errNotFound
	}
	if err != nil {
		return err
	}
	paper, err := model.ParsePaper(raw)
	if err != nil {
		return err
	}
	res, err := tx.Exec(`UPDATE submission_scores SET status='pending_run', score=NULL, source='', comment='', run_status='', updated_at=?
		WHERE submission_id=? AND qtype IN ('program','blank') AND status='judge_error'`, nowStr(), id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return errors.New("没有可重试的异常题目")
	}
	if _, err = tx.Exec(`DELETE FROM program_runs WHERE submission_id=? AND question_id IN
		(SELECT question_id FROM submission_scores WHERE submission_id=? AND status='pending_run')`, id, id); err != nil {
		return err
	}
	if err = invalidateReport(tx, id); err != nil {
		return err
	}
	if err = recompute(tx, id, paper); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	s.wakeRunner()
	s.Audit(actor, "retry_grading", fmt.Sprintf("sub=%d questions=%d", id, n))
	return nil
}

func invalidateReport(tx *sql.Tx, id int64) error {
	_, err := tx.Exec(`UPDATE submissions SET revision=revision+1, synced=0, sync_error='' WHERE id=?`, id)
	return err
}
