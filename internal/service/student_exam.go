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
	Status           string                     `json:"status"` // no_exam / ready / running / ended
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
	PaperUpdatedAt   string                     `json:"paper_updated_at,omitempty"`
}

// StudentLoginOption 是学生登录页姓名下拉的可选项。
type StudentLoginOption struct {
	ExamNo    string `json:"exam_no"`
	Name      string `json:"name"`
	ClassName string `json:"class_name,omitempty"`
	RoomName  string `json:"room_name,omitempty"`
}

// StudentLoginOptions 返回学生登录页可选的姓名列表：
// 有进行中的场次时只列出该场次名单内的启用学生；否则列出最近一场未开始场次的名单；
// 没有未结束的场次时回退为全部启用学生。
func (s *Service) StudentLoginOptions() []StudentLoginOption {
	sessionIDs := s.loginScopedSessionIDs(time.Now().UTC())
	q := `SELECT DISTINCT st.exam_no, st.name, COALESCE(c.name,''), COALESCE(r.name,'')
		FROM students st LEFT JOIN classes c ON c.id=st.class_id LEFT JOIN rooms r ON r.id=st.room_id`
	args := []any{}
	if len(sessionIDs) > 0 {
		ph := strings.TrimRight(strings.Repeat("?,", len(sessionIDs)), ",")
		q += ` JOIN exam_session_students ess ON ess.exam_no = st.exam_no
			WHERE st.status='active' AND st.deleted_at='' AND ess.session_id IN (` + ph + `)`
		for _, id := range sessionIDs {
			args = append(args, id)
		}
	} else {
		q += ` WHERE st.status='active' AND st.deleted_at=''`
	}
	q += ` ORDER BY st.exam_no`
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return []StudentLoginOption{}
	}
	defer rows.Close()
	out := []StudentLoginOption{}
	for rows.Next() {
		var it StudentLoginOption
		if rows.Scan(&it.ExamNo, &it.Name, &it.ClassName, &it.RoomName) == nil {
			out = append(out, it)
		}
	}
	return out
}

// loginScopedSessionIDs 返回登录页姓名列表所属的场次：进行中的场次优先，否则取最近一场未开始的场次。
func (s *Service) loginScopedSessionIDs(now time.Time) []string {
	nowS := fmtTime(now)
	var ids []string
	rows, err := s.db.Query(`SELECT id FROM exam_sessions
		WHERE status<>'ended' AND start_at <= ? AND end_at > ? ORDER BY start_at ASC, id ASC`, nowS, nowS)
	if err == nil {
		for rows.Next() {
			var id string
			if rows.Scan(&id) == nil {
				ids = append(ids, id)
			}
		}
		rows.Close()
	}
	if len(ids) > 0 {
		return ids
	}
	var nextID string
	if err := s.db.QueryRow(`SELECT id FROM exam_sessions
		WHERE status<>'ended' AND start_at > ? ORDER BY start_at ASC, id ASC LIMIT 1`, nowS).Scan(&nextID); err == nil {
		return []string{nextID}
	}
	return nil
}

// StudentLogin 学生登录：校验姓名与准考证号，同账号踢掉旧会话。返回会话 token 与姓名。
func (s *Service) StudentLogin(examNo, name, ip string) (token, studentName string, err error) {
	examNo = strings.TrimSpace(examNo)
	name = strings.TrimSpace(name)
	if examNo == "" || name == "" {
		return "", "", errors.New("请选择姓名并输入准考证号")
	}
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
			Score: q.Score,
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
	res.PaperUpdatedAt = ex.UpdatedAt
	res.StartAt = sess.StartAt
	res.EndAt = sess.EndAt

	var subID int64
	var subStatus, answersJSON, submittedAt string
	var rev int
	serr := s.db.QueryRow(`SELECT id, status, answers_json, revision, COALESCE(submitted_at,'') FROM submissions WHERE session_id=? AND exam_no=?`, sess.ID, examNo).
		Scan(&subID, &subStatus, &answersJSON, &rev, &submittedAt)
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
		res.Questions = studentQuestions(ex.Paper)
	case "ended":
		res.Status = "ended"
	default:
		res.Status = "ready"
	}
	return res, nil
}

// StudentSaveDraft 保存草稿（整卷覆盖）。已提交后不允许再修改答案。
func (s *Service) StudentSaveDraft(examNo string, answers map[string]json.RawMessage) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, _, err := s.getStudent(examNo); err != nil {
		return err
	}
	now := time.Now().UTC()
	sess, ex, state, rerr := s.resolveStudentExam(examNo, now)
	if rerr != nil || state != "running" {
		if state == "scheduled" {
			return errors.New("考试尚未开始")
		}
		return errors.New("考试未在进行中")
	}
	if t, ok := parseTime(sess.EndAt); ok && now.After(t.Add(graceSeconds*time.Second)) {
		return errors.New("考试已结束")
	}
	cleaned := cleanAnswers(ex.Paper, answers)
	b, _ := json.Marshal(cleaned)
	nowS := nowStr()
	var id int64
	var curStatus string
	err := s.db.QueryRow(`SELECT id, status FROM submissions WHERE session_id=? AND exam_no=?`, sess.ID, examNo).Scan(&id, &curStatus)
	if err == sql.ErrNoRows {
		_, err = s.db.Exec(`INSERT INTO submissions(session_id, exam_id, exam_no, answers_json, status, grading_status, revision, client_uuid, started_at, created_at, updated_at)
			VALUES(?,?,?,?,'draft','none',0,'',?,?,?)`, sess.ID, ex.ID, examNo, string(b), nowS, nowS, nowS)
		return err
	}
	if err != nil {
		return err
	}
	if curStatus == "submitted" {
		return errors.New("试卷已提交，不能修改答案")
	}
	_, err = s.db.Exec(`UPDATE submissions SET answers_json=?, updated_at=? WHERE id=?`, string(b), nowS, id)
	return err
}

