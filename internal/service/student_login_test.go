package service

import (
	"path/filepath"
	"strings"
	"testing"

	"tzpython"
	"tzpython/internal/store"
)

func TestStudentLoginByExamNoAndLoginCode(t *testing.T) {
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
	rows := []ImportRow{
		{ExamNo: "S001", School: "椒江二职", Name: "张三", ClassName: "计算机1班", RoomID: "303"},
		{ExamNo: "S002", School: "椒江二职", Name: "李四", ClassName: "计算机1班", RoomID: "303"},
	}
	imported, errs, err := svc.ImportStudents(rows, false)
	if err != nil || imported != 2 || len(errs) != 0 {
		t.Fatalf("import: imported=%d errs=%v err=%v", imported, errs, err)
	}
	var hash string
	if err := db.QueryRow(`SELECT password_hash FROM students WHERE exam_no='S001'`).Scan(&hash); err != nil || hash != "" {
		t.Fatalf("password_hash should stay empty, got %q err=%v", hash, err)
	}
	code := studentLoginCode(t, svc, "S001")
	code2 := studentLoginCode(t, svc, "S002")
	if len(code) < 8 || code == code2 {
		t.Fatalf("login codes should be non-empty and distinct: %q %q", code, code2)
	}

	if _, _, err := svc.StudentLogin("S001", code, "10.0.0.1"); err != nil {
		t.Fatalf("correct exam_no+login_code should login: %v", err)
	}
	// 登录码不区分大小写
	if _, _, err := svc.StudentLogin("S001", strings.ToUpper(code), "10.0.0.2"); err != nil {
		t.Fatalf("uppercase login_code should login: %v", err)
	}
	if _, _, err := svc.StudentLogin("S001", code2, "10.0.0.3"); err == nil {
		t.Fatal("wrong login_code should fail")
	}
	if _, _, err := svc.StudentLogin("S999", code, "10.0.0.4"); err == nil {
		t.Fatal("unknown exam_no should fail")
	}
	if _, _, err := svc.StudentLogin("S001", "", "10.0.0.5"); err == nil {
		t.Fatal("empty login_code should fail")
	}

	// 禁用学生不可登录
	if _, err := db.Exec(`UPDATE students SET status='disabled' WHERE exam_no='S002'`); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.StudentLogin("S002", code2, "10.0.0.6"); err == nil {
		t.Fatal("disabled student should fail")
	}

	// 重新导入保留原有登录码
	if _, errs, err := svc.ImportStudents([]ImportRow{{ExamNo: "S001", School: "椒江二职", Name: "张三", ClassName: "计算机1班", RoomID: "303"}}, false); err != nil || len(errs) != 0 {
		t.Fatalf("reimport: %v %v", errs, err)
	}
	if got := studentLoginCode(t, svc, "S001"); got != code {
		t.Fatalf("reimport changed login_code: %q -> %q", code, got)
	}

	// 重置登录码后旧码失效
	oldSession, _, err := svc.StudentLogin("S001", code, "10.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	newCode, err := svc.ResetStudentLoginCode("S001")
	if err != nil || newCode == "" || newCode == code {
		t.Fatalf("reset login code: %q err=%v", newCode, err)
	}
	if _, _, ok := svc.GetSession("student", oldSession); ok {
		t.Fatal("old session remains valid after login code reset")
	}
	if _, _, err := svc.StudentLogin("S001", code, "10.0.0.7"); err == nil {
		t.Fatal("old login_code should fail after reset")
	}
	if _, _, err := svc.StudentLogin("S001", newCode, "10.0.0.8"); err != nil {
		t.Fatalf("new login_code should login: %v", err)
	}

	// 单个新增学生同样不写密码哈希，并自动生成登录码
	if err := svc.SaveStudent(StudentInput{ExamNo: "S003", Name: "王五"}); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT password_hash FROM students WHERE exam_no='S003'`).Scan(&hash); err != nil || hash != "" {
		t.Fatalf("saved student password_hash should be empty, got %q err=%v", hash, err)
	}
	if got := studentLoginCode(t, svc, "S003"); got == "" {
		t.Fatal("saved student should have login_code")
	}
}
