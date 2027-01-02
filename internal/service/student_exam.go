package service

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"tzpython/internal/auth"
	"tzpython/internal/model"
)

// studentLoginLeadTime 开考前允许学生登录的时间窗口。
const studentLoginLeadTime = 30 * time.Minute

var (
	errLoginBoundOtherIP = errors.New("该考生已在其他机位登录，如需换机请联系监考老师")
	errLoginIPOccupied   = errors.New("该机位已绑定其他考生，不能登录其他账号")
	// ErrStudentSessionInvalid 表示登录令牌对应的场次名单或机位绑定已失效。
	ErrStudentSessionInvalid = errors.New("当前场次或机位绑定已失效，请重新登录")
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
}

// 登录页只提供班级和姓名。同班同名只显示一次，由学生自己输入准考证号区分。
type StudentLoginOption struct {
	ClassName string `json:"class_name"`
	Name      string `json:"name"`
}

func (s *Service) StudentLoginOptions() ([]StudentLoginOption, error) {
	// 优先列出进行中的场次，否则取下一开考时间的场次。无场次时不公开全校名单。
	now := nowStr()
	// 与学生名单接口保持一致，按准考证号排序。
	rows, err := s.db.Query(`WITH upcoming AS (
		SELECT id, start_at FROM exam_sessions WHERE status<>'ended' AND end_at>?
	)
	SELECT COALESCE(c.name,''), st.name FROM upcoming e
	JOIN exam_session_students ss ON ss.session_id=e.id
	JOIN students st ON st.exam_no=ss.exam_no
	LEFT JOIN classes c ON c.id=st.class_id
	WHERE st.status='active' AND st.deleted_at=''
		AND (e.start_at<=? OR e.start_at=(SELECT MIN(start_at) FROM upcoming))
	GROUP BY 1, 2
	ORDER BY MIN(st.exam_no)`, now, now)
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
	return s.StudentLoginWithUA(examNo, name, ip, "")
}

// StudentLoginWithUA 同 StudentLogin，并记录登录审计中的 User-Agent。
// 登录还要求考生在当前场次名单内且在登录时间窗口内，并绑定到场次内的来源 IP：
// 同一场次一个考号只绑定一个 IP，一个 IP 只绑定一个考号（换机需监考解除绑定）。
func (s *Service) StudentLoginWithUA(examNo, name, ip, ua string) (token, studentName string, err error) {
	examNo = strings.TrimSpace(examNo)
	name = strings.TrimSpace(name)
	ua = strings.TrimSpace(ua)
	if examNo == "" || name == "" {
		return "", "", errors.New("请选择姓名并输入准考证号")
	}
	s.loginMu.Lock()
	defer s.loginMu.Unlock()
	uKey := "su:" + examNo
	iKey := "si:" + ip
	if s.isLocked(uKey) || s.isLocked(iKey) {
		s.logStudentLoginEvent(s.lookupLoginSessionID(examNo, time.Now().UTC()), examNo, ip, ua, "reject", "登录尝试次数过多")
		return "", "", errors.New("登录尝试次数过多，请 5 分钟后再试")
	}
	st, _, gerr := s.getStudent(examNo)
	if gerr != nil || st.Status != "active" || strings.TrimSpace(st.Name) != name {
		s.recordFail(uKey)
		s.recordFail(iKey)
		s.logStudentLoginEvent(s.lookupLoginSessionID(examNo, time.Now().UTC()), examNo, ip, ua, "reject", "姓名或准考证号错误")
		return "", "", errors.New("姓名或准考证号错误")
	}
	now := time.Now().UTC()
	sess, serr := s.resolveLoginSession(examNo, now)
	if serr != nil {
		s.logStudentLoginEvent("", examNo, ip, ua, "reject", serr.Error())
		return "", "", serr
	}
	if berr := s.bindStudentLoginIP(sess.ID, examNo, ip); berr != nil {
		s.logStudentLoginEvent(sess.ID, examNo, ip, ua, "reject", berr.Error())
		return "", "", berr
	}
	s.clearFails(uKey)
	s.clearFails(iKey)
	token, err = s.CreateSession("student", examNo, sess.ID, 8*time.Hour)
	if err != nil {
		return "", "", err
	}
	s.logStudentLoginEvent(sess.ID, examNo, ip, ua, "ok", "登录成功")
	return token, st.Name, nil
}

