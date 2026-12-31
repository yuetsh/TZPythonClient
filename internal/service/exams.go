package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/microcosm-cc/bluemonday"

	"tzpython/internal/auth"
	"tzpython/internal/model"
)

const graceSeconds = 30

var blankMarkerRe = regexp.MustCompile(`\{\{\s*(\d+)\s*\}\}`)

var stemPolicy = func() *bluemonday.Policy {
	p := bluemonday.NewPolicy()
	p.AllowElements("p", "br", "div", "span", "strong", "b", "em", "i", "u", "s", "sub", "sup",
		"h1", "h2", "h3", "h4", "ul", "ol", "li", "blockquote", "pre", "code", "hr",
		"table", "thead", "tbody", "tr", "th", "td")
	p.AllowAttrs("href").Matching(regexp.MustCompile(`^(https?://|/files/)`)).OnElements("a")
	p.AllowAttrs("target").Matching(regexp.MustCompile(`^_blank$`)).OnElements("a")
	p.AllowAttrs("src").Matching(regexp.MustCompile(`^/files/[a-f0-9]{32}\.(png|jpg|jpeg|gif|webp)$`)).OnElements("img")
	p.AllowAttrs("alt").OnElements("img")
	p.AllowAttrs("colspan", "rowspan").Matching(regexp.MustCompile(`^[0-9]{1,2}$`)).OnElements("td", "th")
	p.AllowStyles("font-size").Matching(regexp.MustCompile(`^(1[2-9]|[2-4][0-9]|50)px$`)).OnElements("span")
	return p
}()

func StripHTML(s string) string {
	return strings.TrimSpace(bluemonday.StrictPolicy().Sanitize(s))
}

// SanitizeAndValidatePaper 清洗题干 HTML 并校验题目结构。
func SanitizeAndValidatePaper(p *model.Paper) error {
	if p == nil {
		return errors.New("缺少试卷内容")
	}
	if len(p.Questions) == 0 {
		return errors.New("试卷至少需要 1 道题")
	}
	seen := map[string]bool{}
	for i := range p.Questions {
		q := &p.Questions[i]
		q.ID = strings.TrimSpace(q.ID)
		q.Type = strings.TrimSpace(q.Type)
		q.Stem = strings.TrimSpace(stemPolicy.Sanitize(q.Stem))
		if q.ID == "" {
			return fmt.Errorf("第 %d 题缺少题号", i+1)
		}
		if seen[q.ID] {
			return fmt.Errorf("题号重复：%s", q.ID)
		}
		seen[q.ID] = true
		if q.Score <= 0 {
			return fmt.Errorf("题目 %s 分值必须大于 0", q.ID)
		}
		if q.Stem == "" {
			return fmt.Errorf("题目 %s 题干不能为空", q.ID)
		}
		switch q.Type {
		case "single", "multiple":
			if len(q.Options) < 2 {
				return fmt.Errorf("题目 %s 至少需要 2 个选项", q.ID)
			}
			keys := map[string]bool{}
			for _, o := range q.Options {
				o.Key = strings.TrimSpace(o.Key)
				if o.Key == "" || strings.TrimSpace(o.Text) == "" {
					return fmt.Errorf("题目 %s 选项的编号和内容不能为空", q.ID)
				}
				if keys[o.Key] {
					return fmt.Errorf("题目 %s 选项编号重复：%s", q.ID, o.Key)
				}
				keys[o.Key] = true
			}
			ans := q.Choices()
			if len(ans) == 0 {
				return fmt.Errorf("题目 %s 未设置正确答案", q.ID)
			}
			if q.Type == "single" && len(ans) != 1 {
				return fmt.Errorf("单选题 %s 只能有 1 个正确答案", q.ID)
			}
			for _, a := range ans {
				if !keys[a] {
					return fmt.Errorf("题目 %s 的答案 %s 不在选项中", q.ID, a)
				}
			}
		case "judge":
			if _, err := q.BoolAnswer(); err != nil {
				return fmt.Errorf("题目 %s：%v", q.ID, err)
			}
		case "blank":
			q.CodeTemplate = strings.TrimRight(q.CodeTemplate, "\r\n")
			if strings.TrimSpace(q.CodeTemplate) == "" {
				return fmt.Errorf("代码填空题 %s 需要填写代码模板", q.ID)
			}
			if len(q.Blanks) == 0 {
				return fmt.Errorf("代码填空题 %s 至少需要 1 个空", q.ID)
			}
			marks := blankMarkerRe.FindAllStringSubmatch(q.CodeTemplate, -1)
			if len(marks) != len(q.Blanks) {
				return fmt.Errorf("代码填空题 %s 代码模板中有 %d 个空（用 {{1}}、{{2}}… 表示），但设置了 %d 个空的答案", q.ID, len(marks), len(q.Blanks))
			}
			usedMark := map[int]bool{}
			for _, m := range marks {
				n, err := strconv.Atoi(m[1])
				if err != nil || n < 1 || n > len(q.Blanks) {
					return fmt.Errorf("代码填空题 %s 代码模板中的空序号 {{%s}} 无效，应为 1 到 %d", q.ID, m[1], len(q.Blanks))
				}
				if usedMark[n] {
					return fmt.Errorf("代码填空题 %s 代码模板中的空 {{%d}} 重复", q.ID, n)
				}
				usedMark[n] = true
			}
			for j, b := range q.Blanks {
				valid := 0
				for _, a := range b.Accept {
					if strings.TrimSpace(a) != "" {
						valid++
					}
				}
				if valid == 0 {
					return fmt.Errorf("代码填空题 %s 第 %d 个空未设置可接受答案", q.ID, j+1)
				}
			}
		case "program":
			q.Language = "python"
			if q.TimeLimitMS <= 0 {
				q.TimeLimitMS = 2000
			}
			if q.TimeLimitMS < 100 {
				q.TimeLimitMS = 100
			}
			if q.TimeLimitMS > 10000 {
				q.TimeLimitMS = 10000
			}
			q.Options = nil
		default:
			return fmt.Errorf("题目 %s 类型不支持：%s", q.ID, q.Type)
		}
	}
	return nil
}

