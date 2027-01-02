package service

import (
	"path/filepath"
	"testing"
	"time"

	"tzpython"
	"tzpython/internal/store"
)

func TestRoomlessStudentCanLogin(t *testing.T) {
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
		`INSERT INTO rooms(id,name,created_at,updated_at) VALUES('r1','303','` + now + `','` + now + `')`,
		`INSERT INTO rooms(id,name,created_at,updated_at) VALUES('r2','S401','` + now + `','` + now + `')`,
		`INSERT INTO students(exam_no,name,room_id,password_hash,status,updated_at) VALUES('S001','张三','r1','','active','` + now + `')`,
		`INSERT INTO students(exam_no,name,room_id,password_hash,status,updated_at) VALUES('S002','李四','r2','','active','` + now + `')`,
		`INSERT INTO students(exam_no,name,room_id,password_hash,status,updated_at) VALUES('S003','王五','','','active','` + now + `')`,
	}
	for _, q := range stmts {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("setup: %v", err)
		}
	}
	// 登录要求考生在当前场次名单内，创建一个包含 S002/S003 的进行中场次
	start := fmtTime(time.Now().UTC().Add(-time.Minute))
	end := fmtTime(time.Now().UTC().Add(time.Hour))
	for _, q := range []string{
		`INSERT INTO exams(id,title,duration_min,paper_json,status,updated_at) VALUES('e1','机房测试',30,'{"questions":[]}','draft','` + now + `')`,
		`INSERT INTO exam_sessions(id,exam_id,name,start_at,end_at,status,created_at,updated_at) VALUES('s1','e1','场次',` + `'` + start + `','` + end + `','scheduled','` + now + `','` + now + `')`,
		`INSERT INTO exam_session_students(session_id,exam_no) VALUES('s1','S002'),('s1','S003')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("session setup: %v", err)
		}
	}
	if err := svc.UpdateGeneralSettings("r1", "椒江二职", ""); err != nil {
		t.Fatal(err)
	}
	for _, sn := range []struct{ no, name, ip string }{
		{"S003", "王五", "10.0.0.1"},
		{"S002", "李四", "10.0.0.2"},
	} {
		if _, _, err := svc.StudentLogin(sn.no, sn.name, sn.ip); err != nil {
			t.Fatalf("student %s should login regardless of room: %v", sn.no, err)
		}
	}
}
