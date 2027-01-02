package service

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"tzpython/internal/auth"
	"tzpython/internal/model"
)

type StudentQuestion struct {
	Scoring      string         `json:"scoring,omitempty"`
	ID           string         `json:"id"`
	Type         string         `json:"type"`
	Stem         string         `json:"stem"`
	Score        float64        `json:"score"`
	Options      []model.Option `json:"options,omitempty"`
	BlankCount   int            `json:"blank_count,omitempty"`
	CodeTemplate string         `json:"code_template,omitempty"`
	StarterCode  string         `json:"starter_code,omitempty"`
	Language     string         `json:"language,omitempty"`
	TimeLimitMS  int            `json:"time_limit_ms,omitempty"`
}

type StudentExam struct {
	RemainingMS      int64                      `json:"remaining_ms"`
	DraftSeq         int64                      `json:"draft_seq"`
	Status           string                     `json:"status"` // no_exam / ready / running / closing / ended
	ExamID           string                     `json:"exam_id,omitempty"`
	SessionID        string                     `json:"session_id,omitempty"`
	SessionName      string                     `json:"session_name,omitempty"`
	Title            string                     `json:"title,omitempty"`
	DurationMin      int                        `json:"duration_min,omitempty"`
	StartAt          string                     `json:"start_at,omitempty"`
	EndAt            string                     `json:"end_at,omitempty"`
	RemainingSeconds int64                      `json:"remaining_seconds"`
	ServerTime       string                     `json:"server_time"`
	Submitted        bool                       `json:"submitted"`
	Revision         int                        `json:"revision"`
	SubmittedAt      string                     `json:"submitted_at,omitempty"`
	Answers          map[string]json.RawMessage `json:"answers,omitempty"`
	Questions        []StudentQuestion          `json:"questions,omitempty"`
	StudentName      string                     `json:"student_name,omitempty"`
	ExamNo           string                     `json:"exam_no,omitempty"`
	PaperVersion     string                     `json:"paper_version,omitempty"`
}

// 登录页只提供班级和姓名。同班同名只显示一次，由学生自己输入准考证号区分。
type StudentLoginOption struct {
	ClassName string `json:"class_name"`
	Name      string `json:"name"`
}