// StudentSubmit 最终提交，仅允许提交一次。answers 为 nil 时使用已保存草稿。
func (s *Service) StudentSubmit(examNo string, answers map[string]json.RawMessage, ip, ua string) (revision int, submittedAt string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, _, err := s.getStudent(examNo); err != nil {
		return 0, "", err
	}
	now := time.Now().UTC()
	sess, ex, state, rerr := s.resolveStudentExam(examNo, now)
	if rerr != nil || sess == nil {
		return 0, "", errors.New("当前没有考试")
	}
	if state == "scheduled" {
		return 0, "", errors.New("考试尚未开始，无法提交")
	}
	if state != "running" {
		return 0, "", errors.New("考试已结束，无法提交")
	}
	if t, ok := parseTime(sess.EndAt); ok && now.After(t.Add(graceSeconds*time.Second)) {
		return 0, "", errors.New("考试已结束，无法提交")
	}
	var curStatus string
	if qerr := s.db.QueryRow(`SELECT status FROM submissions WHERE session_id=? AND exam_no=?`, sess.ID, examNo).Scan(&curStatus); qerr == nil && curStatus == "submitted" {
		return 0, "", errors.New("试卷已提交，不能重复提交")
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
	err = s.db.QueryRow(`SELECT id, status, answers_json, revision, client_uuid FROM submissions WHERE session_id=? AND exam_no=?`, sessionID, examNo).
		Scan(&subID, &curStatus, &curAnswers, &curRev, &clientUUID)
	isNew := false
	if err == sql.ErrNoRows {
		isNew = true
		clientUUID = auth.NewUUID()
		if answers == nil {
			answers = map[string]json.RawMessage{}
		}
		b, _ := json.Marshal(answers)
		revision = 1
		res, ierr := s.db.Exec(`INSERT INTO submissions(session_id, exam_id, exam_no, answers_json, status, grading_status, revision, client_uuid, started_at, submitted_at, ip, ua, synced, created_at, updated_at)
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
		if _, uerr := s.db.Exec(`UPDATE submissions SET answers_json=?, status='submitted', grading_status='grading', revision=?, client_uuid=?, submitted_at=?, ip=?, ua=?, synced=0, sync_error='', updated_at=? WHERE id=?`,
			string(b), revision, clientUUID, now, ip, ua, now, subID); uerr != nil {
			return 0, "", uerr
		}
	}
	_, _ = s.db.Exec(`DELETE FROM submission_scores WHERE submission_id=?`, subID)
	_, _ = s.db.Exec(`DELETE FROM program_runs WHERE submission_id=?`, subID)

	var jobs []runJob
	for _, q := range paper.Questions {
		if q.Type == "program" {
			_, _ = s.db.Exec(`INSERT INTO submission_scores(submission_id, question_id, qtype, max_score, score, status, source, updated_at)
				VALUES(?,?,?,?,NULL,'pending_run','',?)`, subID, q.ID, q.Type, q.Score, now)
			jobs = append(jobs, runJob{SubmissionID: subID, QuestionID: q.ID, Revision: revision})
		} else {
			sc := GradeObjective(q, answers[q.ID], paper.MultiplePartial)
			// 代码填空题：文本答案未拿满分时，交给后台运行代码模板，按运行输出与参考答案比对判分
			if q.Type == "blank" && blankCanRunGrade(q) && sc < q.Score-1e-6 {
				_, _ = s.db.Exec(`INSERT INTO submission_scores(submission_id, question_id, qtype, max_score, score, status, source, updated_at)
					VALUES(?,?,?,?,NULL,'pending_run','',?)`, subID, q.ID, q.Type, q.Score, now)
				jobs = append(jobs, runJob{SubmissionID: subID, QuestionID: q.ID, Revision: revision})
			} else {
				_, _ = s.db.Exec(`INSERT INTO submission_scores(submission_id, question_id, qtype, max_score, score, status, source, updated_at)
					VALUES(?,?,?,?,?,'auto','objective',?)`, subID, q.ID, q.Type, q.Score, sc, now)
			}
		}
	}
	s.recomputeLocked(subID, paper)
	for _, j := range jobs {
		s.enqueueRun(j)
	}
	_ = isNew
	_ = auto
	return revision, submittedAt, nil
}

// StudentStatus 学生端轻量轮询：登录态、考试状态、提交状态。
type StudentStatus struct {
	ExamStatus       string `json:"exam_status"`
	SessionID        string `json:"session_id,omitempty"`
	RemainingSeconds int64  `json:"remaining_seconds"`
	Submitted        bool   `json:"submitted"`
	Revision         int    `json:"revision"`
	PaperUpdatedAt   string `json:"paper_updated_at,omitempty"`
	ServerTime       string `json:"server_time"`
}

func (s *Service) StudentStatus(examNo string) (*StudentStatus, error) {
	out := &StudentStatus{ExamStatus: "no_exam", ServerTime: nowStr()}
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ex, state, rerr := s.resolveStudentExam(examNo, time.Now().UTC())
	if rerr == nil && sess != nil && ex != nil {
		out.SessionID = sess.ID
		out.PaperUpdatedAt = ex.UpdatedAt
		switch state {
		case "running":
			out.ExamStatus = "running"
			out.RemainingSeconds = sess.RemainingSeconds
		case "scheduled":
			out.ExamStatus = "ready"
		case "ended":
			out.ExamStatus = "ended"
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
