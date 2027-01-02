package service

import (
	"path/filepath"
	"testing"

	"tzpython"
	"tzpython/internal/store"
)

func TestStudentLoginByNameAndExamNo(t *testing.T) {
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

	if _, _, err := svc.StudentLogin("S001", "abcd1234", "10.0.0.1"); err == nil {
		t.Fatal("legacy login code accepted instead of the student's name")
	}
	first, name, err := svc.StudentLogin(" S001 ", " 张三 ", "10.0.0.1")
	if err != nil || name != "张三" || first == "" {
		t.Fatalf("correct name+exam_no should login: %v", err)
	}
	if _, _, err := svc.StudentLogin("S001", "张三", "10.0.0.2"); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := svc.GetSession("student", first); ok {
		t.Fatal("previous session is still active")
	}
	if _, _, err := svc.StudentLogin("S001", "李四", "10.0.0.2"); err == nil {
		t.Fatal("wrong name should fail")
	}
	if _, _, err := svc.StudentLogin("S999", "张三", "10.0.0.3"); err == nil {
		t.Fatal("unknown exam_no should fail")
	}
	if _, _, err := svc.StudentLogin("S001", "", "10.0.0.4"); err == nil {
		t.Fatal("empty name should fail")
	}

	// 禁用学生不可登录
	if _, err := db.Exec(`UPDATE students SET status='disabled' WHERE exam_no='S002'`); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.StudentLogin("S002", "李四", "10.0.0.5"); err == nil {
		t.Fatal("disabled student should fail")
	}

	// 单个新增学生同样不写密码哈希
	if err := svc.SaveStudent(StudentInput{ExamNo: "S003", Name: "王五"}); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT password_hash FROM students WHERE exam_no='S003'`).Scan(&hash); err != nil || hash != "" {
		t.Fatalf("saved student password_hash should be empty, got %q err=%v", hash, err)
	}
}