func (s *Service) StudentLoginOptions() ([]StudentLoginOption, error) {
	// 优先列出进行中的场次，否则取下一开考时间的场次。无场次时不公开全校名单。
	now := nowStr()
	rows, err := s.db.Query(`WITH upcoming AS (
		SELECT id, start_at FROM exam_sessions WHERE status<>'ended' AND end_at>?
	)
	SELECT DISTINCT COALESCE(c.name,''), st.name FROM upcoming e
	JOIN exam_session_students ss ON ss.session_id=e.id
	JOIN students st ON st.exam_no=ss.exam_no
	LEFT JOIN classes c ON c.id=st.class_id
	WHERE st.status='active' AND st.deleted_at=''
		AND (e.start_at<=? OR e.start_at=(SELECT MIN(start_at) FROM upcoming))
	ORDER BY 1, 2`, now, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []StudentLoginOption{}
	for rows.Next() {
		var opt StudentLoginOption
		if err := rows.Scan(&opt.ClassName, &opt.Name); err != nil {
			return nil, err
		}
		out = append(out, opt)
	}
	return out, rows.Err()
}

// StudentLogin 校验姓名与准考证号，同账号新登录替换旧会话。
func (s *Service) StudentLogin(examNo, name, ip string) (token, studentName string, err error) {
	examNo = strings.TrimSpace(examNo)
	name = strings.TrimSpace(name)
	if examNo == "" || name == "" {
		return "", "", errors.New("请选择姓名并输入准考证号")
	}
	s.loginMu.Lock()
	defer s.loginMu.Unlock()
	uKey := "su:" + examNo
	iKey := "si:" + ip
	if s.isLocked(uKey) || s.isLocked(iKey) {
		return "", "", errors.New("登录尝试次数过多，请 5 分钟后再试")
	}
	st, _, gerr := s.getStudent(examNo)
	if gerr != nil || st.Status != "active" || strings.TrimSpace(st.Name) != name {
		s.recordFail(uKey)
		s.recordFail(iKey)
		return "", "", errors.New("姓名或准考证号错误")
	}
	s.clearFails(uKey)
	s.clearFails(iKey)
	token, err = s.CreateSession("student", examNo, "", 8*time.Hour)
	if err != nil {
		return "", "", err
	}
	return token, st.Name, nil
}

func studentQuestions(p *model.Paper) []StudentQuestion {
	out := make([]StudentQuestion, 0, len(p.Questions))
	for _, q := range p.Questions {
		sq := StudentQuestion{
			ID:    q.ID,
			Type:  q.Type,
			Stem:  q.Stem,
			Score: q.Score, Scoring: q.Scoring,
		}
		switch q.Type {
		case "single", "multiple":
			sq.Options = q.Options
		case "blank":
			sq.BlankCount = len(q.Blanks)
			sq.CodeTemplate = q.CodeTemplate
		case "program":
			sq.StarterCode = q.StarterCode
			sq.Language = "python"
			sq.TimeLimitMS = q.TimeLimitMS
		}
		out = append(out, sq)
	}
	return out
}

func (s *Service) StudentGetExam(examNo string) (*StudentExam, error) {
	st, _, err := s.getStudent(examNo)
	if err != nil {
		return nil, err
	}
	res := &StudentExam{
		Status:      "no_exam",
		ServerTime:  nowStr(),
		StudentName: st.Name,
		ExamNo:      st.ExamNo,
		Answers:     map[string]json.RawMessage{},
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ex, state, rerr := s.resolveStudentExam(examNo, time.Now().UTC())
	if rerr != nil || sess == nil || ex == nil {
		return res, nil
	}
	ex.fillComputed()
	res.ExamID = ex.ID
	res.SessionID = sess.ID
	res.SessionName = sess.Name
	res.Title = ex.Title
	res.DurationMin = ex.DurationMin
	res.PaperVersion = ex.PaperVersion
	res.StartAt = sess.StartAt
	res.EndAt = sess.EndAt

	var subID int64
	var subStatus, answersJSON, submittedAt string
	var rev int
	serr := s.db.QueryRow(`SELECT id, status, answers_json, revision, COALESCE(submitted_at,''), draft_seq FROM submissions WHERE session_id=? AND exam_no=?`, sess.ID, examNo).
		Scan(&subID, &subStatus, &answersJSON, &rev, &submittedAt, &res.DraftSeq)
	if serr == nil {
		res.Submitted = subStatus == "submitted"
		res.Revision = rev
		res.SubmittedAt = submittedAt
		var m map[string]json.RawMessage
		if json.Unmarshal([]byte(answersJSON), &m) == nil && m != nil {
			res.Answers = m
		}
	}

	switch state {
	case "running":
		res.Status = "running"
		res.RemainingSeconds = sess.RemainingSeconds
		res.RemainingMS = remainingMS(sess.EndAt)
		res.Questions = studentQuestions(ex.Paper)
	case "closing", "ended":
		res.Status = state
	default:
		res.Status = "ready"
	}
	return res, nil
}

// StudentSaveDraft 保存草稿（整卷覆盖）。已提交后不允许再修改答案。
func (s *Service) StudentSaveDraft(examNo, sessionID string, answers map[string]json.RawMessage) error {
	return s.SaveDraftSequence(examNo, sessionID, answers, 0)
}

func (s *Service) SaveDraftSequence(examNo, sessionID string, answers map[string]json.RawMessage, seq int64) error {
	if seq < 0 || seq > 9007199254740991 {
		return errors.New("草稿序号无效")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ex, err := s.studentWriteSession(examNo, sessionID, false)
	if err != nil {
		return err
	}
	cleaned := cleanAnswers(ex.Paper, answers)
	b, _ := json.Marshal(cleaned)
	nowS := nowStr()
	var id int64
	var curStatus string
	var prev int64
	err = s.db.QueryRow(`SELECT id, status, draft_seq FROM submissions WHERE session_id=? AND exam_no=?`, sess.ID, examNo).Scan(&id, &curStatus, &prev)
	if err == sql.ErrNoRows {
		_, err = s.db.Exec(`INSERT INTO submissions(session_id, exam_id, exam_no, answers_json, status, grading_status, revision, client_uuid, started_at, created_at, updated_at,draft_seq)
			VALUES(?,?,?,?,'draft','none',0,'',?,?,?,?)`, sess.ID, ex.ID, examNo, string(b), nowS, nowS, nowS, seq)
		return err
	}
	if err != nil {
		return err
	}
	if curStatus == "submitted" {
		return errors.New("试卷已提交，不能修改答案")
	}
	if prev > 0 && seq <= prev {
		return errors.New("草稿已更新，请刷新页面核对")
	}
	_, err = s.db.Exec(`UPDATE submissions SET answers_json=?, updated_at=?,draft_seq=? WHERE id=?`, string(b), nowS, seq, id)
	return err
}

// StudentSubmit 最终提交，仅允许提交一次。answers 为 nil 时使用已保存草稿。
func (s *Service) StudentSubmit(examNo, sessionID string, answers map[string]json.RawMessage, ip, ua string) (revision int, submittedAt string, err error) {
	return s.studentSubmit(examNo, sessionID, answers, ip, ua, false)
}

// ConfirmClosingDraft 只在教师机确认进入收卷期后提交，避免最后时刻延时导致提前锁卷。
func (s *Service) ConfirmClosingDraft(examNo, sessionID, ip, ua string) (int, string, error) {
	return s.studentSubmit(examNo, sessionID, nil, ip, ua, true)
}

func (s *Service) studentSubmit(examNo, sessionID string, answers map[string]json.RawMessage, ip, ua string, closingOnly bool) (int, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ex, err := s.studentWriteSession(examNo, sessionID, true)
	if err != nil {
		return 0, "", err
	}
	if closingOnly && sess.Status != "closing" {
		return 0, "", errors.New("尚未到收卷时间，请继续答题")
	}
	var curStatus string
	if qerr := s.db.QueryRow(`SELECT status FROM submissions WHERE session_id=? AND exam_no=?`, sess.ID, examNo).Scan(&curStatus); qerr == nil && curStatus == "submitted" {
		return 0, "", errors.New("试卷已提交，不能重复提交")
	}
	// 截止后只确认服务器已持有的草稿，禁止把收卷期当成额外答题时间。
	if sess.Status == "closing" && answers != nil {
		return 0, "", errors.New("答题已截止，只能提交已保存的草稿")
	}
	var cleaned map[string]json.RawMessage
	if answers != nil {
		cleaned = cleanAnswers(ex.Paper, answers)
	}
	rev, at, err := s.submitLocked(ex, sess.ID, examNo, cleaned, ip, ua, false)
	if err == nil {
		s.Audit(examNo, "student_submit", sess.ID+" rev="+itoa(rev))
	}
	return rev, at, err
}

// submitLocked 写入唯一提交记录并判分入队；已提交的记录不允许覆盖。调用方需持有 s.mu。
func (s *Service) submitLocked(ex *Exam, sessionID, examNo string, answers map[string]json.RawMessage, ip, ua string, auto bool) (revision int, submittedAt string, err error) {
	paper := ex.Paper
	now := nowStr()
	submittedAt = now
	var subID int64
	var curStatus, curAnswers, clientUUID string
	var curRev int
	tx, err := s.db.Begin()
	if err != nil {
		return 0, "", err
	}
	defer tx.Rollback()
	err = tx.QueryRow(`SELECT id, status, answers_json, revision, client_uuid FROM submissions WHERE session_id=? AND exam_no=?`, sessionID, examNo).
		Scan(&subID, &curStatus, &curAnswers, &curRev, &clientUUID)
	if err == sql.ErrNoRows {
		clientUUID = auth.NewUUID()
		if answers == nil {
			answers = map[string]json.RawMessage{}
		}
		b, _ := json.Marshal(answers)
		revision = 1
		res, ierr := tx.Exec(`INSERT INTO submissions(session_id, exam_id, exam_no, answers_json, status, grading_status, revision, client_uuid, started_at, submitted_at, ip, ua, synced, created_at, updated_at)
			VALUES(?,?,?,?,'submitted','grading',?,?,?,?,?,?,0,?,?)`,
			sessionID, ex.ID, examNo, string(b), revision, clientUUID, now, now, ip, ua, now, now)
		if ierr != nil {
			return 0, "", ierr
		}
		subID, _ = res.LastInsertId()
	} else if err != nil {
		return 0, "", err
	} else {
		if curStatus == "submitted" {
			return 0, "", errors.New("试卷已提交，不能重复提交")
		}
		if answers == nil {
			var m map[string]json.RawMessage
			_ = json.Unmarshal([]byte(curAnswers), &m)
			if m == nil {
				m = map[string]json.RawMessage{}
			}
			answers = m
		}
		if clientUUID == "" {
			clientUUID = auth.NewUUID()
		}
		revision = curRev + 1
		b, _ := json.Marshal(answers)
		if _, uerr := tx.Exec(`UPDATE submissions SET answers_json=?, status='submitted', grading_status='grading', revision=?, client_uuid=?, submitted_at=?, ip=?, ua=?, synced=0, sync_error='', updated_at=? WHERE id=?`,
			string(b), revision, clientUUID, now, ip, ua, now, subID); uerr != nil {
			return 0, "", uerr
		}
	}
	if err = stageScores(tx, subID, paper, answers, gradingOptions{answersReady: ex.Source != ExamSourceCenter || ex.AnswersReady}); err != nil {
		return 0, "", err
	}
	if err = tx.Commit(); err != nil {
		return 0, "", err
	}
	s.wakeRunner()
	return revision, submittedAt, nil
}

// StudentStatus 学生端轻量轮询：登录态、考试状态、提交状态。
type StudentStatus struct {
	RemainingMS      int64  `json:"remaining_ms"`
	ExamStatus       string `json:"exam_status"`
	SessionID        string `json:"session_id,omitempty"`
	RemainingSeconds int64  `json:"remaining_seconds"`
	Submitted        bool   `json:"submitted"`
	Revision         int    `json:"revision"`
	PaperVersion     string `json:"paper_version,omitempty"`
	ServerTime       string `json:"server_time"`
}

func (s *Service) StudentStatus(examNo string) (*StudentStatus, error) {
	out := &StudentStatus{ExamStatus: "no_exam", ServerTime: nowStr()}
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ex, state, rerr := s.resolveStudentExam(examNo, time.Now().UTC())
	if rerr == nil && sess != nil && ex != nil {
		out.SessionID = sess.ID
		out.PaperVersion = ex.PaperVersion
		switch state {
		case "running":
			out.ExamStatus = "running"
			out.RemainingSeconds = sess.RemainingSeconds
			out.RemainingMS = remainingMS(sess.EndAt)
		case "scheduled":
			out.ExamStatus = "ready"
		case "closing", "ended":
			out.ExamStatus = state
		}
		var status string
		var rev int
		if err := s.db.QueryRow(`SELECT status, revision FROM submissions WHERE session_id=? AND exam_no=?`, sess.ID, examNo).Scan(&status, &rev); err == nil {
			out.Submitted = status == "submitted"
			out.Revision = rev
		}
	}
	return out, nil
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

func remainingMS(endAt string) int64 {
	end, ok := parseTime(endAt)
	if !ok {
		return 0
	}
	ms := time.Until(end).Milliseconds()
	if ms < 0 {
		return 0
	}
	return ms
}
