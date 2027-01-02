package service

import (
	"os"
	"path/filepath"
	"testing"

	"tzpython"
	"tzpython/internal/store"
)

func TestClearAllData(t *testing.T) {
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := store.Migrate(db, tzpython.MigrationsFS); err != nil {
		t.Fatal(err)
	}
	svc := New(db, dir, "test", nil)

	now := nowStr()
	stmts := []string{
		`INSERT INTO classes(id,name,created_at,updated_at) VALUES('c1','一班','` + now + `','` + now + `')`,
		`INSERT INTO rooms(id,name,created_at,updated_at) VALUES('r1','1号机房','` + now + `','` + now + `')`,
		`INSERT INTO students(exam_no,name,class_id,room_id,updated_at) VALUES('S001','张三','c1','r1','` + now + `')`,
		`INSERT INTO exams(id,title,paper_json,status,updated_at) VALUES('e1','测试','{"questions":[]}','unscheduled','` + now + `')`,
		`INSERT INTO exam_sessions(id,exam_id,room_id,name,start_at,end_at,created_at,updated_at) VALUES('s1','e1','r1','测试场','2027-01-01T08:00:00Z','2027-01-01T09:00:00Z','` + now + `','` + now + `')`,
		`INSERT INTO exam_session_students(session_id,exam_no) VALUES('s1','S001')`,
		`INSERT INTO student_login_bindings(session_id,exam_no,ip,bound_at) VALUES('s1','S001','10.0.0.1','` + now + `')`,
		`INSERT INTO student_login_events(session_id,exam_no,ip,result,created_at) VALUES('s1','S001','10.0.0.1','success','` + now + `')`,
		`INSERT INTO submissions(id,session_id,exam_id,exam_no,status,created_at,updated_at) VALUES(1,'s1','e1','S001','submitted','` + now + `','` + now + `')`,
		`INSERT INTO submission_scores(submission_id,question_id,qtype,max_score,status,updated_at) VALUES(1,'q1','single',5,'graded','` + now + `')`,
		`INSERT INTO program_runs(submission_id,question_id,run_status,ran_at) VALUES(1,'q2','success','` + now + `')`,
		`INSERT INTO uploads(id,filename,mime,size,path,created_at) VALUES('u1','a.png','image/png',1,'uploads/a.png','` + now + `')`,
		`INSERT INTO report_logs(kind,status,created_at) VALUES('submissions','ok','` + now + `')`,
		`INSERT INTO sessions(token,kind,subject,exam_session_id,expires_at,created_at) VALUES('t1','student','S001','s1','2999-01-01T00:00:00Z','` + now + `')`,
		`INSERT INTO sessions(token,kind,subject,expires_at,created_at) VALUES('a1','admin','admin','2999-01-01T00:00:00Z','` + now + `')`,
		`INSERT INTO admins(username,password_hash,must_change) VALUES('admin','x',0)`,
		`INSERT INTO settings(key,value) VALUES('room_id','r1')`,
		`INSERT INTO settings(key,value) VALUES('school','测试学校')`,
		`INSERT INTO settings(key,value) VALUES('report_config','{"school":"测试学校","room_name":"301","room_id":"r1"}')`,
		`INSERT INTO settings(key,value) VALUES('report_binding','{"school":"测试学校","room_id":"r1","room_name":"301"}')`,
		`INSERT INTO audit_logs(actor,action,detail,created_at) VALUES('admin','x','y','` + now + `')`,
		`INSERT INTO login_attempts(key,fail_count,window_start,locked_until) VALUES('au:admin',1,'` + now + `','')`,
	}
	for _, q := range stmts {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("setup %q: %v", q, err)
		}
	}
	if err := os.MkdirAll(filepath.Join(dir, "uploads"), 0o755); err != nil {
		t.Fatal(err)
	}
	uploadPath := filepath.Join(dir, "uploads", "a.png")
	if err := os.WriteFile(uploadPath, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	orphanPath := filepath.Join(dir, "uploads", "orphan.png")
	if err := os.WriteFile(orphanPath, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	backupPath := filepath.Join(dir, "backup-20260101-000000.db")
	if err := os.WriteFile(backupPath, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	initPwPath := filepath.Join(dir, "initial_admin_password.txt")
	if err := os.WriteFile(initPwPath, []byte("pw"), 0o600); err != nil {
		t.Fatal(err)
	}

	res, err := svc.ClearAllData()
	if err != nil {
		t.Fatal(err)
	}
	if res.Classes != 1 || res.Rooms != 1 || res.Students != 1 || res.Exams != 1 || res.Sessions != 1 || res.Submissions != 1 || res.Scores != 1 || res.Runs != 1 || res.Uploads != 1 || res.ReportLogs != 1 || res.StudentSess != 1 || res.AdminSess != 1 || res.Admins != 1 || res.AuditLogs != 1 || res.LoginRecords != 1 || res.Backups != 1 {
		t.Fatalf("unexpected clear result: %+v", res)
	}
	for _, tbl := range []string{"classes", "rooms", "students", "exams", "exam_sessions", "exam_session_students", "student_login_bindings", "student_login_events", "submissions", "submission_scores", "program_runs", "uploads", "report_logs", "admins", "sessions", "login_attempts", "audit_logs", "settings"} {
		var n int
		if err := db.QueryRow(`SELECT COUNT(*) FROM ` + tbl).Scan(&n); err != nil || n != 0 {
			t.Fatalf("%s not cleared: n=%d err=%v", tbl, n, err)
		}
	}
	if needs, err := svc.NeedsSetup(); err != nil || !needs {
		t.Fatalf("should need setup after clear: needs=%v err=%v", needs, err)
	}
	for _, p := range []string{uploadPath, orphanPath, backupPath, initPwPath} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("%s not removed: %v", p, err)
		}
	}
}
