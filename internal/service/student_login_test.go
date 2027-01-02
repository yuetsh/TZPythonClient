package service

import (
	"testing"
	"time"
)

func TestStudentLoginByNameAndExamNo(t *testing.T) {
	svc, roomID := newSessionTestService(t)
	db := svc.db
	var hash string
	if err := db.QueryRow(`SELECT password_hash FROM students WHERE exam_no='S001'`).Scan(&hash); err != nil || hash != "" {
		t.Fatalf("password_hash should stay empty, got %q err=%v", hash, err)
	}
	exam := newTestExam(t, svc, "登录测试")
	now := time.Now().UTC()
	if _, err := svc.CreateExamSession(SessionInput{
		ExamID: exam.ID, RoomID: roomID("303"), Name: "登录场次",
		StartAt: fmtTime(now.Add(-time.Minute)), EndAt: fmtTime(now.Add(time.Hour)),
		StudentExamNos: []string{"S001", "S002"},
	}, "admin"); err != nil {
		t.Fatal(err)
	}

	if _, _, err := svc.StudentLogin("S001", "abcd1234", "10.0.0.1"); err == nil {
		t.Fatal("legacy login code accepted instead of the student's name")
	}
	first, name, err := svc.StudentLogin(" S001 ", " 张三 ", "10.0.0.1")
	if err != nil || name != "张三" || first == "" {
		t.Fatalf("correct name+exam_no should login: %v", err)
	}
	// 同一机位重新登录替换旧会话
	if _, _, err := svc.StudentLogin("S001", "张三", "10.0.0.1"); err != nil {
		t.Fatalf("same machine re-login should succeed: %v", err)
	}
	if _, _, ok := svc.GetSession("student", first); ok {
		t.Fatal("previous session is still active")
	}
	// 换机登录被拒绝（即使考号正确）
	if _, _, err := svc.StudentLogin("S001", "张三", "10.0.0.2"); err == nil {
		t.Fatal("login from another machine should be rejected")
	}
	// 别的考生不能在同一机位登录
	if _, _, err := svc.StudentLogin("S002", "李四", "10.0.0.1"); err == nil {
		t.Fatal("another student should not login from an occupied machine")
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
	if err := svc.SaveStudent(StudentInput{ExamNo: "S004", Name: "王五"}); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT password_hash FROM students WHERE exam_no='S004'`).Scan(&hash); err != nil || hash != "" {
		t.Fatalf("saved student password_hash should be empty, got %q err=%v", hash, err)
	}
}