// ExamInput 保存试卷的入参。
type ExamInput struct {
	ID          string      `json:"id"`
	Title       string      `json:"title"`
	DurationMin int         `json:"duration_min"`
	RoomID      string      `json:"room_id"`
	Paper       model.Paper `json:"paper"`
}

type Exam struct {
	ID               string       `json:"id"`
	Title            string       `json:"title"`
	DurationMin      int          `json:"duration_min"`
	Paper            *model.Paper `json:"paper,omitempty"`
	Status           string       `json:"status"`
	StartAt          string       `json:"start_at"`
	EndAt            string       `json:"end_at"`
	RoomID           string       `json:"room_id"`
	RoomName         string       `json:"room_name"`
	UpdatedAt        string       `json:"updated_at"`
	RemainingSeconds int64        `json:"remaining_seconds"`
	QuestionCount    int          `json:"question_count"`
	TotalScore       float64      `json:"total_score"`
	SubmissionCount  int          `json:"submission_count"`
	SubmittedCount   int          `json:"submitted_count"`
}

func (s *Service) loadExam(id string) (*Exam, error) {
	var e Exam
	var paperJSON string
	var roomName sqlNullString
	err := s.db.QueryRow(`SELECT e.id, e.title, e.duration_min, e.paper_json, e.status, COALESCE(e.start_at,''), COALESCE(e.end_at,''), e.room_id, COALESCE(r.name,''), e.updated_at
		FROM exams e LEFT JOIN rooms r ON r.id=e.room_id WHERE e.id=?`, id).
		Scan(&e.ID, &e.Title, &e.DurationMin, &paperJSON, &e.Status, &e.StartAt, &e.EndAt, &e.RoomID, &roomName.String, &e.UpdatedAt)
	if err != nil {
		return nil, errNotFound
	}
	paper, err := model.ParsePaper(paperJSON)
	if err != nil {
		return nil, err
	}
	e.Paper = paper
	e.RoomName = roomName.String
	e.fillComputed()
	return &e, nil
}

type sqlNullString struct{ String string }

func (e *Exam) fillComputed() {
	if e.Paper != nil {
		e.QuestionCount = len(e.Paper.Questions)
		total := 0.0
		for _, q := range e.Paper.Questions {
			total += q.Score
		}
		e.TotalScore = round2(total)
	}
	now := time.Now().UTC()
	if e.Status == "running" {
		if t, ok := parseTime(e.EndAt); ok {
			base := now
			if st, ok := parseTime(e.StartAt); ok && st.After(now) {
				base = st
			}
			sec := int64(t.Sub(base).Seconds() + 0.999)
			if sec < 0 {
				sec = 0
			}
			e.RemainingSeconds = sec
		}
	}
}

// examHasStarted 判断考试是否已到开考时间（未设置开始时间视为已开始）。
func examHasStarted(e *Exam, now time.Time) bool {
	if st, ok := parseTime(e.StartAt); ok && now.Before(st) {
		return false
	}
	return true
}

func (s *Service) fillExamCounts(e *Exam) {
	_ = s.db.QueryRow(`SELECT COUNT(*), COALESCE(SUM(CASE WHEN status='submitted' THEN 1 ELSE 0 END),0) FROM submissions WHERE exam_id=?`, e.ID).
		Scan(&e.SubmissionCount, &e.SubmittedCount)
}

