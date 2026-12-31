package service

import (
	"path/filepath"
	"testing"

	"tzpython"
	"tzpython/internal/store"
)

func TestLocalMachineOptions(t *testing.T) {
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
		`INSERT INTO rooms(id,name,created_at,updated_at) VALUES('r1','1号机房','` + now + `','` + now + `')`,
		`INSERT INTO rooms(id,name,created_at,updated_at) VALUES('r2','2号机房','` + now + `','` + now + `')`,
		`INSERT INTO rooms(id,name,created_at,updated_at) VALUES('r3','3号机房','` + now + `','` + now + `')`,
		`INSERT INTO students(exam_no,school,name,class_id,room_id,password_hash,updated_at) VALUES('S001','甲校','张三','','r1','x','` + now + `')`,
		`INSERT INTO students(exam_no,school,name,class_id,room_id,password_hash,updated_at) VALUES('S002','甲校','李四','','r1','x','` + now + `')`,
		`INSERT INTO students(exam_no,school,name,class_id,room_id,password_hash,updated_at) VALUES('S003','乙校','王五','','r1','x','` + now + `')`,
		`INSERT INTO students(exam_no,school,name,class_id,room_id,password_hash,updated_at) VALUES('S004','乙校','赵六','','r2','x','` + now + `')`,
	}
	for _, q := range stmts {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("setup: %v", err)
		}
	}
	if err := svc.UpdateGeneralSettings("r3", "丙校", false, ""); err != nil {
		t.Fatal(err)
	}
	got := svc.LocalMachineOptions()
	if got.School != "丙校" || got.RoomID != "r3" || got.RoomName != "3号机房" {
		t.Fatalf("current = %+v", got)
	}
	wantSchools := []string{"丙校", "乙校", "甲校"}
	if len(got.Schools) != len(wantSchools) {
		t.Fatalf("schools = %v", got.Schools)
	}
	for i, s := range wantSchools {
		if got.Schools[i] != s {
			t.Fatalf("schools = %v", got.Schools)
		}
	}
	roomSchool := map[string]string{}
	for _, r := range got.Rooms {
		roomSchool[r.RoomName] = r.School
	}
	if roomSchool["1号机房"] != "甲校" || roomSchool["2号机房"] != "乙校" || roomSchool["3号机房"] != "丙校" {
		t.Fatalf("rooms = %+v", got.Rooms)
	}
}

func TestReportInfoDefaultsUsesMachineSchool(t *testing.T) {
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
		`INSERT INTO rooms(id,name,created_at,updated_at) VALUES('r1','1号机房','` + now + `','` + now + `')`,
		`INSERT INTO students(exam_no,school,name,class_id,room_id,password_hash,updated_at) VALUES('S001','名单学校','张三','','r1','x','` + now + `')`,
	}
	for _, q := range stmts {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("setup: %v", err)
		}
	}
	if err := svc.UpdateGeneralSettings("r1", "本机设置学校", false, ""); err != nil {
		t.Fatal(err)
	}
	school, room, _ := svc.ReportInfoDefaults("teacher01")
	if school != "本机设置学校" || room != "1号机房" {
		t.Fatalf("defaults = %q %q", school, room)
	}
}
