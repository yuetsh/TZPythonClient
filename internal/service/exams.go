package service

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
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
	return bluemonday.StrictPolicy().Sanitize(s)
}

const ExamSourceCenter = "center"

// SanitizeAndValidatePaper 清洗题干 HTML 并校验题目结构。
func SanitizeAndValidatePaper(p *model.Paper) error {
	return sanitizeAndValidatePaper(p, true)
}

// sanitizeAndValidatePaper 清洗题干并校验题目结构；requireAnswers=false 用于数据中心拉取的
// 无答案试卷（仅校验结构，答案在考后从数据中心获取）。
func sanitizeAndValidatePaper(p *model.Paper, requireAnswers bool) error {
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
		if q.Scoring != "" && q.Scoring != "full_credit" && q.Scoring != "void" {
			return fmt.Errorf("题目 %s 的计分方式无效", q.ID)
		}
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
			if requireAnswers && len(ans) == 0 {
				return fmt.Errorf("题目 %s 未设置正确答案", q.ID)
			}
			if len(ans) > 0 {
				if q.Type == "single" && len(ans) != 1 {
					return fmt.Errorf("单选题 %s 只能有 1 个正确答案", q.ID)
				}
				for _, a := range ans {
					if !keys[a] {
						return fmt.Errorf("题目 %s 的答案 %s 不在选项中", q.ID, a)
					}
				}
			} else {
				q.Answer = nil
			}
		case "judge":
			if requireAnswers || (len(q.Answer) > 0 && strings.TrimSpace(string(q.Answer)) != "null") {
				if _, err := q.BoolAnswer(); err != nil {
					return fmt.Errorf("题目 %s：%v", q.ID, err)
				}
			} else {
				q.Answer = nil
			}
		case "blank":
			q.CodeTemplate = strings.TrimRight(q.CodeTemplate, "\r\n")
			if q.TimeLimitMS <= 0 {
				q.TimeLimitMS = 2000
			}
			if q.TimeLimitMS < 100 {
				q.TimeLimitMS = 100
			}
			if q.TimeLimitMS > 10000 {
				q.TimeLimitMS = 10000
			}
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
			if requireAnswers {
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
			} else {
				for j := range q.Blanks {
					q.Blanks[j].Accept = []string{}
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
			if len(q.TestCases) == 0 {
				return fmt.Errorf("程序题 %s 至少需要 1 个测试用例", q.ID)
			}
			if len(q.TestCases) > 20 {
				return fmt.Errorf("程序题 %s 测试用例最多 20 个", q.ID)
			}
			for i := range q.TestCases {
				if strings.TrimSpace(q.TestCases[i].Input) == "" && strings.TrimSpace(q.TestCases[i].Output) == "" {
					return fmt.Errorf("程序题 %s 第 %d 个测试用例不能为空（输入和期望输出至少填写一项）", q.ID, i+1)
				}
				if len(q.TestCases[i].Input) > 64*1024 || len(q.TestCases[i].Output) > 64*1024 {
					return fmt.Errorf("程序题 %s 第 %d 个测试用例过长（输入和期望输出各不超过 64KB）", q.ID, i+1)
				}
			}
			q.RunInput = ""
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
	ID                 string       `json:"id"`
	Title              string       `json:"title"`
	DurationMin        int          `json:"duration_min"`
	Paper              *model.Paper `json:"paper,omitempty"`
	Status             string       `json:"status"`
	StartAt            string       `json:"start_at"`
	EndAt              string       `json:"end_at"`
	RoomID             string       `json:"room_id"`
	RoomName           string       `json:"room_name"`
	UpdatedAt          string       `json:"updated_at"`
	RemainingSeconds   int64        `json:"remaining_seconds"`
	QuestionCount      int          `json:"question_count"`
	TotalScore         float64      `json:"total_score"`
	SubmissionCount    int          `json:"submission_count"`
	SubmittedCount     int          `json:"submitted_count"`
	SessionCount       int          `json:"session_count"`
	Source             string       `json:"source"`
	CenterPaperID      string       `json:"center_paper_id,omitempty"`
	CenterUpdatedAt    string       `json:"center_updated_at,omitempty"`
	CenterPaperVersion string       `json:"center_paper_version,omitempty"`
	AnswersReady       bool         `json:"answers_ready"`
	PaperVersion       string       `json:"-"`
}

func (s *Service) loadExam(id string) (*Exam, error) {
	var e Exam
	var paperJSON string
	var roomName sqlNullString
	var answersReady int
	err := s.db.QueryRow(`SELECT e.id, e.title, e.duration_min, e.paper_json, e.status, COALESCE(e.start_at,''), COALESCE(e.end_at,''), e.room_id, COALESCE(r.name,''), e.updated_at, e.source, e.center_paper_id, e.center_updated_at, e.center_paper_version, e.answers_ready
		FROM exams e LEFT JOIN rooms r ON r.id=e.room_id WHERE e.id=?`, id).
		Scan(&e.ID, &e.Title, &e.DurationMin, &paperJSON, &e.Status, &e.StartAt, &e.EndAt, &e.RoomID, &roomName.String, &e.UpdatedAt, &e.Source, &e.CenterPaperID, &e.CenterUpdatedAt, &e.CenterPaperVersion, &answersReady)
	if err != nil {
		return nil, errNotFound
	}
	e.AnswersReady = answersReady == 1
	e.PaperVersion = paperContentVersion(e.Title, e.DurationMin, paperJSON)
	paper, err := model.ParsePaper(paperJSON)
	if err != nil {
		return nil, err
	}
	e.Paper = paper
	e.RoomName = roomName.String
	s.applySessions(&e)
	e.fillComputed()
	return &e, nil
}

// applySessions 根据试卷的场次计算试卷聚合状态，并用当前场次填充起止时间。
func (s *Service) applySessions(e *Exam) {
	rows, err := s.db.Query(`SELECT status, start_at, end_at FROM exam_sessions WHERE exam_id=?`, e.ID)
	if err != nil {
		return
	}
	defer rows.Close()
	var list []sessionBrief
	for rows.Next() {
		var b sessionBrief
		if rows.Scan(&b.status, &b.startAt, &b.endAt) == nil {
			list = append(list, b)
		}
	}
	e.SessionCount = len(list)
	if len(list) == 0 {
		if e.Status == "running" || e.Status == "ended" {
			e.Status = "ready"
		}
		return
	}
	now := time.Now().UTC()
	var active, closing, scheduled, ended *sessionBrief
	for i := range list {
		it := &list[i]
		switch sessionState(it.status, it.startAt, it.endAt, now) {
		case "running":
			if active == nil || it.startAt > active.startAt {
				active = it
			}
		case "closing":
			closing = it
		case "scheduled":
			if scheduled == nil || it.startAt < scheduled.startAt {
				scheduled = it
			}
		default:
			if ended == nil || it.endAt > ended.endAt {
				ended = it
			}
		}
	}
	switch {
	case active != nil:
		e.Status = "running"
		e.StartAt, e.EndAt = active.startAt, active.endAt
	case closing != nil:
		e.Status = "closing"
		e.StartAt, e.EndAt = closing.startAt, closing.endAt
	case scheduled != nil:
		e.Status = "ready"
		e.StartAt, e.EndAt = scheduled.startAt, scheduled.endAt
	case ended != nil:
		e.Status = "ended"
		e.StartAt, e.EndAt = ended.startAt, ended.endAt
	}
}

type sessionBrief struct {
	status, startAt, endAt string
}

type sqlNullString struct{ String string }

func (e *Exam) fillComputed() {
	if e.Paper != nil {
		e.QuestionCount = len(e.Paper.Questions)
		total := 0.0
		for _, q := range e.Paper.Questions {
			if q.Scoring != "void" {
				total += q.Score
			}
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
		if e.Source == ExamSourceCenter {
			e.Paper = HidePaperAnswers(e.Paper)
		}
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
	if e.Source == ExamSourceCenter {
		e.Paper = HidePaperAnswers(e.Paper)
	}
	return e, nil
}

func (s *Service) SaveExam(in ExamInput, actor string) (*Exam, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveExamLocked(in, actor, "", "", "", "")
}

func (s *Service) saveExamLocked(in ExamInput, actor, source, centerPaperID, centerUpdatedAt, centerPaperVersion string) (*Exam, error) {
	centerUpdatedAt = strings.TrimSpace(centerUpdatedAt)
	centerPaperVersion = strings.TrimSpace(centerPaperVersion)
	if source == ExamSourceCenter && centerUpdatedAt == "" {
		return nil, errors.New("缺少试卷版本")
	}
	id := strings.TrimSpace(in.ID)
	// 从数据中心重新拉取同一份试卷时，若本机已存在则原地更新，保持试卷 ID 与场次不变。
	if id == "" && source == ExamSourceCenter && strings.TrimSpace(centerPaperID) != "" {
		var existingID string
		err := s.db.QueryRow(`SELECT id FROM exams WHERE center_paper_id=? AND center_paper_id<>'' ORDER BY updated_at DESC, id DESC LIMIT 1`, strings.TrimSpace(centerPaperID)).Scan(&existingID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		id = existingID
	}
	var cur *Exam
	var oldPaperJSON string
	if id != "" {
		var err error
		cur, err = s.loadExam(id)
		if err != nil {
			return nil, err
		}
		if cur.Source == ExamSourceCenter && source != ExamSourceCenter {
			return nil, errors.New("数据中心拉取的试卷不能修改")
		}
		if source == ExamSourceCenter {
			if strings.TrimSpace(cur.CenterPaperID) == "" || strings.TrimSpace(cur.CenterPaperID) != strings.TrimSpace(centerPaperID) {
				return nil, errors.New("数据中心拉取的试卷不能修改")
			}
			_ = s.db.QueryRow(`SELECT paper_json FROM exams WHERE id=?`, id).Scan(&oldPaperJSON)
			// 同步更新保留本机试卷的默认机房，不因中心下发内容里的 room_id 校验失败
			in.RoomID = cur.RoomID
		}
	}
	in.Title = strings.TrimSpace(in.Title)
	if in.Title == "" {
		return nil, errors.New("考试标题不能为空")
	}
	if in.DurationMin <= 0 || in.DurationMin > 600 {
		return nil, errors.New("考试时长应在 1–600 分钟之间")
	}
	if err := sanitizeAndValidatePaper(&in.Paper, source != ExamSourceCenter); err != nil {
		return nil, err
	}
	if in.RoomID != "" && !(source == ExamSourceCenter && cur != nil) {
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
	if id == "" {
		id = "e_" + auth.RandomToken(6)
		answersReady := 0
		if source != ExamSourceCenter {
			answersReady = 1
		}
		if _, err := s.db.Exec(`INSERT INTO exams(id, title, duration_min, paper_json, status, room_id, updated_at, source, center_paper_id, center_updated_at, center_paper_version, answers_ready) VALUES(?,?,?,?,'draft',?,?,?,?,?,?,?)`,
			id, in.Title, in.DurationMin, string(paperJSON), in.RoomID, now, source, centerPaperID, centerUpdatedAt, centerPaperVersion, answersReady); err != nil {
			return nil, err
		}
		s.Audit(actor, "exam_create", id+" "+in.Title)
		return s.loadExam(id)
	}
	if source == ExamSourceCenter {
		if cur.Status == "closing" {
			return nil, errors.New("正在收卷，暂不能同步试卷")
		}
		compatible := papersCompatibleForSync(cur.Paper, &in.Paper)
		if cur.Status == "running" && !compatible {
			return nil, errors.New("考试进行中且试卷结构发生变化（题目/题型/选项/填空数量不同），不能更新；考试期间只能同步题干、选项文字、分值等不改变作答结构的修正")
		}
		var subs int
		if err := s.db.QueryRow(`SELECT COUNT(*) FROM submissions WHERE exam_id=?`, id).Scan(&subs); err != nil {
			return nil, err
		}
		if subs > 0 && !compatible {
			return nil, errors.New("该试卷已有学生作答记录且试卷结构发生变化（题目/题型/选项/填空数量不同），不能更新")
		}
		tx, err := s.db.Begin()
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		if _, err := tx.Exec(`UPDATE exams SET title=?, duration_min=?, paper_json=?, center_updated_at=?, center_paper_version=?, answers_ready=0, updated_at=? WHERE id=?`,
			in.Title, in.DurationMin, string(paperJSON), centerUpdatedAt, centerPaperVersion, now, id); err != nil {
			return nil, err
		}
		if _, err := regradeExam(tx, id, &in.Paper, gradingOptions{}); err != nil {
			return nil, err
		}
		if err := tx.Commit(); err != nil {
			return nil, err
		}
		s.wakeRunner()
		s.cleanupReplacedPaperImages(id, oldPaperJSON, string(paperJSON))
		s.Audit(actor, "exam_resync", id+" "+in.Title)
		return s.loadExam(id)
	}
	if cur.Status == "running" {
		return nil, errors.New("考试进行中，不能修改试卷")
	}
	if cur.SessionCount > 0 {
		return nil, errors.New("试卷已安排场次，不能修改试卷；如需调整请先删除未使用的场次")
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
	if cur.Status == "running" || cur.Status == "closing" {
		return errors.New("考试进行中或正在收卷，不能删除")
	}
	var n int
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM submissions WHERE exam_id=?`, id).Scan(&n)
	if n > 0 {
		return errors.New("该试卷已有学生作答记录，不能删除")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM exam_session_students WHERE session_id IN (SELECT id FROM exam_sessions WHERE exam_id=?)`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM exam_sessions WHERE exam_id=?`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM exams WHERE id=?`, id); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.Audit(actor, "exam_delete", id)
	return nil
}

// StartExam 兼容旧接口：按试卷默认机房和全部启用学生创建一场立即开始的场次。
func (s *Service) StartExam(id, actor string, startAt, endAt time.Time) (*Session, error) {
	s.mu.Lock()
	exam, err := s.loadExam(id)
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	var roster []string
	rows, qerr := s.db.Query(`SELECT exam_no FROM students WHERE status='active' AND deleted_at='' AND (?='' OR room_id=?) ORDER BY exam_no`, exam.RoomID, exam.RoomID)
	if qerr == nil {
		for rows.Next() {
			var no string
			if rows.Scan(&no) == nil {
				roster = append(roster, no)
			}
		}
		rows.Close()
	}
	now := time.Now().UTC()
	if startAt.IsZero() {
		startAt = now
	}
	if endAt.IsZero() {
		endAt = startAt.Add(time.Duration(exam.DurationMin) * time.Minute)
	}
	return s.CreateExamSession(SessionInput{
		ExamID:         id,
		RoomID:         exam.RoomID,
		StartAt:        fmtTime(startAt),
		EndAt:          fmtTime(endAt),
		StudentExamNos: roster,
	}, actor)
}

// CurrentSession 返回当前最相关的场次：进行中优先，否则最近下一场，否则最近已结束。
func (s *Service) CurrentSession() *Session {
	now := nowStr()
	var id string
	if err := s.db.QueryRow(`SELECT id FROM exam_sessions WHERE status<>'ended' AND start_at<=? AND end_at>? ORDER BY start_at DESC, id DESC LIMIT 1`, now, fmtTime(time.Now().Add(-graceSeconds*time.Second))).Scan(&id); err == nil {
		if ss, err := s.loadSession(id, false); err == nil {
			return ss
		}
	}
	if err := s.db.QueryRow(`SELECT id FROM exam_sessions WHERE status<>'ended' AND start_at>? ORDER BY start_at ASC, id ASC LIMIT 1`, now).Scan(&id); err == nil {
		if ss, err := s.loadSession(id, false); err == nil {
			return ss
		}
	}
	if err := s.db.QueryRow(`SELECT id FROM exam_sessions WHERE status='ended' OR end_at<=? ORDER BY end_at DESC, id DESC LIMIT 1`, now).Scan(&id); err == nil {
		if ss, err := s.loadSession(id, false); err == nil {
			return ss
		}
	}
	return nil
}

// CurrentExam 返回当前场次对应的试卷（可能为空）。
func (s *Service) CurrentExam() *Exam {
	cur := s.CurrentSession()
	if cur == nil {
		return nil
	}
	e, err := s.loadExam(cur.ExamID)
	if err != nil {
		return nil
	}
	s.fillExamCounts(e)
	if e.Source == ExamSourceCenter {
		e.Paper = HidePaperAnswers(e.Paper)
	}
	return e
}

var uploadedURLRe = regexp.MustCompile(`/files/[a-f0-9]{32}\.(?:png|jpg|jpeg|gif|webp)`)

// cleanupReplacedPaperImages 删除试卷更新后不再被引用的旧题干图片（仍被其他试卷引用时保留）。
func (s *Service) cleanupReplacedPaperImages(examID, oldJSON, newJSON string) {
	if oldJSON == "" {
		return
	}
	keep := map[string]bool{}
	for _, u := range uploadedURLRe.FindAllString(newJSON, -1) {
		keep[u] = true
	}
	for _, u := range uploadedURLRe.FindAllString(oldJSON, -1) {
		if keep[u] {
			continue
		}
		var n int
		_ = s.db.QueryRow(`SELECT COUNT(*) FROM exams WHERE id<>? AND paper_json LIKE ?`, examID, "%"+u+"%").Scan(&n)
		if n == 0 {
			s.deleteUploadByURL(u)
		}
	}
}

// papersCompatibleForSync 判断新旧试卷是否结构兼容（题目编号、题型、选项编号、填空数量一致），
// 兼容时可在考试进行中/已有作答时原地更新，学生已保存的作答不受影响。
func papersCompatibleForSync(oldP, newP *model.Paper) bool {
	if oldP == nil || newP == nil || len(oldP.Questions) != len(newP.Questions) {
		return false
	}
	for i := range oldP.Questions {
		o, n := &oldP.Questions[i], &newP.Questions[i]
		if o.ID != n.ID || o.Type != n.Type {
			return false
		}
		switch o.Type {
		case "single", "multiple":
			if len(o.Options) != len(n.Options) {
				return false
			}
			for j := range o.Options {
				if o.Options[j].Key != n.Options[j].Key {
					return false
				}
			}
		case "blank":
			if len(o.Blanks) != len(n.Blanks) {
				return false
			}
		}
	}
	return true
}

// paperContentVersion 根据试卷内容计算版本号，用于学生端感知考试期间试卷内容的同步更新。
func paperContentVersion(title string, durationMin int, paperJSON string) string {
	h := sha256.New()
	_, _ = h.Write([]byte(title))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write([]byte(strconv.Itoa(durationMin)))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write([]byte(paperJSON))
	return hex.EncodeToString(h.Sum(nil))[:16]
}
