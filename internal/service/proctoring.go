package service

import (
	"errors"
	"strings"
	"time"
)

// SessionMonitorStudent 监考视图中一名考生的登录机位、在线与提交状态。
type SessionMonitorStudent struct {
	ExamNo     string `json:"exam_no"`
	Name       string `json:"name"`
	ClassName  string `json:"class_name"`
	IP         string `json:"ip"`
	BoundAt    string `json:"bound_at"`
	Online     bool   `json:"online"`
	LastSeenAt string `json:"last_seen_at"`
	Submitted  bool   `json:"submitted"`
	Status     string `json:"status"` // '' / draft / submitted
}

// StudentLoginEvent 学生登录审计记录。
type StudentLoginEvent struct {
	ID        int64  `json:"id"`
	ExamNo    string `json:"exam_no"`
	Name      string `json:"name"`
	IP        string `json:"ip"`
	UA        string `json:"ua"`
	Result    string `json:"result"` // ok / reject
	Reason    string `json:"reason"`
	CreatedAt string `json:"created_at"`
}

// SessionMonitor 场次监考视图：名单内每名考生的机位绑定/在线状态，以及最近登录事件。
type SessionMonitor struct {
	SessionID      string                  `json:"session_id"`
	Status         string                  `json:"status"`
	StartAt        string                  `json:"start_at"`
	EndAt          string                  `json:"end_at"`
	LoginOpensAt   string                  `json:"login_opens_at"`
	StudentCount   int                     `json:"student_count"`
	BoundCount     int                     `json:"bound_count"`
	OnlineCount    int                     `json:"online_count"`
	SubmittedCount int                     `json:"submitted_count"`
	Students       []SessionMonitorStudent `json:"students"`
	Events         []StudentLoginEvent     `json:"events"`
}

// GetSessionMonitor 返回场次监考视图（学生机位绑定、在线/提交状态与最近登录审计）。
func (s *Service) GetSessionMonitor(sessionID string) (*SessionMonitor, error) {
	sess, err := s.loadSession(sessionID, false)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	out := &SessionMonitor{
		SessionID: sess.ID,
		Status:    sess.Status,
		StartAt:   sess.StartAt,
		EndAt:     sess.EndAt,
		Students:  []SessionMonitorStudent{},
		Events:    []StudentLoginEvent{},
	}
	if start, ok := parseTime(sess.StartAt); ok {
		out.LoginOpensAt = fmtTime(start.Add(-studentLoginLeadTime))
	}

	// 当前在线学生（心跳 90 秒内），用于监考视图显示。
	onlineSeen := map[string]string{}
	onlineCutoff := now.Add(-studentOnlineWindow)
	srows, err := s.db.Query(`SELECT subject, last_seen_at, expires_at FROM sessions WHERE kind='student'`)
	if err != nil {
		return nil, err
	}
	for srows.Next() {
		var subject, lastSeen, expires string
		if srows.Scan(&subject, &lastSeen, &expires) != nil {
			continue
		}
		exp, ok := parseTime(expires)
		if !ok || !now.Before(exp) {
			continue
		}
		seen, ok := parseTime(lastSeen)
		if ok && !seen.Before(onlineCutoff) {
			onlineSeen[subject] = lastSeen
		}
	}
	srows.Close()
	if err := srows.Err(); err != nil {
		return nil, err
	}

	rows, err := s.db.Query(`SELECT ss.exam_no, COALESCE(st.name,''), COALESCE(c.name,''),
		COALESCE(b.ip,''), COALESCE(b.bound_at,''), COALESCE(sub.status,'')
		FROM exam_session_students ss
		LEFT JOIN students st ON st.exam_no = ss.exam_no
		LEFT JOIN classes c ON c.id = st.class_id
		LEFT JOIN student_login_bindings b ON b.session_id = ss.session_id AND b.exam_no = ss.exam_no
		LEFT JOIN submissions sub ON sub.session_id = ss.session_id AND sub.exam_no = ss.exam_no
		WHERE ss.session_id=? ORDER BY ss.exam_no`, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var it SessionMonitorStudent
		if err := rows.Scan(&it.ExamNo, &it.Name, &it.ClassName, &it.IP, &it.BoundAt, &it.Status); err != nil {
			return nil, err
		}
		it.Submitted = it.Status == "submitted"
		if lastSeen, ok := onlineSeen[it.ExamNo]; ok {
			it.Online = true
			it.LastSeenAt = lastSeen
		}
		if it.IP != "" {
			out.BoundCount++
		}
		if it.Online {
			out.OnlineCount++
		}
		if it.Submitted {
			out.SubmittedCount++
		}
		out.Students = append(out.Students, it)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out.StudentCount = len(out.Students)

	erows, err := s.db.Query(`SELECT e.id, e.exam_no, COALESCE(st.name,''), e.ip, e.ua, e.result, e.reason, e.created_at
		FROM student_login_events e LEFT JOIN students st ON st.exam_no = e.exam_no
		WHERE e.session_id=? ORDER BY e.id DESC LIMIT 200`, sessionID)
	if err != nil {
		return nil, err
	}
	defer erows.Close()
	for erows.Next() {
		var ev StudentLoginEvent
		if err := erows.Scan(&ev.ID, &ev.ExamNo, &ev.Name, &ev.IP, &ev.UA, &ev.Result, &ev.Reason, &ev.CreatedAt); err != nil {
			return nil, err
		}
		out.Events = append(out.Events, ev)
	}
	if err := erows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// UnbindStudentSession 监考解除某考生在场次内的机位绑定，并使其当前登录会话下线。
// 解除后学生可从新的机位重新登录。
func (s *Service) UnbindStudentSession(sessionID, examNo, actor string) error {
	examNo = strings.TrimSpace(examNo)
	if examNo == "" {
		return errors.New("缺少准考证号")
	}
	if _, err := s.loadSession(sessionID, false); err != nil {
		return err
	}
	s.loginMu.Lock()
	defer s.loginMu.Unlock()
	var exists int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM exam_session_students WHERE session_id=? AND exam_no=?`, sessionID, examNo).Scan(&exists); err != nil {
		return err
	}
	if exists == 0 {
		return errors.New("该考生不在场次名单内")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM student_login_bindings WHERE session_id=? AND exam_no=?`, sessionID, examNo); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM sessions WHERE kind='student' AND subject=?`, examNo); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.Audit(actor, "student_unbind", sessionID+" "+examNo)
	return nil
}
