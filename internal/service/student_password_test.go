package service

import (
	"path/filepath"
	"strings"
	"testing"

	"tzpython"
	"tzpython/internal/store"
)

func TestStudentDefaultPasswordNoBcrypt(t *testing.T) {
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
		{ExamNo: "S002", School: "椒江二职", Name: "李四", ClassName: "计算机1班", RoomID: "303", Password: "Custom#123"},
	}
	imported, errs, sheet, err := svc.ImportStudents(rows, false)
	if err != nil || imported != 2 || len(errs) != 0 || len(sheet) != 2 {
		t.Fatalf("import: imported=%d errs=%v sheet=%v err=%v", imported, errs, sheet, err)
	}
	var hash1, hash2 string
	_ = db.QueryRow(`SELECT password_hash FROM students WHERE exam_no='S001'`).Scan(&hash1)
	_ = db.QueryRow(`SELECT password_hash FROM students WHERE exam_no='S002'`).Scan(&hash2)
	if hash1 != "" {
		t.Fatalf("default password should not be hashed, got %q", hash1)
	}
	if !strings.HasPrefix(hash2, "$2") {
		t.Fatalf("custom password should be bcrypt hashed, got %q", hash2)
	}

	if _, _, err := svc.StudentLogin("S001", "S001", "10.0.0.1"); err != nil {
		t.Fatalf("default password login failed: %v", err)
	}
	if _, _, err := svc.StudentLogin("S001", "wrong", "10.0.0.1"); err == nil {
		t.Fatal("wrong default password should fail")
	}
	if _, _, err := svc.StudentLogin("S002", "Custom#123", "10.0.0.1"); err != nil {
		t.Fatalf("custom password login failed: %v", err)
	}
	if _, _, err := svc.StudentLogin("S002", "S002", "10.0.0.1"); err == nil {
		t.Fatal("custom password should not accept exam_no")
	}

	// 重置密码回到准考证号，不再计算 bcrypt
	if pw, err := svc.ResetPassword("S002"); err != nil || pw != "S002" {
		t.Fatalf("reset password: pw=%q err=%v", pw, err)
	}
	_ = db.QueryRow(`SELECT password_hash FROM students WHERE exam_no='S002'`).Scan(&hash2)
	if hash2 != "" {
		t.Fatalf("reset password should store empty marker, got %q", hash2)
	}
	if _, _, err := svc.StudentLogin("S002", "S002", "10.0.0.2"); err != nil {
		t.Fatalf("login after reset failed: %v", err)
	}

	// 单个新增：默认密码同样免哈希
	if pw, err := svc.SaveStudent(StudentInput{ExamNo: "S003", Name: "王五"}); err != nil || pw != "S003" {
		t.Fatalf("save student: pw=%q err=%v", pw, err)
	}
	var hash3 string
	_ = db.QueryRow(`SELECT password_hash FROM students WHERE exam_no='S003'`).Scan(&hash3)
	if hash3 != "" {
		t.Fatalf("saved default password should not be hashed, got %q", hash3)
	}
}