func (s *Service) ListExams() ([]Exam, error) {
	rows, err := s.db.Query(`SELECT id FROM exams ORDER BY updated_at DESC`)
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	out := make([]Exam, 0, len(ids))
	for _, id := range ids {
		e, err := s.loadExam(id)
		if err != nil {
			continue
		}
		e.fillComputed()
		s.fillExamCounts(e)
		out = append(out, *e)
	}
	return out, nil
}

func (s *Service) GetExam(id string) (*Exam, error) {
	e, err := s.loadExam(id)
	if err != nil {
		return nil, err
	}
	s.fillExamCounts(e)
	return e, nil
}

func (s *Service) SaveExam(in ExamInput, actor string) (*Exam, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	in.Title = strings.TrimSpace(in.Title)
	if in.Title == "" {
		return nil, errors.New("考试标题不能为空")
	}
	if in.DurationMin <= 0 || in.DurationMin > 600 {
		return nil, errors.New("考试时长应在 1–600 分钟之间")
	}
	if err := SanitizeAndValidatePaper(&in.Paper); err != nil {
		return nil, err
	}
	if in.RoomID != "" {
		var n int
		_ = s.db.QueryRow(`SELECT COUNT(*) FROM rooms WHERE id=?`, in.RoomID).Scan(&n)
		if n == 0 {
			return nil, errors.New("所选机房不存在")
		}
	}
	paperJSON, err := json.Marshal(in.Paper)
	if err != nil {
		return nil, err
	}
	now := nowStr()
	id := strings.TrimSpace(in.ID)
	if id == "" {
		id = "e_" + auth.RandomToken(6)
		if _, err := s.db.Exec(`INSERT INTO exams(id, title, duration_min, paper_json, status, room_id, updated_at) VALUES(?,?,?,?,'draft',?,?)`,
			id, in.Title, in.DurationMin, string(paperJSON), in.RoomID, now); err != nil {
			return nil, err
		}
		s.Audit(actor, "exam_create", id+" "+in.Title)
		return s.loadExam(id)
	}
	cur, err := s.loadExam(id)
	if err != nil {
		return nil, err
	}
	if cur.Status == "running" {
		return nil, errors.New("考试进行中，不能修改试卷")
	}
	if cur.Status == "ended" {
		return nil, errors.New("考试已结束，不能修改试卷")
	}
	if _, err := s.db.Exec(`UPDATE exams SET title=?, duration_min=?, paper_json=?, room_id=?, updated_at=? WHERE id=?`,
		in.Title, in.DurationMin, string(paperJSON), in.RoomID, now, id); err != nil {
		return nil, err
	}
	s.Audit(actor, "exam_update", id+" "+in.Title)
	return s.loadExam(id)
}

func (s *Service) DeleteExam(id string, actor string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur, err := s.loadExam(id)
	if err != nil {
		return err
	}
	if cur.Status == "running" {
		return errors.New("考试进行中，不能删除")
	}
	var n int
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM submissions WHERE exam_id=?`, id).Scan(&n)
	if n > 0 {
		return errors.New("该试卷已有学生作答记录，不能删除")
	}
	if _, err := s.db.Exec(`DELETE FROM exams WHERE id=?`, id); err != nil {
		return err
	}
	s.Audit(actor, "exam_delete", id)
	return nil
}

// StartExam 开考，可指定开始与结束时间；未指定时默认立即开始、时长为试卷设定时长。
func (s *Service) StartExam(id, actor string, startAt, endAt time.Time) (*Exam, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur, err := s.loadExam(id)
	if err != nil {
		return nil, err
	}
	if cur.Status == "running" {
		return nil, errors.New("该考试已在进行中")
	}
	if cur.Status == "ended" {
		return nil, errors.New("该考试已结束，不能再次开考")
	}
	var running int
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM exams WHERE status='running'`).Scan(&running)
	if running > 0 {
		return nil, errors.New("已有考试正在进行，请先结束当前考试")
	}
	if cur.Paper == nil || len(cur.Paper.Questions) == 0 {
		return nil, errors.New("试卷没有题目，无法开考")
	}
	now := time.Now().UTC()
	if startAt.IsZero() {
		startAt = now
	}
	startAt = startAt.UTC().Truncate(time.Second)
	if endAt.IsZero() {
		endAt = startAt.Add(time.Duration(cur.DurationMin) * time.Minute)
	}
	endAt = endAt.UTC().Truncate(time.Second)
	if !endAt.After(startAt) {
		return nil, errors.New("结束时间必须晚于开始时间")
	}
	startStr := fmtTime(startAt)
	endStr := fmtTime(endAt)
	if _, err := s.db.Exec(`UPDATE exams SET status='running', start_at=?, end_at=?, updated_at=? WHERE id=?`, startStr, endStr, nowStr(), id); err != nil {
		return nil, err
	}
	s.Audit(actor, "exam_start", fmt.Sprintf("%s %s ~ %s", id, startStr, endStr))
	return s.loadExam(id)
}

