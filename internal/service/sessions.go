package service

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"tzpython/internal/auth"
)

type SessionStudent struct {
	ExamNo    string `json:"exam_no"`
	Name      string `json:"name"`
	ClassName string `json:"class_name"`
	RoomName  string `json:"room_name"`
}

// Session 场次：一张试卷在一个机房、一个时间窗口内的一场考试，指定考生名单。
type Session struct {
	ID               string           `json:"id"`
	ExamID           string           `json:"exam_id"`
	ExamTitle        string           `json:"exam_title"`
	RoomID           string           `json:"room_id"`
	RoomName         string           `json:"room_name"`
	Name             string           `json:"name"`
	StartAt          string           `json:"start_at"`
	EndAt            string           `json:"end_at"`
	Status           string           `json:"status"` // scheduled / running / closing / ended
	RemainingSeconds int64            `json:"remaining_seconds"`
	StudentCount     int              `json:"student_count"`
	SubmissionCount  int              `json:"submission_count"`
	SubmittedCount   int              `json:"submitted_count"`
	Students         []SessionStudent `json:"students,omitempty"`
	StudentExamNos   []string         `json:"student_exam_nos,omitempty"`
}

// SessionInput 创建/修改场次的入参。
type SessionInput struct {
	ExamID         string   `json:"exam_id"`
	RoomID         string   `json:"room_id"`
	Name           string   `json:"name"`
	StartAt        string   `json:"start_at"`
	EndAt          string   `json:"end_at"`
	StudentExamNos []string `json:"student_exam_nos"`
}

func parseSessionTime(v string) (time.Time, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return time.Time{}, errors.New("缺少时间")
	}
	if t, err := time.Parse(time.RFC3339, v); err == nil {
		return t.UTC().Truncate(time.Second), nil
	}
	if t, err := time.Parse("2006-01-02T15:04:05", v); err == nil {
		return t.UTC().Truncate(time.Second), nil
	}
	return time.Time{}, errors.New("时间格式不正确")
}

// sessionState 返回场次此刻状态：早于开始时间为 scheduled，截止后进入收卷期 closing，手动结束立即生效。
func sessionState(storedStatus, startAt, endAt string, now time.Time) string {
	if storedStatus == "ended" {
		return "ended"
	}
	if end, ok := parseTime(endAt); !ok || !end.After(now) {
		if ok && now.Before(end.Add(graceSeconds*time.Second)) {
			return "closing"
		}
		return "ended"
	}
	if start, ok := parseTime(startAt); ok && now.Before(start) {
		return "scheduled"
	}
	return "running"
}

