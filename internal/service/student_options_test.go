package service

import (
	"path/filepath"
	"testing"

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
		`INSERT INTO students(exam_no,name,room_id,login_code,password_hash,status,updated_at) VALUES('S001','张三','r1','code-s001','','active','` + now + `')`,
		`INSERT INTO students(exam_no,name,room_id,login_code,password_hash,status,updated_at) VALUES('S002','李四','r2','code-s002','','active','` + now + `')`,
		`INSERT INTO students(exam_no,name,room_id,login_code,password_hash,status,updated_at) VALUES('S003','王五','','code-s003','','active','` + now + `')`,
	}
	for _, q := range stmts {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("setup: %v", err)
		}
	}
	if err := svc.UpdateGeneralSettings("r1", "椒江二职", ""); err != nil {
		t.Fatal(err)
	}
	for _, sn := range []struct{ no, code, ip string }{
		{"S003", "code-s003", "10.0.0.1"},
		{"S002", "code-s002", "10.0.0.2"},
	} {
		if _, _, err := svc.StudentLogin(sn.no, sn.code, sn.ip); err != nil {
			t.Fatalf("student %s should login regardless of room: %v", sn.no, err)
		}
	}
}
