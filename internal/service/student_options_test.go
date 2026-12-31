package service

import (
	"path/filepath"
	"testing"

	"tzpython"
	"tzpython/internal/store"
)

func TestStudentLoginOptions(t *testing.T) {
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
		`INSERT INTO classes(id,name,created_at,updated_at) VALUES('c1','计算机1班','` + now + `','` + now + `')`,
		`INSERT INTO rooms(id,name,created_at,updated_at) VALUES('r1','303','` + now + `','` + now + `')`,
		`INSERT INTO rooms(id,name,created_at,updated_at) VALUES('r2','S401','` + now + `','` + now + `')`,
		`INSERT INTO students(exam_no,name,class_id,room_id,password_hash,status,updated_at) VALUES('S001','张三','c1','r1','','active','` + now + `')`,
		`INSERT INTO students(exam_no,name,class_id,room_id,password_hash,status,updated_at) VALUES('S002','李四','c1','r2','','active','` + now + `')`,
		`INSERT INTO students(exam_no,name,class_id,room_id,password_hash,status,updated_at) VALUES('S003','王五','c1','r1','','disabled','` + now + `')`,
	}
	for _, q := range stmts {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("setup: %v", err)
		}
	}
	opts := svc.StudentLoginOptions()
	if len(opts) != 2 || opts[0].ExamNo != "S001" || opts[1].ExamNo != "S002" {
		t.Fatalf("options = %+v", opts)
	}
	if opts[0].Name != "张三" || opts[0].ClassName != "计算机1班" || opts[0].RoomName != "303" {
		t.Fatalf("option detail = %+v", opts[0])
	}
	// 学生所属机房不影响登录选项，名单通常不含机房信息
	if err := svc.UpdateGeneralSettings("r1", "椒江二职", ""); err != nil {
		t.Fatal(err)
	}
	opts = svc.StudentLoginOptions()
	if len(opts) != 2 || opts[0].ExamNo != "S001" || opts[1].ExamNo != "S002" {
		t.Fatalf("options after settings update = %+v", opts)
	}
}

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
	if err := svc.UpdateGeneralSettings("r1", "椒江二职", ""); err != nil {
		t.Fatal(err)
	}
	opts := svc.StudentLoginOptions()
	if len(opts) != 3 {
		t.Fatalf("all active students should be listed, got %+v", opts)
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