func (s *Service) loadSession(id string, withStudents bool) (*Session, error) {
	var ss Session
	var storedStatus string
	err := s.db.QueryRow(`SELECT es.id, es.exam_id, e.title, es.room_id, COALESCE(r.name,''), es.name, es.start_at, es.end_at, es.status
		FROM exam_sessions es JOIN exams e ON e.id = es.exam_id
		LEFT JOIN rooms r ON r.id = es.room_id WHERE es.id=?`, id).
		Scan(&ss.ID, &ss.ExamID, &ss.ExamTitle, &ss.RoomID, &ss.RoomName, &ss.Name, &ss.StartAt, &ss.EndAt, &storedStatus)
	if err != nil {
		return nil, errNotFound
	}
	now := time.Now().UTC()
	ss.Status = sessionState(storedStatus, ss.StartAt, ss.EndAt, now)
	if ss.Status == "running" {
		if end, ok := parseTime(ss.EndAt); ok {
			sec := int64(end.Sub(now).Seconds() + 0.999)
			if sec < 0 {
				sec = 0
			}
			ss.RemainingSeconds = sec
		}
	}
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM exam_session_students WHERE session_id=?`, id).Scan(&ss.StudentCount)
	_ = s.db.QueryRow(`SELECT COUNT(*), COALESCE(SUM(CASE WHEN status='submitted' THEN 1 ELSE 0 END),0) FROM submissions WHERE session_id=?`, id).
		Scan(&ss.SubmissionCount, &ss.SubmittedCount)
	if withStudents {
		rows, err := s.db.Query(`SELECT ss.exam_no, COALESCE(st.name,''), COALESCE(c.name,''), COALESCE(r.name,'')
			FROM exam_session_students ss
			LEFT JOIN students st ON st.exam_no = ss.exam_no
			LEFT JOIN classes c ON c.id = st.class_id
			LEFT JOIN rooms r ON r.id = st.room_id
			WHERE ss.session_id=? ORDER BY ss.exam_no`, id)
		if err == nil {
			ss.Students = []SessionStudent{}
			for rows.Next() {
				var it SessionStudent
				if rows.Scan(&it.ExamNo, &it.Name, &it.ClassName, &it.RoomName) == nil {
					ss.Students = append(ss.Students, it)
					ss.StudentExamNos = append(ss.StudentExamNos, it.ExamNo)
				}
			}
			rows.Close()
		}
		if ss.Students == nil {
			ss.Students = []SessionStudent{}
		}
		if ss.StudentExamNos == nil {
			ss.StudentExamNos = []string{}
		}
	}
	return &ss, nil
}

func (s *Service) ListExamSessions() ([]Session, error) {
	rows, err := s.db.Query(`SELECT id FROM exam_sessions ORDER BY start_at ASC, id ASC`)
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
	out := make([]Session, 0, len(ids))
	for _, id := range ids {
		if ss, err := s.loadSession(id, false); err == nil {
			out = append(out, *ss)
		}
	}
	return out, nil
}

func (s *Service) GetExamSession(id string) (*Session, error) {
	return s.loadSession(id, true)
}

func (s *Service) sessionRoster(id string) []string {
	rows, err := s.db.Query(`SELECT exam_no FROM exam_session_students WHERE session_id=? ORDER BY exam_no`, id)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var no string
		if rows.Scan(&no) == nil {
			out = append(out, no)
		}
	}
	return out
}

// normalizeRoster 去重并校验学生存在、未删除且为启用状态。
func (s *Service) normalizeRoster(in []string) ([]string, error) {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, no := range in {
		no = strings.TrimSpace(no)
		if no == "" || seen[no] {
			continue
		}
		seen[no] = true
		out = append(out, no)
	}
	if len(out) == 0 {
		return out, nil
	}
	var missing, disabled []string
	for _, no := range out {
		var status, deletedAt string
		err := s.db.QueryRow(`SELECT status, deleted_at FROM students WHERE exam_no=?`, no).Scan(&status, &deletedAt)
		if err != nil || deletedAt != "" {
			missing = append(missing, no)
			continue
		}
		if status != "active" {
			disabled = append(disabled, no)
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("学生不存在或已删除：%s", strings.Join(missing, "、"))
	}
	if len(disabled) > 0 {
		return nil, fmt.Errorf("学生已禁用，不能加入场次：%s", strings.Join(disabled, "、"))
	}
	return out, nil
}

// ExamSubmittedExamNos 返回该试卷已有提交记录的考号（跨场次）。
// 安排新场次时用于默认不选中已考过本试卷的考生，避免同一场次批次误选已考学生。
func (s *Service) ExamSubmittedExamNos(examID string) ([]string, error) {
	rows, err := s.db.Query(`SELECT DISTINCT exam_no FROM submissions WHERE exam_id=? AND status='submitted' ORDER BY exam_no`, examID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var no string
		if err := rows.Scan(&no); err == nil {
			out = append(out, no)
		}
	}
	return out, rows.Err()
}

// checkSessionConflicts 检查场次时间窗口是否与同机房场次、同一考生其他场次重叠。
func (s *Service) checkSessionConflicts(excludeID, roomID, startStr, endStr string, roster []string) error {
	var name, st, et string
	err := s.db.QueryRow(`SELECT name, start_at, end_at FROM exam_sessions
		WHERE id<>? AND status<>'ended' AND start_at < ? AND end_at > ?
		AND (room_id='' OR ?='' OR room_id=?)
		LIMIT 1`, excludeID, endStr, startStr, roomID, roomID).Scan(&name, &st, &et)
	if err == nil {
		return fmt.Errorf("机房时间冲突：与场次「%s」（%s ~ %s）重叠", name, fmtTimeDisplay(st), fmtTimeDisplay(et))
	}
	if err != sql.ErrNoRows {
		return err
	}
	if len(roster) == 0 {
		return nil
	}
	ph := strings.TrimRight(strings.Repeat("?,", len(roster)), ",")
	args := []any{excludeID, endStr, startStr}
	for _, no := range roster {
		args = append(args, no)
	}
	var examNo, studentName, sname, sst, set string
	err = s.db.QueryRow(`SELECT ss.exam_no, COALESCE(st.name,''), es.name, es.start_at, es.end_at
		FROM exam_session_students ss
		JOIN exam_sessions es ON es.id = ss.session_id
		LEFT JOIN students st ON st.exam_no = ss.exam_no
		WHERE ss.session_id<>? AND es.status<>'ended' AND es.start_at < ? AND es.end_at > ?
		AND ss.exam_no IN (`+ph+`) LIMIT 1`, args...).Scan(&examNo, &studentName, &sname, &sst, &set)
	if err == nil {
		label := examNo
		if studentName != "" {
			label = studentName + "（" + examNo + "）"
		}
		return fmt.Errorf("考生时间冲突：%s 已安排在重叠场次「%s」（%s ~ %s）", label, sname, fmtTimeDisplay(sst), fmtTimeDisplay(set))
	}
	if err != sql.ErrNoRows {
		return err
	}
	return nil
}

func fmtTimeDisplay(v string) string {
	if t, ok := parseTime(v); ok {
		return t.Local().Format("2006-01-02 15:04")
	}
	return v
}

func (s *Service) CreateExamSession(in SessionInput, actor string) (*Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	examID := strings.TrimSpace(in.ExamID)
	if examID == "" {
		return nil, errors.New("请选择试卷")
	}
	exam, err := s.loadExam(examID)
	if err != nil {
		return nil, errors.New("试卷不存在")
	}
	if exam.Paper == nil || len(exam.Paper.Questions) == 0 {
		return nil, errors.New("试卷没有题目，无法开考")
	}
	roomID := strings.TrimSpace(in.RoomID)
	if roomID != "" {
		var n int
		_ = s.db.QueryRow(`SELECT COUNT(*) FROM rooms WHERE id=?`, roomID).Scan(&n)
		if n == 0 {
			return nil, errors.New("所选机房不存在")
		}
	}
	startAt, err := parseSessionTime(in.StartAt)
	if err != nil {
		return nil, errors.New("开始时间格式不正确")
	}
	endAt, err := parseSessionTime(in.EndAt)
	if err != nil {
		return nil, errors.New("结束时间格式不正确")
	}
	if !endAt.After(startAt) {
		return nil, errors.New("结束时间必须晚于开始时间")
	}
	// 允许先创建空名单场次，确定场次后再通过「考生名单」为该场选择考生
	roster, err := s.normalizeRoster(in.StudentExamNos)
	if err != nil {
		return nil, err
	}
	startStr, endStr := fmtTime(startAt), fmtTime(endAt)
	if err := s.checkSessionConflicts("", roomID, startStr, endStr, roster); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		var n int
		_ = s.db.QueryRow(`SELECT COUNT(*) FROM exam_sessions WHERE exam_id=?`, examID).Scan(&n)
		name = fmt.Sprintf("第 %d 场", n+1)
	}
	now := nowStr()
	id := "s_" + auth.RandomToken(6)
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO exam_sessions(id, exam_id, room_id, name, start_at, end_at, status, created_at, updated_at)
		VALUES(?,?,?,?,?,?,'scheduled',?,?)`, id, examID, roomID, name, startStr, endStr, now, now); err != nil {
		return nil, err
	}
	for _, no := range roster {
		if _, err := tx.Exec(`INSERT OR IGNORE INTO exam_session_students(session_id, exam_no) VALUES(?,?)`, id, no); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	s.Audit(actor, "session_create", fmt.Sprintf("%s %s %s~%s students=%d", id, name, startStr, endStr, len(roster)))
	return s.loadSession(id, true)
}

