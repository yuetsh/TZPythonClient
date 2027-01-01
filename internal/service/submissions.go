package service

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"tzpython/internal/model"
)

type ScoreRow struct {
	QuestionID string   `json:"question_id"`
	QType      string   `json:"qtype"`
	MaxScore   float64  `json:"max_score"`
	Score      *float64 `json:"score"`
	Status     string   `json:"status"`
	Source     string   `json:"source"`
	Comment    string   `json:"comment"`
	Model      string   `json:"model"`
	AIError    string   `json:"ai_error"` // 兼容旧库字段，AI 阅卷已移除
	RunStatus  string   `json:"run_status"`
	UpdatedAt  string   `json:"updated_at"`
}

type RunRow struct {
	QuestionID string `json:"question_id"`
	RunStatus  string `json:"run_status"`
	ExitCode   int    `json:"exit_code"`
	Stdout     string `json:"stdout"`
	Stderr     string `json:"stderr"`
	DurationMS int    `json:"duration_ms"`
	RanAt      string `json:"ran_at"`
}

type SubmissionListItem struct {
	ID             int64    `json:"id"`
	ExamID         string   `json:"exam_id"`
	SessionID      string   `json:"session_id"`
	SessionName    string   `json:"session_name"`
	ExamTitle      string   `json:"exam_title"`
	ExamNo         string   `json:"exam_no"`
	Name           string   `json:"name"`
	ClassName      string   `json:"class_name"`
	RoomName       string   `json:"room_name"`
	Status         string   `json:"status"`
	GradingStatus  string   `json:"grading_status"`
	TotalScore     *float64 `json:"total_score"`
	ObjectiveScore *float64 `json:"objective_score"`
	ProgramScore   *float64 `json:"program_score"`
	Revision       int      `json:"revision"`
	SubmittedAt    string   `json:"submitted_at"`
	UpdatedAt      string   `json:"updated_at"`
	Synced         bool     `json:"synced"`
	SyncError      string   `json:"sync_error"`
}

type SubmissionDetail struct {
	SubmissionListItem
	IP            string                     `json:"ip"`
	UA            string                     `json:"ua"`
	ClientUUID    string                     `json:"client_uuid"`
	Answers       map[string]json.RawMessage `json:"answers"`
	Paper         *model.Paper               `json:"paper"`
	Scores        []ScoreRow                 `json:"scores"`
	Runs          []RunRow                   `json:"runs"`
	AnswersHidden bool                       `json:"answers_hidden"`
}

func nullFloat(n sql.NullFloat64) *float64 {
	if !n.Valid {
		return nil
	}
	v := n.Float64
	return &v
}

