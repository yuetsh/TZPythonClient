package service

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ClearResult 清空数据后返回各表删除的记录数。
type ClearResult struct {
	Classes      int64 `json:"classes"`
	Rooms        int64 `json:"rooms"`
	Students     int64 `json:"students"`
	Exams        int64 `json:"exams"`
	Sessions     int64 `json:"sessions"`
	Submissions  int64 `json:"submissions"`
	Scores       int64 `json:"scores"`
	Runs         int64 `json:"runs"`
	Uploads      int64 `json:"uploads"`
	ReportLogs   int64 `json:"report_logs"`
	StudentSess  int64 `json:"student_sessions"`
	AdminSess    int64 `json:"admin_sessions"`
	LoginRecords int64 `json:"login_attempts"`
	Admins       int64 `json:"admins"`
	AuditLogs    int64 `json:"audit_logs"`
	Backups      int64 `json:"backups"`
}

func deleteCount(tx *sql.Tx, query string) (int64, error) {
	r, err := tx.Exec(query)
	if err != nil {
		return 0, err
	}
	n, _ := r.RowsAffected()
	return n, nil
}

// ClearAllData 删除本机全部数据：班级、机房、学生、试卷、场次及名单、提交/成绩/运行记录、
// 上传图片（含磁盘文件）、上报日志、审计日志、全部会话（学生与管理员）、登录失败记录、
// 管理员账号（含密码）、全部设置（本机学校/机房、上报配置与绑定、Python 路径）以及数据库备份文件。
// 清空后需要重新在教师机本机初始化管理员账号。
func (s *Service) ClearAllData() (ClearResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	tx, err := s.db.Begin()
	if err != nil {
		return ClearResult{}, err
	}
	defer tx.Rollback()

	var res ClearResult
	var ignored int64
	for _, item := range []struct {
		dst   *int64
		query string
	}{
		{&res.Scores, `DELETE FROM submission_scores`},
		{&res.Runs, `DELETE FROM program_runs`},
		{&res.Submissions, `DELETE FROM submissions`},
		{&ignored, `DELETE FROM exam_session_students`},
		{&ignored, `DELETE FROM student_login_bindings`},
		{&ignored, `DELETE FROM student_login_events`},
		{&res.Sessions, `DELETE FROM exam_sessions`},
		{&res.Exams, `DELETE FROM exams`},
		{&res.Students, `DELETE FROM students`},
		{&res.Classes, `DELETE FROM classes`},
		{&res.Rooms, `DELETE FROM rooms`},
		{&res.ReportLogs, `DELETE FROM report_logs`},
		{&res.Uploads, `DELETE FROM uploads`},
		{&res.StudentSess, `DELETE FROM sessions WHERE kind='student'`},
		{&res.AdminSess, `DELETE FROM sessions WHERE kind='admin'`},
		{&ignored, `DELETE FROM sessions`},
		{&res.LoginRecords, `DELETE FROM login_attempts`},
		{&res.Admins, `DELETE FROM admins`},
		{&res.AuditLogs, `DELETE FROM audit_logs`},
		{&ignored, `DELETE FROM settings`},
	} {
		n, err := deleteCount(tx, item.query)
		if err != nil {
			return ClearResult{}, err
		}
		*item.dst = n
	}
	if _, err := tx.Exec(`DELETE FROM sqlite_sequence`); err != nil {
		return ClearResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return ClearResult{}, err
	}
	// 递增数据代次，使清空前已认领或正在执行的判题任务无法写回清空后新建的数据。
	s.dataGen.Add(1)

	// 删除上传目录中的全部文件（含未在 uploads 表登记的残留文件）。
	uploadDir := filepath.Join(s.dataDir, "uploads")
	if entries, err := os.ReadDir(uploadDir); err == nil {
		for _, e := range entries {
			_ = os.RemoveAll(filepath.Join(uploadDir, e.Name()))
		}
	}
	// 删除数据库备份文件，避免已清空的数据仍可从备份恢复。
	if backups, err := filepath.Glob(filepath.Join(s.dataDir, "backup-*.db")); err == nil {
		for _, p := range backups {
			if os.Remove(p) == nil {
				res.Backups++
			}
		}
	}
	_ = os.Remove(filepath.Join(s.dataDir, "initial_admin_password.txt"))

	s.claimMu.Lock()
	s.runClaims = map[string]bool{}
	s.runBackoff = map[string]time.Time{}
	s.claimMu.Unlock()

	return res, nil
}

// ClearStudentDataResult 清空学生数据后返回各表删除的记录数。
type ClearStudentDataResult struct {
	Students     int64 `json:"students"`
	Classes      int64 `json:"classes"`
	Rooms        int64 `json:"rooms"`
	StudentSess  int64 `json:"student_sessions"`
	LoginRecords int64 `json:"login_attempts"`
}

// ClearStudentData 清空学生名单及其基础数据：学生、班级、除本机机房外的机房、学生会话与学生会话登录失败记录。
// 保留本机设置的机房（否则顶部学校/机房会变成未设置）、试卷、提交与成绩、上传图片、上报日志、
// 管理员账号与本机/上报设置。
func (s *Service) ClearStudentData() (ClearStudentDataResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	roomID := strings.TrimSpace(s.getSettingRaw(settingRoomID))
	tx, err := s.db.Begin()
	if err != nil {
		return ClearStudentDataResult{}, err
	}
	defer tx.Rollback()

	var res ClearStudentDataResult
	var rosterDeleted int64
	for _, item := range []struct {
		dst   *int64
		query string
	}{
		{&rosterDeleted, `DELETE FROM exam_session_students`},
		{&rosterDeleted, `DELETE FROM student_login_bindings`},
		{&rosterDeleted, `DELETE FROM student_login_events`},
		{&res.Students, `DELETE FROM students`},
		{&res.Classes, `DELETE FROM classes`},
		{&res.StudentSess, `DELETE FROM sessions WHERE kind='student'`},
		{&res.LoginRecords, `DELETE FROM login_attempts WHERE key LIKE 'su:%' OR key LIKE 'si:%'`},
	} {
		n, err := deleteCount(tx, item.query)
		if err != nil {
			return ClearStudentDataResult{}, err
		}
		*item.dst = n
	}
	var roomRes sql.Result
	if roomID != "" {
		roomRes, err = tx.Exec(`DELETE FROM rooms WHERE id<>?`, roomID)
	} else {
		roomRes, err = tx.Exec(`DELETE FROM rooms`)
	}
	if err != nil {
		return ClearStudentDataResult{}, err
	}
	res.Rooms, _ = roomRes.RowsAffected()
	if err := tx.Commit(); err != nil {
		return ClearStudentDataResult{}, err
	}
	return res, nil
}