func (s *Service) UpdateExamSession(id string, in SessionInput, actor string) (*Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur, err := s.loadSession(id, false)
	if err != nil {
		return nil, err
	}
	if cur.Status == "ended" || cur.Status == "closing" {
		return nil, errors.New("场次已结束，不能修改")
	}
	if cur.Status == "running" {
		return s.updateRunningSessionRoster(id, cur, in, actor)
	}
	exam, err := s.loadExam(cur.ExamID)
	if err != nil {
		return nil, errors.New("试卷不存在")
	}
	_ = exam
	roomID := strings.TrimSpace(in.RoomID)
	if roomID != "" {
		var n int
		_ = s.db.QueryRow(`SELECT COUNT(*) FROM rooms WHERE id=?`, roomID).Scan(&n)
		if n == 0 {
			return nil, errors.New("所选机房不存在")
		}
	}
	startAt, err := parseSessionTime(in.StartAt)
	if err != nil {
		return nil, errors.New("开始时间格式不正确")
	}
	endAt, err := parseSessionTime(in.EndAt)
	if err != nil {
		return nil, errors.New("结束时间格式不正确")
	}
	if !endAt.After(startAt) {
		return nil, errors.New("结束时间必须晚于开始时间")
	}
	if !startAt.After(time.Now().UTC()) {
		return nil, errors.New("开始时间必须晚于当前时间，已开始的场次不能修改")
	}
	roster, err := s.normalizeRoster(in.StudentExamNos)
	if err != nil {
		return nil, err
	}
	startStr, endStr := fmtTime(startAt), fmtTime(endAt)
	if err := s.checkSessionConflicts(id, roomID, startStr, endStr, roster); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = cur.Name
	}
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`UPDATE exam_sessions SET room_id=?, name=?, start_at=?, end_at=?, updated_at=? WHERE id=?`,
		roomID, name, startStr, endStr, nowStr(), id); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`DELETE FROM exam_session_students WHERE session_id=?`, id); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`DELETE FROM student_login_bindings WHERE session_id=?`, id); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`DELETE FROM sessions WHERE kind='student' AND exam_session_id=?`, id); err != nil {
		return nil, err
	}
	for _, no := range roster {
		if _, err := tx.Exec(`INSERT OR IGNORE INTO exam_session_students(session_id, exam_no) VALUES(?,?)`, id, no); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	s.Audit(actor, "session_update", fmt.Sprintf("%s %s %s~%s students=%d", id, name, startStr, endStr, len(roster)))
	return s.loadSession(id, true)
}