// EndExam 结束考试，并将未提交的非空草稿自动转为提交。
func (s *Service) EndExam(id, actor string, auto bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur, err := s.loadExam(id)
	if err != nil {
		return err
	}
	if cur.Status != "running" {
		if auto {
			return nil
		}
		return errors.New("考试未在进行中")
	}
	now := nowStr()
	if _, err := s.db.Exec(`UPDATE exams SET status='ended', end_at=?, updated_at=? WHERE id=?`, now, now, id); err != nil {
		return err
	}
	// 未提交的草稿自动提交（包括空草稿？空草稿视为未参加，不生成提交）
	type pending struct{ examNo, answers string }
	rows, err := s.db.Query(`SELECT exam_no, answers_json FROM submissions WHERE exam_id=? AND status='draft'`, id)
	if err == nil {
		var list []pending
		for rows.Next() {
			var p pending
			if rows.Scan(&p.examNo, &p.answers) == nil {
				list = append(list, p)
			}
		}
		rows.Close()
		for _, p := range list {
			var m map[string]json.RawMessage
			if json.Unmarshal([]byte(p.answers), &m) == nil && len(m) > 0 {
				_, _, _ = s.submitLocked(cur, p.examNo, m, "", "", true)
			}
		}
	}
	if auto {
		s.Audit("system", "exam_auto_end", id)
	} else {
		s.Audit(actor, "exam_end", id)
	}
	return nil
}

func (s *Service) ExtendExam(id string, minutes int, actor string) (*Exam, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if minutes <= 0 || minutes > 600 {
		return nil, errors.New("延长时间应在 1–600 分钟之间")
	}
	cur, err := s.loadExam(id)
	if err != nil {
		return nil, err
	}
	if cur.Status != "running" {
		return nil, errors.New("只有进行中的考试可以延时")
	}
	end, ok := parseTime(cur.EndAt)
	if !ok {
		return nil, errors.New("考试结束时间异常")
	}
	newEnd := fmtTime(end.Add(time.Duration(minutes) * time.Minute))
	if _, err := s.db.Exec(`UPDATE exams SET end_at=?, updated_at=? WHERE id=?`, newEnd, nowStr(), id); err != nil {
		return nil, err
	}
	s.Audit(actor, "exam_extend", fmt.Sprintf("%s +%dmin", id, minutes))
	return s.loadExam(id)
}

// currentExamLocked 返回当前考试：进行中优先，否则最近一场 ready/ended 考试。
func (s *Service) currentExamLocked() (*Exam, error) {
	var id string
	err := s.db.QueryRow(`SELECT id FROM exams WHERE status='running' ORDER BY updated_at DESC LIMIT 1`).Scan(&id)
	if err != nil {
		err = s.db.QueryRow(`SELECT id FROM exams WHERE status IN ('draft','ready','ended') ORDER BY updated_at DESC LIMIT 1`).Scan(&id)
		if err != nil {
			return nil, errNotFound
		}
	}
	return s.loadExam(id)
}

func (s *Service) CurrentExam() *Exam {
	e, err := s.currentExamLocked()
	if err != nil {
		return nil
	}
	e.fillComputed()
	s.fillExamCounts(e)
	return e
}

func (s *Service) checkExamTimeout() {
	s.mu.Lock()
	var id, endAt string
	err := s.db.QueryRow(`SELECT id, COALESCE(end_at,'') FROM exams WHERE status='running' LIMIT 1`).Scan(&id, &endAt)
	if err != nil {
		s.mu.Unlock()
		return
	}
	t, ok := parseTime(endAt)
	expired := ok && time.Now().UTC().After(t)
	if expired {
		// 先在锁内结束；EndExam 会再次加锁，因此这里手动执行等价逻辑。
		cur, lerr := s.loadExam(id)
		if lerr == nil {
			now := nowStr()
			_, _ = s.db.Exec(`UPDATE exams SET status='ended', end_at=?, updated_at=? WHERE id=?`, now, now, id)
			rows, qerr := s.db.Query(`SELECT exam_no, answers_json FROM submissions WHERE exam_id=? AND status='draft'`, id)
			type pending struct{ examNo, answers string }
			var list []pending
			if qerr == nil {
				for rows.Next() {
					var p pending
					if rows.Scan(&p.examNo, &p.answers) == nil {
						list = append(list, p)
					}
				}
				rows.Close()
			}
			for _, p := range list {
				var m map[string]json.RawMessage
				if json.Unmarshal([]byte(p.answers), &m) == nil && len(m) > 0 {
					_, _, _ = s.submitLocked(cur, p.examNo, m, "", "", true)
				}
			}
			s.Audit("system", "exam_auto_end", id)
		}
	}
	s.mu.Unlock()
}
