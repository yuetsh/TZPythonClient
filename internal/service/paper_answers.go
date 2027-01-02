package service

import (
	"database/sql"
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
		nq.TestCases = nil
		nq.RunInput = ""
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
	TestCases []model.TestCase  `json:"test_cases,omitempty"`
	RunInput  string            `json:"run_input,omitempty"`
	Scoring   string            `json:"scoring,omitempty"`
	ID        string            `json:"id"`
	Type      string            `json:"type"`
	Answer    json.RawMessage   `json:"answer,omitempty"`
	Blanks    []model.BlankSpec `json:"blanks,omitempty"`
	Reference string            `json:"reference,omitempty"`
}

type centerAnswersDoc struct {
	UpdatedAt string             `json:"updated_at"`
	PaperID   string             `json:"paper_id"`
	Version   string             `json:"version"`
	Questions []centerAnswerItem `json:"questions"`
}

// fetchCenterAnswers 向数据中心获取指定试卷的正确答案（需已完成机房绑定）。
func (s *Service) fetchCenterAnswers(paperID, version, updatedAt string) (*centerAnswersDoc, error) {
	if strings.TrimSpace(paperID) == "" {
		return nil, errors.New("该试卷缺少数据中心试卷编号，无法获取答案")
	}
	s.tryCompleteRoomBinding("system")
	cfg := s.GetReportConfig()
	if strings.TrimSpace(cfg.Token) == "" {
		return nil, errors.New("请先在「数据中心上报」页完成机房绑定，再获取答案")
	}
	query := url.Values{"version": {version}, "updated_at": {updatedAt}}
	resp, err := s.centerRequest(http.MethodGet, "/api/papers/"+url.PathEscape(paperID)+"/answers?"+query.Encode(), 30*time.Second)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, maxPaperImportSize))
	if resp.StatusCode == http.StatusNotFound {
		return nil, errors.New("数据中心找不到该试卷，可能已被删除")
	}
	if resp.StatusCode == http.StatusForbidden {
		return nil, fmt.Errorf("数据中心拒绝获取答案：%s", centerRespMessage(body))
	}
	if resp.StatusCode == http.StatusUnauthorized {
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
	if err := s.db.QueryRow(`SELECT COUNT(*), COALESCE(SUM(CASE WHEN status<>'ended' THEN 1 ELSE 0 END),0) FROM exam_sessions WHERE exam_id=?`, examID).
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
	if exam.CenterPaperVersion == "" || exam.CenterUpdatedAt == "" {
		return 0, errors.New("场次缺少原卷版本，请联系考务组核对，禁止套用新版答案")
	}
	doc, err := s.fetchCenterAnswers(exam.CenterPaperID, exam.CenterPaperVersion, exam.CenterUpdatedAt)
	if err != nil {
		return 0, err
	}
	if doc.PaperID != exam.CenterPaperID {
		return 0, errors.New("数据中心返回的试卷编号不匹配")
	}
	if doc.UpdatedAt == "" || doc.UpdatedAt != exam.CenterUpdatedAt {
		return 0, errors.New("场次原卷与答案更新时间不一致，请联系考务组核对")
	}
	if doc.Version != exam.CenterPaperVersion {
		return 0, errors.New("数据中心返回的答案版本与场次原卷不一致，已停止判分")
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
	if cur.PaperVersion != exam.PaperVersion || cur.CenterUpdatedAt != exam.CenterUpdatedAt || cur.CenterPaperVersion != exam.CenterPaperVersion {
		return 0, errors.New("获取答案期间试卷已更新，请重试")
	}
	paper := cur.Paper
	if paper == nil {
		return 0, errors.New("试卷内容为空")
	}
	if len(doc.Questions) != len(paper.Questions) {
		return 0, errors.New("数据中心答案与本地试卷的题目数量不一致，请先核对试卷")
	}
	for i := range paper.Questions {
		q := &paper.Questions[i]
		it, ok := byID[q.ID]
		if !ok {
			return 0, fmt.Errorf("数据中心未返回题目 %s 的答案", q.ID)
		}
		if it.Scoring != q.Scoring {
			return 0, fmt.Errorf("题目 %s 的计分方式与数据中心不一致，请核对场次原卷", q.ID)
		}
		if it.Type != q.Type {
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
			q.RunInput = it.RunInput
			q.Blanks = append([]model.BlankSpec(nil), it.Blanks...)
		case "program":
			q.Reference = it.Reference
			q.TestCases = it.TestCases
		}
	}
	if err := SanitizeAndValidatePaper(paper); err != nil {
		return 0, errors.New("数据中心返回的答案不完整：" + err.Error())
	}
	paperJSON, err := json.Marshal(paper)
	if err != nil {
		return 0, err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`UPDATE exams SET paper_json=?, answers_ready=1, updated_at=? WHERE id=?`, string(paperJSON), nowStr(), examID); err != nil {
		return 0, err
	}
	n, err := regradeExam(tx, examID, paper, gradingOptions{answersReady: true})
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	s.wakeRunner()
	s.Audit(actor, "exam_fetch_answers", fmt.Sprintf("%s regraded=%d", examID, n))
	return n, nil
}

// regradeExam 在试卷变动的同一事务中更新成绩，旧版任务和上报回执不能覆盖新版本。
func regradeExam(tx *sql.Tx, examID string, paper *model.Paper, opts gradingOptions) (int, error) {
	rows, err := tx.Query(`SELECT id, answers_json FROM submissions WHERE exam_id=? AND status='submitted'`, examID)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	type submission struct {
		id      int64
		answers string
	}
	var subs []submission
	for rows.Next() {
		var sub submission
		if err := rows.Scan(&sub.id, &sub.answers); err != nil {
			return 0, err
		}
		subs = append(subs, sub)
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	for _, sub := range subs {
		var answers map[string]json.RawMessage
		if err := json.Unmarshal([]byte(sub.answers), &answers); err != nil {
			return 0, err
		}
		if err := invalidateReport(tx, sub.id); err != nil {
			return 0, err
		}
		if err := stageScores(tx, sub.id, paper, answers, opts); err != nil {
			return 0, err
		}
	}
	return len(subs), nil
}