// sessionRosterExamNos 返回场次当前考生名单（按考号排序）。
func (s *Service) sessionRosterExamNos(id string) ([]string, error) {
	rows, err := s.db.Query(`SELECT exam_no FROM exam_session_students WHERE session_id=? ORDER BY exam_no`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var no string
		if err := rows.Scan(&no); err != nil {
			return nil, err
		}
		out = append(out, no)
	}
	return out, rows.Err()
}

// blockedRunningRemovals 返回进行中场次中不能移除的考生：已有提交/草稿记录，或当前处于登录态。
func (s *Service) blockedRunningRemovals(sessionID string, removed []string) (map[string]bool, error) {
	blocked := map[string]bool{}
	if len(removed) == 0 {
		return blocked, nil
	}
	ph := strings.TrimRight(strings.Repeat("?,", len(removed)), ",")
	args := make([]any, 0, len(removed)+2)
	args = append(args, sessionID)
	for _, no := range removed {
		args = append(args, no)
	}
	rows, err := s.db.Query(`SELECT DISTINCT exam_no FROM submissions WHERE session_id=? AND exam_no IN (`+ph+`)`, args...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var no string
		if err := rows.Scan(&no); err == nil {
			blocked[no] = true
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// sessions 表中 subject 为学生考号、expires_at 为该登录会话过期时间、last_seen_at 为心跳时间
	sargs := make([]any, 0, len(removed)+3)
	now := time.Now().UTC()
	sargs = append(sargs, fmtTime(now), fmtTime(now.Add(-studentOnlineWindow)))
	for _, no := range removed {
		sargs = append(sargs, no)
	}
	srows, err := s.db.Query(`SELECT subject FROM sessions WHERE kind='student' AND expires_at > ? AND last_seen_at >= ? AND subject IN (`+ph+`)`, sargs...)
	if err != nil {
		return nil, err
	}
	for srows.Next() {
		var no string
		if err := srows.Scan(&no); err == nil {
			blocked[no] = true
		}
	}
	srows.Close()
	return blocked, srows.Err()
}

// updateRunningSessionRoster 在进行中的场次里调整考生名单：
// 允许新增考生（迟到/补考），不能移除已登录或已提交/有草稿记录的考生；场次时间与名称保持不变。
func (s *Service) updateRunningSessionRoster(id string, cur *Session, in SessionInput, actor string) (*Session, error) {
	roster, err := s.normalizeRoster(in.StudentExamNos)
	if err != nil {
		return nil, err
	}
	if len(roster) == 0 {
		return nil, errors.New("请至少选择一名考生")
	}
	existing, err := s.sessionRosterExamNos(id)
	if err != nil {
		return nil, err
	}
	existingSet := make(map[string]bool, len(existing))
	for _, no := range existing {
		existingSet[no] = true
	}
	newSet := make(map[string]bool, len(roster))
	for _, no := range roster {
		newSet[no] = true
	}
	removed := []string{}
	for _, no := range existing {
		if !newSet[no] {
			removed = append(removed, no)
		}
	}
	added := []string{}
	for _, no := range roster {
		if !existingSet[no] {
			added = append(added, no)
		}
	}
	if len(removed) > 0 {
		blocked, err := s.blockedRunningRemovals(id, removed)
		if err != nil {
			return nil, err
		}
		if len(blocked) > 0 {
			list := make([]string, 0, len(blocked))
			for _, no := range removed {
				if blocked[no] {
					list = append(list, no)
				}
			}
			return nil, fmt.Errorf("考试进行中，不能移除已登录或已提交的考生：%s", strings.Join(list, "、"))
		}
	}
	if len(added) > 0 {
		if err := s.checkSessionConflicts(id, cur.RoomID, cur.StartAt, cur.EndAt, added); err != nil {
			return nil, err
		}
	}
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	for _, no := range removed {
		if _, err := tx.Exec(`DELETE FROM exam_session_students WHERE session_id=? AND exam_no=?`, id, no); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(`DELETE FROM student_login_bindings WHERE session_id=? AND exam_no=?`, id, no); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(`DELETE FROM sessions WHERE kind='student' AND subject=? AND exam_session_id=?`, no, id); err != nil {
			return nil, err
		}
	}
	for _, no := range added {
		if _, err := tx.Exec(`INSERT OR IGNORE INTO exam_session_students(session_id, exam_no) VALUES(?,?)`, id, no); err != nil {
			return nil, err
		}
	}
	if _, err := tx.Exec(`UPDATE exam_sessions SET updated_at=? WHERE id=?`, nowStr(), id); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	s.Audit(actor, "session_students_update", fmt.Sprintf("%s added=%d removed=%d", id, len(added), len(removed)))
	return s.loadSession(id, true)
}

// endSessionLocked 结束场次并自动提交草稿。调用方需持有 s.mu。
func (s *Service) endSessionLocked(cur *Session, actor string, auto bool) error {
	now := nowStr()
	exam, err := s.loadExam(cur.ExamID)
	if err != nil {
		return err
	}
	type pending struct{ examNo, answers string }
	rows, err := s.db.Query(`SELECT exam_no, answers_json FROM submissions WHERE session_id=? AND status='draft'`, cur.ID)
	if err != nil {
		return err
	}
	var list []pending
	for rows.Next() {
		var p pending
		if err := rows.Scan(&p.examNo, &p.answers); err != nil {
			rows.Close()
			return err
		}
		list = append(list, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, p := range list {
		var m map[string]json.RawMessage
		if err := json.Unmarshal([]byte(p.answers), &m); err != nil {
			return err
		}
		if len(m) > 0 {
			if _, _, err := s.submitLocked(exam, cur.ID, p.examNo, m, "", "", true); err != nil {
				return err
			}
		}
	}
	// 草稿全部处理成功才关闭场次，失败后定时任务可以继续处理。
	end := now
	if auto {
		end = cur.EndAt
	}
	if _, err := s.db.Exec(`UPDATE exam_sessions SET status='ended', end_at=?, updated_at=? WHERE id=?`, end, now, cur.ID); err != nil {
		return err
	}
	if auto {
		s.Audit("system", "session_auto_end", cur.ID)
	} else {
		s.Audit(actor, "session_end", cur.ID)
	}
	return nil
}

// EndSession 手动结束场次。
func (s *Service) EndExamSession(id, actor string, auto bool) error {
	s.mu.Lock()
	cur, err := s.loadSession(id, false)
	if err != nil {
		s.mu.Unlock()
		return err
	}
	// 已到结束时间但尚未被定时任务落库的场次，视同已结束。
	var stored string
	_ = s.db.QueryRow(`SELECT status FROM exam_sessions WHERE id=?`, id).Scan(&stored)
	if stored == "ended" || cur.Status == "ended" || cur.Status == "closing" {
		s.mu.Unlock()
		if auto || stored == "ended" {
			return nil
		}
		return errors.New("该场次已结束")
	}
	examID := cur.ExamID
	err = s.endSessionLocked(cur, actor, auto)
	s.mu.Unlock()
	if err == nil {
		s.maybeAutoFetchCenterAnswers(examID)
	}
	return err
}

// maybeAutoFetchCenterAnswers 在试卷全部场次结束后，自动向数据中心获取答案并判分。
func (s *Service) maybeAutoFetchCenterAnswers(examID string) {
	exam, err := s.loadExam(examID)
	if err != nil || exam.Source != ExamSourceCenter || exam.AnswersReady {
		return
	}
	if ok, _ := s.centerAnswersAllowedLocked(examID); !ok {
		return
	}
	if _, err := s.FetchCenterAnswers(examID, "system"); err != nil {
		s.logf("自动获取数据中心答案失败（%s）：%v", examID, err)
	}
}

func (s *Service) ExtendExamSession(id string, minutes int, actor string) (*Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if minutes <= 0 || minutes > 600 {
		return nil, errors.New("延长时间应在 1–600 分钟之间")
	}
	cur, err := s.loadSession(id, false)
	if err != nil {
		return nil, err
	}
	if cur.Status != "running" {
		return nil, errors.New("只有进行中的场次可以延时")
	}
	end, ok := parseTime(cur.EndAt)
	if !ok {
		return nil, errors.New("场次结束时间异常")
	}
	newEnd := end.Add(time.Duration(minutes) * time.Minute).UTC().Truncate(time.Second)
	roster := s.sessionRoster(id)
	if err := s.checkSessionConflicts(id, cur.RoomID, cur.StartAt, fmtTime(newEnd), roster); err != nil {
		return nil, errors.New("延长后" + err.Error())
	}
	if _, err := s.db.Exec(`UPDATE exam_sessions SET end_at=?, updated_at=? WHERE id=?`, fmtTime(newEnd), nowStr(), id); err != nil {
		return nil, err
	}
	s.Audit(actor, "session_extend", fmt.Sprintf("%s +%dmin", id, minutes))
	return s.loadSession(id, false)
}

func (s *Service) DeleteExamSession(id, actor string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur, err := s.loadSession(id, false)
	if err != nil {
		return err
	}
	var n int
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM submissions WHERE session_id=?`, id).Scan(&n)
	if n > 0 {
		return errors.New("该场次已有学生作答记录，不能删除")
	}
	if cur.Status == "running" || cur.Status == "closing" {
		return errors.New("场次进行中或正在收卷，请先结束")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM exam_session_students WHERE session_id=?`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM student_login_bindings WHERE session_id=?`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM sessions WHERE kind='student' AND exam_session_id=?`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM student_login_events WHERE session_id=?`, id); err != nil {
		return err
	}
	res, err := tx.Exec(`DELETE FROM exam_sessions WHERE id=?`, id)
	if err != nil {
		return err
	}
	if r, _ := res.RowsAffected(); r == 0 {
		return errNotFound
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.Audit(actor, "session_delete", id)
	return nil
}

// checkSessionTimeouts 自动结束所有已过结束时间（含提交宽限期）的场次。
// 宽限期内只允许最终交卷，避免截止瞬间的网络延迟丢失答案。
func (s *Service) checkSessionTimeouts() {
	s.mu.Lock()
	cutoff := fmtTime(time.Now().UTC().Add(-graceSeconds * time.Second))
	rows, err := s.db.Query(`SELECT id FROM exam_sessions WHERE status<>'ended' AND end_at <= ?`, cutoff)
	if err != nil {
		s.mu.Unlock()
		return
	}
	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	examIDs := map[string]bool{}
	for _, id := range ids {
		if cur, err := s.loadSession(id, false); err == nil {
			if err := s.endSessionLocked(cur, "system", true); err != nil {
				s.logf("收卷失败，稍后重试 %s: %v", id, err)
			} else {
				examIDs[cur.ExamID] = true
			}
		}
	}
	s.mu.Unlock()
	for examID := range examIDs {
		s.maybeAutoFetchCenterAnswers(examID)
	}
}

// findStudentSessionLocked 查找学生的场次：进行中 > 最近下一场 > 最近结束的一场。
// 返回 state: running / closing / scheduled / ended / no_exam。
// 场次到达结束时间后的 graceSeconds 宽限期内返回 closing，不下发题目。
func (s *Service) findStudentSessionLocked(examNo string, now time.Time) (*Session, string) {
	nowStr := fmtTime(now)
	var id string
	// 进行中（含正在收卷的场次，新场开考时优先显示新场）
	graceCutoff := fmtTime(now.Add(-graceSeconds * time.Second))
	if err := s.db.QueryRow(`SELECT es.id FROM exam_sessions es
		JOIN exam_session_students ss ON ss.session_id = es.id
		WHERE ss.exam_no=? AND es.status<>'ended' AND es.start_at <= ? AND es.end_at > ?
		ORDER BY es.start_at DESC, es.id DESC LIMIT 1`, examNo, nowStr, graceCutoff).Scan(&id); err == nil {
		if ss, err := s.loadSession(id, false); err == nil {
			return ss, ss.Status
		}
	}
	// 下一场未开始
	if err := s.db.QueryRow(`SELECT es.id FROM exam_sessions es
		JOIN exam_session_students ss ON ss.session_id = es.id
		WHERE ss.exam_no=? AND es.status<>'ended' AND es.start_at > ?
		ORDER BY es.start_at ASC, es.id ASC LIMIT 1`, examNo, nowStr).Scan(&id); err == nil {
		if ss, err := s.loadSession(id, false); err == nil {
			return ss, "scheduled"
		}
	}
	// 最近已结束
	if err := s.db.QueryRow(`SELECT es.id FROM exam_sessions es
		JOIN exam_session_students ss ON ss.session_id = es.id
		WHERE ss.exam_no=? AND (es.status='ended' OR es.end_at <= ?)
		ORDER BY es.end_at DESC, es.id DESC LIMIT 1`, examNo, nowStr).Scan(&id); err == nil {
		if ss, err := s.loadSession(id, false); err == nil {
			return ss, "ended"
		}
	}
	return nil, "no_exam"
}

// resolveStudentExam 返回学生当前场次及其试卷。
func (s *Service) resolveStudentExam(examNo string, now time.Time) (*Session, *Exam, string, error) {
	sess, state := s.findStudentSessionLocked(examNo, now)
	if sess == nil {
		return nil, nil, "no_exam", errNotFound
	}
	exam, err := s.loadExam(sess.ExamID)
	if err != nil {
		return nil, nil, "no_exam", err
	}
	return sess, exam, state, nil
}

// 写入必须绑定请求的场次。相邻场次重叠的收卷期内，旧请求只能交回原卷。
func (s *Service) studentWriteSession(examNo, id string, final bool) (*Session, *Exam, error) {
	if id == "" {
		return nil, nil, errors.New("缺少场次编号，请刷新考试页面")
	}
	var valid int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM exam_session_students ss JOIN students st ON st.exam_no=ss.exam_no
		WHERE ss.session_id=? AND ss.exam_no=? AND st.status='active' AND st.deleted_at=''`, id, examNo).Scan(&valid); err != nil {
		return nil, nil, err
	}
	if valid == 0 {
		return nil, nil, errors.New("不在该场次名单内")
	}
	ss, err := s.loadSession(id, false)
	if err != nil {
		return nil, nil, err
	}
	if ss.Status != "running" && !(final && ss.Status == "closing") {
		if ss.Status == "closing" {
			return nil, nil, errors.New("答题时间已结束，正在收卷")
		}
		return nil, nil, errors.New("考试未在进行中")
	}
	e, err := s.loadExam(ss.ExamID)
	return ss, e, err
}
