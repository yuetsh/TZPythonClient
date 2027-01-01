package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"tzpython/internal/model"
)

// HidePaperAnswers 返回去掉正确答案与参考答案的试卷副本，避免答案下发到客户端。
func HidePaperAnswers(p *model.Paper) *model.Paper {
	if p == nil {
		return nil
	}
	out := &model.Paper{MultiplePartial: p.MultiplePartial, Questions: make([]model.Question, len(p.Questions))}
	for i, q := range p.Questions {
		nq := q
		nq.Answer = nil
		nq.Reference = ""
		nq.Images = nil
		if len(q.Blanks) > 0 {
			nq.Blanks = make([]model.BlankSpec, len(q.Blanks))
			for j, b := range q.Blanks {
				nq.Blanks[j] = model.BlankSpec{Accept: []string{}, Trim: b.Trim}
			}
		}
		out.Questions[i] = nq
	}
	out.Images = nil
	return out
}

type centerAnswerItem struct {
	ID        string            `json:"id"`
	Type      string            `json:"type"`
	Answer    json.RawMessage   `json:"answer,omitempty"`
	Blanks    []model.BlankSpec `json:"blanks,omitempty"`
	Reference string            `json:"reference,omitempty"`
}

type centerAnswersDoc struct {
	PaperID   string             `json:"paper_id"`
	Questions []centerAnswerItem `json:"questions"`
}

// fetchCenterAnswers 向数据中心获取指定试卷的正确答案（需已完成机房绑定）。
func (s *Service) fetchCenterAnswers(paperID string) (*centerAnswersDoc, error) {
	if strings.TrimSpace(paperID) == "" {
		return nil, errors.New("该试卷缺少数据中心试卷编号，无法获取答案")
	}
	s.tryCompleteRoomBinding("system")
	cfg := s.GetReportConfig()
	if strings.TrimSpace(cfg.Token) == "" {
		return nil, errors.New("请先在「数据中心上报」页完成机房绑定，再获取答案")
	}
	resp, err := s.centerRequest(http.MethodGet, "/api/papers/"+url.PathEscape(paperID)+"/answers", 30*time.Second)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode == http.StatusNotFound {
		return nil, errors.New("数据中心找不到该试卷，可能已被删除")
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, errors.New("数据中心拒绝获取答案，请检查机房绑定是否有效（可能需要重新绑定）")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("数据中心返回 %d：%s", resp.StatusCode, centerRespMessage(body))
	}
	var wrap struct {
		Code    int              `json:"code"`
		Message string           `json:"message"`
		Data    centerAnswersDoc `json:"data"`
	}
	if err := json.Unmarshal(body, &wrap); err != nil {
		return nil, errors.New("数据中心返回的答案格式无法解析，请升级数据中心程序")
	}
	if wrap.Code != 0 {
		msg := strings.TrimSpace(wrap.Message)
		if msg == "" {
			msg = "未知错误"
		}
		return nil, errors.New("获取数据中心答案失败：" + msg)
	}
	return &wrap.Data, nil
}

// centerAnswersAllowedLocked 检查是否已满足考后取答案条件：至少安排过场次且所有场次均已结束。
func (s *Service) centerAnswersAllowedLocked(examID string) (bool, error) {
	var total, active int
	now := nowStr()
	if err := s.db.QueryRow(`SELECT COUNT(*), COALESCE(SUM(CASE WHEN status<>'ended' AND end_at > ? THEN 1 ELSE 0 END),0) FROM exam_sessions WHERE exam_id=?`, now, examID).
		Scan(&total, &active); err != nil {
		return false, err
	}
	if total == 0 {
		return false, errors.New("该试卷尚未安排考试场次，暂不能获取答案")
	}
	if active > 0 {
		return false, errors.New("考试尚未全部结束，暂不能获取答案")
	}
	return true, nil
}