// ValidateStudentSession 校验学生会话仍对应登录场次内的有效机位绑定。
// 读取接口允许查看已结束场次，写入接口仍由 studentWriteSession 限制只在 running/closing 生效。
func (s *Service) ValidateStudentSession(examNo, sessionID, ip string) error {
	examNo = strings.TrimSpace(examNo)
	sessionID = strings.TrimSpace(sessionID)
	ip = strings.TrimSpace(ip)
	if examNo == "" || sessionID == "" || ip == "" {
		return ErrStudentSessionInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var boundIP string
	err := s.db.QueryRow(`SELECT b.ip FROM student_login_bindings b
		JOIN exam_sessions es ON es.id=b.session_id
		JOIN exam_session_students ss ON ss.session_id=b.session_id AND ss.exam_no=b.exam_no
		JOIN students st ON st.exam_no=b.exam_no
		WHERE b.session_id=? AND b.exam_no=? AND st.status='active' AND st.deleted_at=''`,
		sessionID, examNo).Scan(&boundIP)
	if err != nil || strings.TrimSpace(boundIP) != ip {
		return ErrStudentSessionInvalid
	}
	return nil
}

// lookupLoginSessionID 尝试解析登录场次 ID，仅用于记审计日志。
func (s *Service) lookupLoginSessionID(examNo string, now time.Time) string {
	if sess, err := s.resolveLoginSession(examNo, now); err == nil {
		return sess.ID
	}
	return ""
}

// resolveLoginSession 确定考生此刻可登录的场次：
// 进行中（含收卷宽限期）优先；否则取开考前 studentLoginLeadTime 内的下一场。
func (s *Service) resolveLoginSession(examNo string, now time.Time) (*Session, error) {
	nowS := fmtTime(now)
	graceCutoff := fmtTime(now.Add(-graceSeconds * time.Second))
	var id string
	err := s.db.QueryRow(`SELECT es.id FROM exam_sessions es
		JOIN exam_session_students ss ON ss.session_id = es.id
		WHERE ss.exam_no=? AND es.status<>'ended' AND es.start_at <= ? AND es.end_at > ?
		ORDER BY es.start_at DESC, es.id DESC LIMIT 1`, examNo, nowS, graceCutoff).Scan(&id)
	if err == nil {
		ss, lerr := s.loadSession(id, false)
		if lerr != nil {
			return nil, lerr
		}
		return ss, nil
	}
	if err != sql.ErrNoRows {
		return nil, err
	}
	var startAt string
	err = s.db.QueryRow(`SELECT es.id, es.start_at FROM exam_sessions es
		JOIN exam_session_students ss ON ss.session_id = es.id
		WHERE ss.exam_no=? AND es.status<>'ended' AND es.start_at > ?
		ORDER BY es.start_at ASC, es.id ASC LIMIT 1`, examNo, nowS).Scan(&id, &startAt)
	if err == nil {
		start, ok := parseTime(startAt)
		if !ok || start.After(now.Add(studentLoginLeadTime)) {
			return nil, fmt.Errorf("尚未到登录时间，开考前 %d 分钟才能登录", int(studentLoginLeadTime/time.Minute))
		}
		ss, lerr := s.loadSession(id, false)
		if lerr != nil {
			return nil, lerr
		}
		return ss, nil
	}
	if err != sql.ErrNoRows {
		return nil, err
	}
	var endedID string
	err = s.db.QueryRow(`SELECT es.id FROM exam_sessions es
		JOIN exam_session_students ss ON ss.session_id = es.id
		WHERE ss.exam_no=? ORDER BY es.end_at DESC, es.id DESC LIMIT 1`, examNo).Scan(&endedID)
	if err == nil {
		return nil, errors.New("考试已结束，不能登录")
	}
	if err != sql.ErrNoRows {
		return nil, err
	}
	return nil, errors.New("你不在当前考试场次的考生名单中")
}

// bindStudentLoginIP 校验并建立场次内的机位绑定。调用方需持有 s.loginMu。
func (s *Service) bindStudentLoginIP(sessionID, examNo, ip string) error {
	if ip == "" {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var boundIP string
	err = tx.QueryRow(`SELECT ip FROM student_login_bindings WHERE session_id=? AND exam_no=?`, sessionID, examNo).Scan(&boundIP)
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	if err == nil && boundIP != ip {
		return errLoginBoundOtherIP
	}
	var otherExamNo string
	err2 := tx.QueryRow(`SELECT exam_no FROM student_login_bindings WHERE session_id=? AND ip=?`, sessionID, ip).Scan(&otherExamNo)
	if err2 != nil && err2 != sql.ErrNoRows {
		return err2
	}
	if err2 == nil && otherExamNo != examNo {
		return errLoginIPOccupied
	}
	if err == sql.ErrNoRows {
		if _, err := tx.Exec(`INSERT INTO student_login_bindings(session_id, exam_no, ip, bound_at) VALUES(?,?,?,?)`,
			sessionID, examNo, ip, nowStr()); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// logStudentLoginEvent 记录一次学生登录尝试。
func (s *Service) logStudentLoginEvent(sessionID, examNo, ip, ua, result, reason string) {
	if len(ua) > 300 {
		ua = ua[:300]
	}
	_, _ = s.db.Exec(`INSERT INTO student_login_events(session_id, exam_no, ip, ua, result, reason, created_at) VALUES(?,?,?,?,?,?,?)`,
		sessionID, examNo, ip, ua, result, reason, nowStr())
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
	return s.studentGetExam(examNo, "")
}

// StudentGetExamForSession 返回登录令牌所属场次的考试内容，不自动切换到下一场。
func (s *Service) StudentGetExamForSession(examNo, sessionID string) (*StudentExam, error) {
	return s.studentGetExam(examNo, sessionID)
}

func (s *Service) studentGetExam(examNo, sessionID string) (*StudentExam, error) {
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
	sess, ex, state, rerr := s.studentExamSession(examNo, sessionID, time.Now().UTC())
	if errors.Is(rerr, ErrStudentSessionInvalid) {
		return nil, rerr
	}
	if rerr != nil || sess == nil || ex == nil {
		return res, nil
	}
	ex.fillComputed()
	res.ExamID = ex.ID
	res.SessionID = sess.ID
	res.SessionName = sess.Name
	res.Title = ex.Title
	res.DurationMin = ex.DurationMin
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

// studentExamSession 在指定场次（登录令牌所属场次）内解析答卷；sessionID 为空时保持旧的“当前场次”语义。
func (s *Service) studentExamSession(examNo, sessionID string, now time.Time) (*Session, *Exam, string, error) {
	if sessionID == "" {
		return s.resolveStudentExam(examNo, now)
	}
	var valid int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM exam_session_students ss
		JOIN students st ON st.exam_no=ss.exam_no
		WHERE ss.session_id=? AND ss.exam_no=? AND st.status='active' AND st.deleted_at=''`,
		sessionID, examNo).Scan(&valid); err != nil {
		return nil, nil, "no_exam", err
	}
	if valid == 0 {
		return nil, nil, "no_exam", ErrStudentSessionInvalid
	}
	sess, err := s.loadSession(sessionID, false)
	if err != nil {
		return nil, nil, "no_exam", ErrStudentSessionInvalid
	}
	exam, err := s.loadExam(sess.ExamID)
	if err != nil {
		return nil, nil, "no_exam", err
	}
	return sess, exam, sess.Status, nil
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
	ServerTime       string `json:"server_time"`
}

func (s *Service) StudentStatus(examNo string) (*StudentStatus, error) {
	return s.studentStatus(examNo, "")
}

// StudentStatusForSession 返回登录令牌所属场次的状态，不自动切换到下一场。
func (s *Service) StudentStatusForSession(examNo, sessionID string) (*StudentStatus, error) {
	return s.studentStatus(examNo, sessionID)
}

func (s *Service) studentStatus(examNo, sessionID string) (*StudentStatus, error) {
	out := &StudentStatus{ExamStatus: "no_exam", ServerTime: nowStr()}
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ex, state, rerr := s.studentExamSession(examNo, sessionID, time.Now().UTC())
	if errors.Is(rerr, ErrStudentSessionInvalid) {
		return nil, rerr
	}
	if rerr == nil && sess != nil && ex != nil {
		out.SessionID = sess.ID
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
