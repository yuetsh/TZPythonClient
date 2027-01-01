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

// recomputeLocked 根据每题判分记录重新汇总总分与阅卷状态。调用方需持有 s.mu。
func (s *Service) recomputeLocked(subID int64, paper *model.Paper) string {
	type scRow struct {
		qtype  string
		score  sql.NullFloat64
		status string
	}
	rows, err := s.db.Query(`SELECT question_id, qtype, score, status FROM submission_scores WHERE submission_id=?`, subID)
	m := map[string]scRow{}
	if err == nil {
		for rows.Next() {
			var qid string
			var r scRow
			if rows.Scan(&qid, &r.qtype, &r.score, &r.status) == nil {
				m[qid] = r
			}
		}
		rows.Close()
	}
	var obj, prog, total float64
	hasPendingRun, hasAIPending, hasUnfinalized := false, false, false
	for _, q := range paper.Questions {
		r, ok := m[q.ID]
		if !ok {
			hasUnfinalized = true
			continue
		}
		final := false
		if q.Type == "program" {
			final = r.status == "graded" || r.status == "run_fail"
		} else {
			final = r.status == "auto"
		}
		if final && r.score.Valid {
			total += r.score.Float64
			if q.Type == "program" {
				prog += r.score.Float64
			} else {
				obj += r.score.Float64
			}
		}
		if q.Type == "program" {
			switch r.status {
			case "graded", "run_fail":
				// 已出最终分
			case "pending_run":
				hasPendingRun = true
				hasUnfinalized = true
			case "ai_pending":
				hasAIPending = true
				hasUnfinalized = true
			default: // pending_grade / ai_suggested
				hasUnfinalized = true
			}
		} else if r.status == "pending_run" {
			// 代码填空题运行判分中
			hasPendingRun = true
			hasUnfinalized = true
		} else if r.status != "auto" {
			hasUnfinalized = true
		}
	}
	gs := "graded"
	if hasPendingRun || hasAIPending {
		gs = "grading"
	} else if hasUnfinalized {
		gs = "pending_grade"
	}
	_, _ = s.db.Exec(`UPDATE submissions SET grading_status=?, total_score=?, objective_score=?, program_score=?, updated_at=? WHERE id=?`,
		gs, round2(total), round2(obj), round2(prog), nowStr(), subID)
	return gs
}

type GradeInput struct {
	QuestionID string  `json:"question_id"`
	Score      float64 `json:"score"`
	Comment    string  `json:"comment"`
}

func (s *Service) loadSubmissionPaperLocked(subID int64) (examID, examNo string, paper *model.Paper, err error) {
	var paperJSON string
	err = s.db.QueryRow(`SELECT s.exam_id, s.exam_no, e.paper_json FROM submissions s JOIN exams e ON e.id=s.exam_id WHERE s.id=?`, subID).
		Scan(&examID, &examNo, &paperJSON)
	if err != nil {
		return "", "", nil, errNotFound
	}
	paper, err = model.ParsePaper(paperJSON)
	if err != nil {
		return "", "", nil, err
	}
	return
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

// ManualGrade 教师人工评分。
func (s *Service) ManualGrade(subID int64, in GradeInput, actor string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var status string
	if err := s.db.QueryRow(`SELECT status FROM submissions WHERE id=?`, subID).Scan(&status); err != nil {
		return errNotFound
	}
	_, _, paper, err := s.loadSubmissionPaperLocked(subID)
	if err != nil {
		return err
	}
	q := s.findQuestion(paper, in.QuestionID)
	if q == nil {
		return errors.New("题目不存在")
	}
	if in.Score < 0 || in.Score > q.Score {
		return fmt.Errorf("分数必须在 0 到 %g 之间", q.Score)
	}
	res, err := s.db.Exec(`UPDATE submission_scores SET score=?, status='graded', source='human', comment=?, ai_error='', updated_at=?
		WHERE submission_id=? AND question_id=?`, round2(in.Score), strings.TrimSpace(in.Comment), nowStr(), subID, in.QuestionID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errors.New("该题尚未生成判分记录")
	}
	s.recomputeLocked(subID, paper)
	s.Audit(actor, "manual_grade", fmt.Sprintf("sub=%d q=%s score=%g", subID, in.QuestionID, in.Score))
	return nil
}

// AdoptAI 教师采纳 AI 评分建议。
func (s *Service) AdoptAI(subID int64, questionID, actor string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, _, paper, err := s.loadSubmissionPaperLocked(subID)
	if err != nil {
		return err
	}
	res, err := s.db.Exec(`UPDATE submission_scores SET status='graded', updated_at=? WHERE submission_id=? AND question_id=? AND status='ai_suggested'`,
		nowStr(), subID, questionID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errors.New("没有待确认的 AI 评分")
	}
	s.recomputeLocked(subID, paper)
	s.Audit(actor, "adopt_ai", fmt.Sprintf("sub=%d q=%s", subID, questionID))
	return nil
}