func (s *Service) ListSubmissions(examID, sessionID, status, q string) ([]SubmissionListItem, error) {
	sqlStr := `SELECT s.id, s.exam_id, s.session_id, COALESCE(es.name,''), e.title, s.exam_no, COALESCE(st.name,''), COALESCE(c.name,''), COALESCE(r.name,''),
		s.status, s.grading_status, s.total_score, s.objective_score, s.program_score, s.revision,
		COALESCE(s.submitted_at,''), s.updated_at, s.synced, s.sync_error
		FROM submissions s
		JOIN exams e ON e.id = s.exam_id
		LEFT JOIN exam_sessions es ON es.id = s.session_id
		LEFT JOIN students st ON st.exam_no = s.exam_no
		LEFT JOIN classes c ON c.id = st.class_id
		LEFT JOIN rooms r ON r.id = st.room_id
		WHERE s.status='submitted'`
	var args []any
	if examID != "" {
		sqlStr += ` AND s.exam_id=?`
		args = append(args, examID)
	}
	if sessionID != "" {
		sqlStr += ` AND s.session_id=?`
		args = append(args, sessionID)
	}
	switch status {
	case "":
	case "pending":
		sqlStr += ` AND s.grading_status IN ('pending_grade','grading')`
	case "unsubmitted":
		return s.listExamStudents(examID, sessionID, q, false)
	case "all":
		return s.listExamStudents(examID, sessionID, q, true)
	default:
		sqlStr += ` AND s.grading_status=?`
		args = append(args, status)
	}
	if q = strings.TrimSpace(q); q != "" {
		sqlStr += ` AND (s.exam_no LIKE ? OR COALESCE(st.name,'') LIKE ?)`
		like := "%" + q + "%"
		args = append(args, like, like)
	}
	sqlStr += ` ORDER BY s.exam_no LIMIT 5000`
	rows, err := s.db.Query(sqlStr, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SubmissionListItem{}
	for rows.Next() {
		it, err := scanSubmissionItem(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

func scanSubmissionItem(sc interface{ Scan(...any) error }) (SubmissionListItem, error) {
	var it SubmissionListItem
	var total, obj, prog sql.NullFloat64
	var synced int
	err := sc.Scan(&it.ID, &it.ExamID, &it.SessionID, &it.SessionName, &it.ExamTitle, &it.ExamNo, &it.Name, &it.ClassName, &it.RoomName,
		&it.Status, &it.GradingStatus, &total, &obj, &prog, &it.Revision,
		&it.SubmittedAt, &it.UpdatedAt, &synced, &it.SyncError)
	it.TotalScore, it.ObjectiveScore, it.ProgramScore = nullFloat(total), nullFloat(obj), nullFloat(prog)
	it.Synced = synced == 1
	return it, err
}

// listExamStudents 按考生名单列出考生及其作答状态。
// includeSubmitted=false 用于未提交学生筛选；includeSubmitted=true 用于「全部考生」。
// 状态值：submitted（已提交）、draft（作答中：在线且有草稿）、draft_offline（已退出但有草稿）、
// online（已登录未作答）、unsubmitted（未登录未作答）、absent（场次已结束未提交/缺考）、
// disabled（学生已禁用）、deleted（学生已删除）。
// 同一试卷可能安排了多个场次（不同机房/时间段），这里汇总该考试所有场次的考生名单；
// 同一考生出现在多个场次时只保留一条，优先级与「学生当前场次」一致：
// 进行中的场次 > 最近的未开始场次 > 最近结束的场次；同一优先级下优先已提交/有作答记录。
func (s *Service) listExamStudents(examID, sessionID, q string, includeSubmitted bool) ([]SubmissionListItem, error) {
	if examID == "" && sessionID != "" {
		_ = s.db.QueryRow(`SELECT exam_id FROM exam_sessions WHERE id=?`, sessionID).Scan(&examID)
	}
	if examID == "" {
		// 名单视图需要指定具体考试；选择「全部考试」时由前端提示选择考试
		return []SubmissionListItem{}, nil
	}
	// 当前处于登录态的学生（sessions 表 kind=student，subject 为考号）。
	// 只统计其当前场次属于本考试的学生，避免把登录了其他考试的学生算作本考试在线。
	online := map[string]bool{}
	now := time.Now().UTC()
	nowUTC := fmtTime(now)
	var onlineNos []string
	if srows, qerr := s.db.Query(`SELECT subject FROM sessions WHERE kind='student' AND expires_at > ? AND last_seen_at >= ?`,
		nowUTC, fmtTime(now.Add(-studentOnlineWindow))); qerr == nil {
		for srows.Next() {
			var no string
			if srows.Scan(&no) == nil {
				onlineNos = append(onlineNos, no)
			}
		}
		srows.Close()
	}
	if len(onlineNos) > 0 {
		s.mu.Lock()
		for _, no := range onlineNos {
			if sess, state := s.findStudentSessionLocked(no, now); sess != nil && state != "no_exam" && sess.ExamID == examID {
				online[no] = true
			}
		}
		s.mu.Unlock()
	}

	var sessionCount int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM exam_sessions WHERE exam_id=?`, examID).Scan(&sessionCount); err != nil {
		return nil, err
	}

	var sqlStr string
	var args []any
	if sessionCount == 0 && sessionID != "" {
		return []SubmissionListItem{}, nil
	}
	if sessionCount > 0 {
		sqlStr = `SELECT ss.session_id, COALESCE(es.name,''), COALESCE(es.start_at,''), COALESCE(es.end_at,''), COALESCE(es.status,''),
			st.exam_no, st.name, COALESCE(c.name,''), COALESCE(r.name,''), st.status, st.deleted_at,
			s.id, s.status, s.grading_status, s.total_score, s.objective_score, s.program_score, s.revision, s.submitted_at, s.updated_at, s.synced, s.sync_error
			FROM exam_session_students ss
			JOIN exam_sessions es ON es.id=ss.session_id
			JOIN students st ON st.exam_no=ss.exam_no
			LEFT JOIN classes c ON c.id=st.class_id
			LEFT JOIN rooms r ON r.id=st.room_id
			LEFT JOIN submissions s ON s.exam_no=st.exam_no AND s.session_id=ss.session_id
			WHERE es.exam_id=?`
		args = append(args, examID)
		if sessionID != "" {
			sqlStr += ` AND ss.session_id=?`
			args = append(args, sessionID)
		}
	} else {
		// 兼容未安排场次的旧数据：直接按学生名单列出
		sqlStr = `SELECT '', '', '', '', '',
			st.exam_no, st.name, COALESCE(c.name,''), COALESCE(r.name,''), st.status, st.deleted_at,
			s.id, s.status, s.grading_status, s.total_score, s.objective_score, s.program_score, s.revision, s.submitted_at, s.updated_at, s.synced, s.sync_error
			FROM students st
			LEFT JOIN classes c ON c.id=st.class_id
			LEFT JOIN rooms r ON r.id=st.room_id
			LEFT JOIN submissions s ON s.exam_no=st.exam_no AND s.exam_id=?
			WHERE 1=1`
		args = append(args, examID)
	}
	if q = strings.TrimSpace(q); q != "" {
		sqlStr += ` AND (st.exam_no LIKE ? OR st.name LIKE ?)`
		like := "%" + q + "%"
		args = append(args, like, like)
	}
	if sessionCount > 0 {
		sqlStr += ` ORDER BY st.exam_no, es.start_at, es.id`
	} else {
		sqlStr += ` ORDER BY st.exam_no`
	}
	sqlStr += ` LIMIT 20000`
	rows, err := s.db.Query(sqlStr, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	type studentCandidate struct {
		it         SubmissionListItem
		sessionID  string
		subRank    int
		startAt    string
		endAt      string
		sessStatus string
	}
	sessionRank := func(c *studentCandidate) int {
		if c.sessStatus != "ended" && c.startAt <= nowUTC && c.endAt > nowUTC {
			return 0 // 进行中
		}
		if c.sessStatus != "ended" && c.startAt > nowUTC {
			return 1 // 未开始
		}
		return 2 // 已结束
	}
	better := func(a, b *studentCandidate) bool {
		ra, rb := sessionRank(a), sessionRank(b)
		if ra != rb {
			return ra < rb
		}
		if ra == 2 {
			// 已结束的场次取最近结束的一场
			ea, okea := parseTime(a.endAt)
			eb, okeb := parseTime(b.endAt)
			if okea && okeb && !ea.Equal(eb) {
				return ea.After(eb)
			}
		}
		ta, oka := parseTime(a.startAt)
		tb, okb := parseTime(b.startAt)
		if oka && okb && !ta.Equal(tb) {
			if ra == 1 {
				return ta.Before(tb) // 未开始的场次取最近一场
			}
			return ta.After(tb)
		}
		if a.subRank != b.subRank {
			return a.subRank > b.subRank
		}
		if a.sessionID != b.sessionID {
			return a.sessionID > b.sessionID
		}
		return false
	}

	order := []string{}
	byNo := map[string]*studentCandidate{}
	for rows.Next() {
		var it SubmissionListItem
		var sessionID, sessionName, startAt, endAt, sessStatus string
		var name, cls, room, studentStatus, deletedAt string
		var id sql.NullInt64
		var status, gs, subAt, updAt, syncErr sql.NullString
		var total, obj, prog sql.NullFloat64
		var rev, synced sql.NullInt64
		if err := rows.Scan(&sessionID, &sessionName, &startAt, &endAt, &sessStatus,
			&it.ExamNo, &name, &cls, &room, &studentStatus, &deletedAt,
			&id, &status, &gs, &total, &obj, &prog, &rev, &subAt, &updAt, &synced, &syncErr); err != nil {
			return nil, err
		}
		it.ExamID = examID
		it.SessionID = sessionID
		it.SessionName = sessionName
		it.Name, it.ClassName, it.RoomName = name, cls, room
		it.ID = id.Int64
		ended := sessStatus == "ended" || (endAt != "" && endAt <= nowUTC)
		studentDeleted := strings.TrimSpace(deletedAt) != ""
		studentDisabled := studentStatus != "" && studentStatus != "active"
		// 非提交状态下的基础状态：已删除 / 已禁用优先于考试过程状态
		baseStatus := func() string {
			if studentDeleted {
				return "deleted"
			}
			if studentDisabled {
				return "disabled"
			}
			if ended {
				return "absent"
			}
			if online[it.ExamNo] {
				return "online"
			}
			return "unsubmitted"
		}
		subRank := 1
		if status.Valid && status.String != "" {
			it.Status = status.String
			it.GradingStatus = gs.String
			it.TotalScore, it.ObjectiveScore, it.ProgramScore = nullFloat(total), nullFloat(obj), nullFloat(prog)
			it.Revision = int(rev.Int64)
			it.SubmittedAt = subAt.String
			it.UpdatedAt = updAt.String
			it.Synced = synced.Int64 == 1
			it.SyncError = syncErr.String
			if status.String == "submitted" {
				subRank = 3
			} else {
				subRank = 2
				// 草稿学生按当前状态细分：已删除/已禁用/缺考/作答中/已退出但有草稿
				if base := baseStatus(); base != "unsubmitted" && base != "online" {
					it.Status = base
				} else if !online[it.ExamNo] {
					it.Status = "draft_offline"
				}
			}
		} else {
			it.GradingStatus = "none"
			it.Status = baseStatus()
		}
		cand := &studentCandidate{it: it, sessionID: sessionID, subRank: subRank, startAt: startAt, endAt: endAt, sessStatus: sessStatus}
		prev, ok := byNo[it.ExamNo]
		if !ok {
			order = append(order, it.ExamNo)
			byNo[it.ExamNo] = cand
		} else if better(cand, prev) {
			byNo[it.ExamNo] = cand
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]SubmissionListItem, 0, len(order))
	for _, no := range order {
		c := byNo[no]
		if !includeSubmitted && c.subRank == 3 {
			continue
		}
		out = append(out, c.it)
	}
	return out, nil
}

func (s *Service) loadScores(subID int64) []ScoreRow {
	rows, err := s.db.Query(`SELECT question_id, qtype, max_score, score, status, source, comment, model, ai_error, run_status, updated_at
		FROM submission_scores WHERE submission_id=? ORDER BY question_id`, subID)
	if err != nil {
		return []ScoreRow{}
	}
	defer rows.Close()
	out := []ScoreRow{}
	for rows.Next() {
		var r ScoreRow
		var sc sql.NullFloat64
		if err := rows.Scan(&r.QuestionID, &r.QType, &r.MaxScore, &sc, &r.Status, &r.Source, &r.Comment, &r.Model, &r.AIError, &r.RunStatus, &r.UpdatedAt); err == nil {
			r.Score = nullFloat(sc)
			out = append(out, r)
		}
	}
	return out
}

func (s *Service) loadRuns(subID int64) []RunRow {
	rows, err := s.db.Query(`SELECT question_id, run_status, COALESCE(exit_code,-1), stdout, stderr, duration_ms, ran_at FROM program_runs WHERE submission_id=? ORDER BY question_id`, subID)
	if err != nil {
		return []RunRow{}
	}
	defer rows.Close()
	out := []RunRow{}
	for rows.Next() {
		var r RunRow
		if err := rows.Scan(&r.QuestionID, &r.RunStatus, &r.ExitCode, &r.Stdout, &r.Stderr, &r.DurationMS, &r.RanAt); err == nil {
			out = append(out, r)
		}
	}
	return out
}

func (s *Service) GetSubmissionDetail(id int64) (*SubmissionDetail, error) {
	var d SubmissionDetail
	var total, obj, prog sql.NullFloat64
	var synced int
	var answersJSON string
	err := s.db.QueryRow(`SELECT s.id, s.exam_id, s.session_id, COALESCE(es.name,''), e.title, s.exam_no, COALESCE(st.name,''), COALESCE(c.name,''), COALESCE(r.name,''),
		s.status, s.grading_status, s.total_score, s.objective_score, s.program_score, s.revision,
		COALESCE(s.submitted_at,''), s.updated_at, s.synced, s.sync_error, s.ip, s.ua, s.client_uuid, s.answers_json
		FROM submissions s JOIN exams e ON e.id=s.exam_id
		LEFT JOIN exam_sessions es ON es.id=s.session_id
		LEFT JOIN students st ON st.exam_no=s.exam_no
		LEFT JOIN classes c ON c.id=st.class_id
		LEFT JOIN rooms r ON r.id=st.room_id WHERE s.id=?`, id).
		Scan(&d.ID, &d.ExamID, &d.SessionID, &d.SessionName, &d.ExamTitle, &d.ExamNo, &d.Name, &d.ClassName, &d.RoomName,
			&d.Status, &d.GradingStatus, &total, &obj, &prog, &d.Revision,
			&d.SubmittedAt, &d.UpdatedAt, &synced, &d.SyncError, &d.IP, &d.UA, &d.ClientUUID, &answersJSON)
	if err != nil {
		return nil, errNotFound
	}
	d.TotalScore, d.ObjectiveScore, d.ProgramScore = nullFloat(total), nullFloat(obj), nullFloat(prog)
	d.Synced = synced == 1
	d.Answers = map[string]json.RawMessage{}
	_ = json.Unmarshal([]byte(answersJSON), &d.Answers)
	var paperJSON, source string
	if err := s.db.QueryRow(`SELECT paper_json, source FROM exams WHERE id=?`, d.ExamID).Scan(&paperJSON, &source); err == nil {
		d.Paper, _ = model.ParsePaper(paperJSON)
		if source == ExamSourceCenter {
			d.Paper = HidePaperAnswers(d.Paper)
			d.AnswersHidden = true
		}
	}
	d.Scores = s.loadScores(id)
	d.Runs = s.loadRuns(id)
	return &d, nil
}

// ---------- 上报配置 ----------

type ReportConfig struct {
	URL      string `json:"url"`
	Token    string `json:"token"`
	Mode     string `json:"mode"` // 固定为 after_grading（阅卷后上报），保留字段兼容旧配置
	RoomID   string `json:"room_id"`
	School   string `json:"school"`
	RoomName string `json:"room_name"`
}

func (s *Service) GetReportConfig() ReportConfig {
	var c ReportConfig
	if !s.getJSON(settingReport, &c) {
		c = ReportConfig{}
	}
	c.Mode = "after_grading"
	return c
}

// ReportInfoDefaults 从本机现有数据推断上报身份信息：
// 学校取当前机房（或全部）学生名单中的学校，机房名称取“本机房”设置。
func (s *Service) ReportInfoDefaults() (school, roomName string) {
	gs := s.GetGeneralSettings()
	school = strings.TrimSpace(gs.School)
	roomID := strings.TrimSpace(gs.RoomID)
	if roomID != "" {
		_ = s.db.QueryRow(`SELECT name FROM rooms WHERE id=?`, roomID).Scan(&roomName)
		if school == "" {
			var sch string
			if err := s.db.QueryRow(`SELECT school FROM students WHERE room_id=? AND school<>'' AND deleted_at='' GROUP BY school ORDER BY COUNT(*) DESC LIMIT 1`, roomID).Scan(&sch); err == nil {
				school = strings.TrimSpace(sch)
			}
		}
	}
	if roomName == "" {
		var cnt int
		if err := s.db.QueryRow(`SELECT COUNT(*) FROM rooms`).Scan(&cnt); err == nil && cnt == 1 {
			_ = s.db.QueryRow(`SELECT name FROM rooms LIMIT 1`).Scan(&roomName)
		}
	}
	if school == "" {
		rows, err := s.db.Query(`SELECT DISTINCT school FROM students WHERE school<>'' AND deleted_at='' LIMIT 2`)
		if err == nil {
			var schools []string
			for rows.Next() {
				var sch string
				if rows.Scan(&sch) == nil && strings.TrimSpace(sch) != "" {
					schools = append(schools, strings.TrimSpace(sch))
				}
			}
			rows.Close()
			if len(schools) == 1 {
				school = schools[0]
			}
		}
	}
	return school, roomName
}

// FillReportDefaults 为上报配置中未填写的学校、机房名称补上本机默认值。
func (s *Service) FillReportDefaults(c *ReportConfig) {
	school, roomName := s.ReportInfoDefaults()
	if strings.TrimSpace(c.School) == "" {
		c.School = school
	}
	if strings.TrimSpace(c.RoomName) == "" {
		c.RoomName = roomName
	}
}

func (s *Service) SaveReportConfig(c ReportConfig, actor string) error {
	s.FillReportDefaults(&c)
	c.URL = strings.TrimSpace(c.URL)
	c.Token = strings.TrimSpace(c.Token)
	c.RoomID = strings.TrimSpace(c.RoomID)
	c.School = strings.TrimSpace(c.School)
	c.RoomName = strings.TrimSpace(c.RoomName)
	if c.URL != "" {
		u, err := url.Parse(c.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return errors.New("上报地址必须是 http:// 或 https:// 开头的完整 URL")
		}
	}
	if c.Token == "" && (c.School == "" || c.RoomName == "") {
		return errors.New("请填写学校名称和机房名称")
	}
	c.Mode = "after_grading"
	if err := s.setJSON(settingReport, c); err != nil {
		return err
	}
	s.Audit(actor, "report_config_save", fmt.Sprintf("mode=%s url=%s", c.Mode, c.URL))
	return nil
}

type ReportLog struct {
	ID        int64  `json:"id"`
	Kind      string `json:"kind"`
	PayloadID string `json:"payload_id"`
	Count     int    `json:"count"`
	Status    string `json:"status"`
	Error     string `json:"error"`
	CreatedAt string `json:"created_at"`
}

func (s *Service) ReportLogs(limit int) []ReportLog {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.db.Query(`SELECT id, kind, payload_id, count, status, error, created_at FROM report_logs ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return []ReportLog{}
	}
	defer rows.Close()
	out := []ReportLog{}
	for rows.Next() {
		var l ReportLog
		if rows.Scan(&l.ID, &l.Kind, &l.PayloadID, &l.Count, &l.Status, &l.Error, &l.CreatedAt) == nil {
			out = append(out, l)
		}
	}
	return out
}
