package service

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tzpython/internal/model"
)

func TestDeleteExamCleansSessionDataAndUploads(t *testing.T) {
	svc, dir := newImportTestService(t)
	if _, _, err := svc.ImportStudents([]ImportRow{{ExamNo: "S001", Name: "张三", ClassName: "一班"}}, false); err != nil {
		t.Fatal(err)
	}
	img, err := base64.StdEncoding.DecodeString(tinyPNGBase64)
	if err != nil {
		t.Fatal(err)
	}
	url, err := svc.SaveUpload("fig.png", img)
	if err != nil {
		t.Fatal(err)
	}
	exam, err := svc.SaveExam(ExamInput{Title: "删除清理", DurationMin: 30, Paper: model.Paper{
		Questions: []model.Question{{ID: "q1", Type: "judge", Stem: `<p><img src="` + url + `"></p>`, Score: 1, Answer: json.RawMessage("true")}},
	}}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	sess, err := svc.CreateExamSession(SessionInput{
		ExamID: exam.ID, StartAt: now.Add(-time.Minute).Format(time.RFC3339),
		EndAt: now.Add(30 * time.Minute).Format(time.RFC3339), StudentExamNos: []string{"S001"},
	}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.StudentLogin("S001", "张三", "10.0.0.1"); err != nil {
		t.Fatal(err)
	}
	if err := svc.EndExamSession(sess.ID, "admin", false); err != nil {
		t.Fatal(err)
	}
	var bindings, events, studentSessions int
	if err := svc.db.QueryRow(`SELECT COUNT(*) FROM student_login_bindings`).Scan(&bindings); err != nil {
		t.Fatal(err)
	}
	if err := svc.db.QueryRow(`SELECT COUNT(*) FROM student_login_events`).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if err := svc.db.QueryRow(`SELECT COUNT(*) FROM sessions WHERE kind='student'`).Scan(&studentSessions); err != nil {
		t.Fatal(err)
	}
	if bindings == 0 || events == 0 || studentSessions == 0 {
		t.Fatalf("setup missing session data: bindings=%d events=%d sessions=%d", bindings, events, studentSessions)
	}
	if err := svc.DeleteExam(exam.ID, "admin"); err != nil {
		t.Fatal(err)
	}
	for _, q := range []struct {
		name  string
		query string
	}{
		{"student_login_bindings", `SELECT COUNT(*) FROM student_login_bindings`},
		{"student_login_events", `SELECT COUNT(*) FROM student_login_events`},
		{"sessions", `SELECT COUNT(*) FROM sessions WHERE kind='student'`},
		{"uploads", `SELECT COUNT(*) FROM uploads`},
	} {
		var n int
		if err := svc.db.QueryRow(q.query).Scan(&n); err != nil || n != 0 {
			t.Fatalf("%s count = %d err=%v, want 0", q.name, n, err)
		}
	}
	uploadName := filepath.Base(url)
	if _, err := os.Stat(filepath.Join(dir, "uploads", uploadName)); !os.IsNotExist(err) {
		t.Fatalf("upload file should be removed, stat err=%v", err)
	}
}

func TestJudgeAnswerNullRejected(t *testing.T) {
	svc, _ := newImportTestService(t)
	_, err := svc.SaveExam(ExamInput{Title: "空判断题答案", DurationMin: 30, Paper: model.Paper{
		Questions: []model.Question{{ID: "q1", Type: "judge", Stem: "<p>判断</p>", Score: 1, Answer: json.RawMessage("null")}},
	}}, "admin")
	if err == nil {
		t.Fatal("judge answer null should be rejected")
	}
}