// FetchCenterAnswers 考后从数据中心获取正确答案并用于本地判分；返回重新判分的提交数。
func (s *Service) FetchCenterAnswers(examID, actor string) (int, error) {
	exam, err := s.loadExam(examID)
	if err != nil {
		return 0, err
	}
	if exam.Source != ExamSourceCenter {
		return 0, errors.New("只有从数据中心拉取的试卷才需要获取答案")
	}
	if ok, err := s.centerAnswersAllowedLocked(examID); !ok {
		return 0, err
	}
	doc, err := s.fetchCenterAnswers(exam.CenterPaperID)
	if err != nil {
		return 0, err
	}
	byID := map[string]centerAnswerItem{}
	for _, it := range doc.Questions {
		byID[strings.TrimSpace(it.ID)] = it
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	cur, err := s.loadExam(examID)
	if err != nil {
		return 0, err
	}
	if ok, err := s.centerAnswersAllowedLocked(examID); !ok {
		return 0, err
	}
	paper := cur.Paper
	if paper == nil {
		return 0, errors.New("试卷内容为空")
	}
	for i := range paper.Questions {
		q := &paper.Questions[i]
		it, ok := byID[q.ID]
		if !ok {
			return 0, fmt.Errorf("数据中心未返回题目 %s 的答案", q.ID)
		}
		if it.Type != "" && it.Type != q.Type {
			return 0, fmt.Errorf("题目 %s 类型与数据中心不一致", q.ID)
		}
		switch q.Type {
		case "single", "multiple", "judge":
			raw := strings.TrimSpace(string(it.Answer))
			if raw == "" || raw == "null" {
				return 0, fmt.Errorf("数据中心未返回题目 %s 的答案", q.ID)
			}
			q.Answer = append(json.RawMessage(nil), it.Answer...)
		case "blank":
			if len(it.Blanks) != len(q.Blanks) {
				return 0, fmt.Errorf("题目 %s 的填空数量与数据中心不一致", q.ID)
			}
			q.Blanks = append([]model.BlankSpec(nil), it.Blanks...)
		case "program":
			q.Reference = it.Reference
		}
	}
	if err := SanitizeAndValidatePaper(paper); err != nil {
		return 0, errors.New("数据中心返回的答案不完整：" + err.Error())
	}
	paperJSON, err := json.Marshal(paper)
	if err != nil {
		return 0, err
	}
	now := nowStr()
	if _, err := s.db.Exec(`UPDATE exams SET paper_json=?, answers_ready=1, updated_at=? WHERE id=?`, string(paperJSON), now, examID); err != nil {
		return 0, err
	}

	// 用获取到的答案重新判定已有提交的客观题得分。
	type subRow struct {
		id      int64
		rev     int
		answers string
	}
	rows, err := s.db.Query(`SELECT id, revision, answers_json FROM submissions WHERE exam_id=? AND status='submitted'`, examID)
	if err != nil {
		return 0, err
	}
	var subs []subRow
	for rows.Next() {
		var r subRow
		if rows.Scan(&r.id, &r.rev, &r.answers) == nil {
			subs = append(subs, r)
		}
	}
	rows.Close()
	var jobs []runJob
	for _, sub := range subs {
		var answers map[string]json.RawMessage
		_ = json.Unmarshal([]byte(sub.answers), &answers)
		for _, q := range paper.Questions {
			if q.Type == "program" {
				continue
			}
			sc := GradeObjective(q, answers[q.ID], paper.MultiplePartial)
			if q.Type == "blank" && blankCanRunGrade(q) && sc < q.Score-1e-6 {
				_, _ = s.db.Exec(`UPDATE submission_scores SET score=NULL, status='pending_run', source='', comment='', updated_at=? WHERE submission_id=? AND question_id=?`,
					now, sub.id, q.ID)
				jobs = append(jobs, runJob{SubmissionID: sub.id, QuestionID: q.ID, Revision: sub.rev})
				continue
			}
			_, _ = s.db.Exec(`UPDATE submission_scores SET score=?, status='auto', source='objective', comment='', updated_at=? WHERE submission_id=? AND question_id=?`,
				sc, now, sub.id, q.ID)
		}
		s.recomputeLocked(sub.id, paper)
	}
	for _, j := range jobs {
		s.enqueueRun(j)
	}
	s.Audit(actor, "exam_fetch_answers", fmt.Sprintf("%s regraded=%d", examID, len(subs)))
	return len(subs), nil
}
