package service

import (
	"encoding/json"
	"testing"
	"time"

	"tzpython/internal/model"
)

func TestBlankSemanticGradingByRun(t *testing.T) {
	svc, roomID := newSessionTestService(t)
	svc.RefreshPython()
	if p, err := svc.PythonPath(); err != nil || p == "" {
		t.Skipf("Python 不可用，跳过填空题运行判分测试: %v", err)
	}
	paper := model.Paper{Questions: []model.Question{
		{
			ID: "q1", Type: "blank", Stem: "<p>平方</p>", Score: 10,
			CodeTemplate: "n = int(input())\nprint({{1}})",
			Blanks:       []model.BlankSpec{{Accept: []string{"n * n"}}},
			RunInput:     "4\n",
		},
		{
			ID: "q2", Type: "blank", Stem: "<p>求和</p>", Score: 10,
			CodeTemplate: "print({{1}} + {{2}})",
			Blanks:       []model.BlankSpec{{Accept: []string{"1"}}, {Accept: []string{"2"}}},
		},
		{
			ID: "q3", Type: "blank", Stem: "<p>原样匹配</p>", Score: 10,
			CodeTemplate: "print({{1}})",
			Blanks:       []model.BlankSpec{{Accept: []string{"7"}}},
		},
	}}
	exam, err := svc.SaveExam(ExamInput{Title: "填空题运行判分", DurationMin: 60, Paper: paper}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	sess, err := svc.CreateExamSession(SessionInput{
		ExamID: exam.ID, RoomID: roomID("303"), Name: "判分场",
		StartAt: fmtTime(now.Add(-1 * time.Minute)), EndAt: fmtTime(now.Add(30 * time.Minute)),
		StudentExamNos: []string{"S001"},
	}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	answers := map[string]json.RawMessage{
		// q1 与标准答案 n * n 文本不同，但运行输出相同 → 应判满分
		"q1": json.RawMessage(`{"blanks":["n ** 2"]}`),
		// q2 只对一个空，且运行输出与参考程序不同 → 保留文本匹配的半对分
		"q2": json.RawMessage(`{"blanks":["1","3"]}`),
		// q3 文本完全匹配 → 直接满分，不进入运行队列
		"q3": json.RawMessage(`{"blanks":["7"]}`),
	}
	if err := svc.StudentSaveDraft("S001", sess.ID, answers); err != nil {
		t.Fatal(err)
	}
	rev, _, err := svc.StudentSubmit("S001", sess.ID, answers, "", "")
	if err != nil {
		t.Fatal(err)
	}
	var subID int64
	if err := svc.db.QueryRow(`SELECT id FROM submissions WHERE session_id=? AND exam_no='S001'`, sess.ID).Scan(&subID); err != nil {
		t.Fatal(err)
	}
	statusOf := func(qid string) (string, float64, string, string) {
		var st, src, comment string
		var score float64
		if err := svc.db.QueryRow(`SELECT status, COALESCE(score, -1), source, COALESCE(comment,'') FROM submission_scores WHERE submission_id=? AND question_id=?`, subID, qid).
			Scan(&st, &score, &src, &comment); err != nil {
			t.Fatalf("load score %s: %v", qid, err)
		}
		return st, score, src, comment
	}
	if st, _, _, _ := statusOf("q1"); st != "pending_run" {
		t.Fatalf("q1 should be pending_run, got %s", st)
	}
	if st, sc, _, _ := statusOf("q3"); st != "auto" || sc != 10 {
		t.Fatalf("q3 should be auto full score, got %s %v", st, sc)
	}
	// 模拟后台 worker 执行排队任务
	svc.processRun(runJob{SubmissionID: subID, QuestionID: "q1", Revision: rev})
	svc.processRun(runJob{SubmissionID: subID, QuestionID: "q2", Revision: rev})

	if st, sc, src, _ := statusOf("q1"); st != "auto" || sc != 10 || src != "run_ok" {
		t.Fatalf("q1 equivalent expression should get full score by run, got status=%s score=%v source=%s", st, sc, src)
	}
	if st, sc, src, _ := statusOf("q2"); st != "auto" || sc != 5 || src != "objective" {
		t.Fatalf("q2 output mismatch should fall back to exact partial score, got status=%s score=%v source=%s", st, sc, src)
	}
	var gs string
	var total float64
	if err := svc.db.QueryRow(`SELECT grading_status, total_score FROM submissions WHERE id=?`, subID).Scan(&gs, &total); err != nil {
		t.Fatal(err)
	}
	if gs != "graded" || total != 25 {
		t.Fatalf("submission should be graded with total 25, got %s %v", gs, total)
	}
}

func TestNormalizeRunOutput(t *testing.T) {
	if got := normalizeRunOutput("a  \r\nb\r\n\r\n"); got != "a\nb" {
		t.Fatalf("unexpected normalize: %q", got)
	}
	if normalizeRunOutput("16\n") != normalizeRunOutput("16") {
		t.Fatal("trailing newline should be ignored")
	}
	if normalizeRunOutput("16") == normalizeRunOutput("17") {
		t.Fatal("different outputs should not match")
	}
}
