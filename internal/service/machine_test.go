package service

import (
	"path/filepath"
	"strings"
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
		`INSERT INTO rooms(id,school,name,created_at,updated_at) VALUES('r1','甲校','1号机房','` + now + `','` + now + `')`,
		`INSERT INTO rooms(id,school,name,created_at,updated_at) VALUES('r2','乙校','2号机房','` + now + `','` + now + `')`,
		`INSERT INTO rooms(id,school,name,created_at,updated_at) VALUES('r3','丙校','3号机房','` + now + `','` + now + `')`,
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
	if err := svc.UpdateGeneralSettings("r3", "丙校", ""); err != nil {
		t.Fatal(err)
	}
	got := svc.LocalMachineOptions()
	if got.School != "丙校" || got.RoomID != "r3" || got.RoomName != "3号机房" {
		t.Fatalf("current = %+v", got)
	}
	wantSchools := []string{"丙校"}
	if len(got.Schools) != len(wantSchools) {
		t.Fatalf("schools = %v", got.Schools)
	}
	for i, s := range wantSchools {
		if got.Schools[i] != s {
			t.Fatalf("schools = %v", got.Schools)
		}
	}
	if len(got.Rooms) != 1 || got.Rooms[0].RoomName != "3号机房" || got.Rooms[0].School != "丙校" {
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
	if err := svc.UpdateGeneralSettings("r1", "本机设置学校", ""); err != nil {
		t.Fatal(err)
	}
	school, room := svc.ReportInfoDefaults()
	if school != "本机设置学校" || room != "1号机房" {
		t.Fatalf("defaults = %q %q", school, room)
	}
}

func TestResolveRoomAssignsSchoolOnFirstSetup(t *testing.T) {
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

	// 首次设置学校机房时，学校还未写入设置，机房也应归入传入的学校
	id, err := svc.ResolveRoom("第一机房", "椒江二职")
	if err != nil || id == "" {
		t.Fatalf("ResolveRoom = %q, %v", id, err)
	}
	if err := svc.UpdateGeneralSettings(id, "椒江二职", ""); err != nil {
		t.Fatal(err)
	}
	rooms, err := svc.ListRooms()
	if err != nil || len(rooms) != 1 || rooms[0].Name != "第一机房" || rooms[0].School != "椒江二职" {
		t.Fatalf("rooms after first setup = %+v err=%v", rooms, err)
	}

	// 历史遗留的 school 为空机房应归入当前本机学校并可见
	now := nowStr()
	if _, err := db.Exec(`INSERT INTO rooms(id,name,school,created_at,updated_at) VALUES('r_legacy','旧机房','','` + now + `','` + now + `')`); err != nil {
		t.Fatal(err)
	}
	rooms, err = svc.ListRooms()
	if err != nil || len(rooms) != 2 {
		t.Fatalf("rooms with legacy orphan = %+v err=%v", rooms, err)
	}
}

func TestDeleteConfiguredMachineRoomRejected(t *testing.T) {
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
	for _, q := range []string{
		`INSERT INTO rooms(id,school,name,created_at,updated_at) VALUES('r1','甲校','301','` + now + `','` + now + `')`,
		`INSERT INTO rooms(id,school,name,created_at,updated_at) VALUES('r2','甲校','302','` + now + `','` + now + `')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("setup: %v", err)
		}
	}
	if err := svc.UpdateGeneralSettings("r1", "甲校", ""); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteRoom("r1"); err == nil || !strings.Contains(err.Error(), "当前设置的机房") {
		t.Fatalf("delete configured room err = %v, want rejected", err)
	}
	if err := svc.DeleteRoom("r2"); err != nil {
		t.Fatalf("delete other room: %v", err)
	}
	if info := svc.Info("test"); info.RoomName != "301" {
		t.Fatalf("machine room after delete = %q, want 301", info.RoomName)
	}
}
