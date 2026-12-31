package service

import (
	"path/filepath"
	"testing"

	"tzpython"
	"tzpython/internal/store"
)

func TestReportInfoDefaults(t *testing.T) {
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
		`INSERT INTO students(exam_no,school,name,class_id,room_id,password_hash,updated_at) VALUES('S001','测试学校','张三','','r1','x','` + now + `')`,
		`INSERT INTO admins(username,password_hash,must_change) VALUES('teacher01','x',0)`,
	}
	for _, q := range stmts {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("setup: %v", err)
		}
	}
	if err := svc.UpdateGeneralSettings("r1", "", false, ""); err != nil {
		t.Fatal(err)
	}
	school, room := svc.ReportInfoDefaults()
	if school != "测试学校" || room != "1号机房" {
		t.Fatalf("defaults = %q %q", school, room)
	}

	// 配置为空时保存自动补齐
	cfg := ReportConfig{URL: "https://example.com/api/report"}
	if err := svc.SaveReportConfig(cfg, "teacher01"); err != nil {
		t.Fatal(err)
	}
	saved := svc.GetReportConfig()
	if saved.School != "测试学校" || saved.RoomName != "1号机房" {
		t.Fatalf("saved = %+v", saved)
	}
	// 已填写的值不被覆盖
	cfg2 := ReportConfig{URL: "https://example.com/api/report", School: "指定学校", RoomName: "指定机房"}
	if err := svc.SaveReportConfig(cfg2, "teacher01"); err != nil {
		t.Fatal(err)
	}
	saved = svc.GetReportConfig()
	if saved.School != "指定学校" || saved.RoomName != "指定机房" {
		t.Fatalf("explicit values overwritten: %+v", saved)
	}
}

func TestOrgSchoolIsolation(t *testing.T) {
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
	if err := svc.UpdateGeneralSettings("", "本校", false, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateClass("本校班级"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateRoom("本校机房", ""); err != nil {
		t.Fatal(err)
	}
	// 模拟其他学校历史数据
	now := nowStr()
	if _, err := db.Exec(`INSERT INTO classes(id,name,school,created_at,updated_at) VALUES('c_other','外校班级','外校','` + now + `','` + now + `')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO rooms(id,name,school,created_at,updated_at) VALUES('r_other','外校机房','外校','` + now + `','` + now + `')`); err != nil {
		t.Fatal(err)
	}
	cs, err := svc.ListClasses()
	if err != nil || len(cs) != 1 || cs[0].Name != "本校班级" {
		t.Fatalf("classes = %+v err=%v", cs, err)
	}
	rs, err := svc.ListRooms()
	if err != nil || len(rs) != 1 || rs[0].Name != "本校机房" {
		t.Fatalf("rooms = %+v err=%v", rs, err)
	}
}
