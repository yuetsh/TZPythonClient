package service

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"tzpython/internal/model"
)

func TestProgramOJTestCasesGrading(t *testing.T) {
	svc, roomID := newSessionTestService(t)
	svc.RefreshPython()
	if p, err := svc.PythonPath(); err != nil || p == "" {
		t.Skipf("Python 不可用，跳过程序题 OJ 判分测试: %v", err)
	}
	paper := model.Paper{Questions: []model.Question{
		{
			ID: "q1", Type: "program", Stem: "<p>平方</p>", Score: 20, Language: "python", TimeLimitMS: 2000,
			TestCases: []model.TestCase{
				{Input: "2\n", Output: "4\n"},
				{Input: "3\n", Output: "9"},
			},
		},
	}}
	exam, err := svc.SaveExam(ExamInput{Title: "程序题 OJ 判分", DurationMin: 60, Paper: paper}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	sess, err := svc.CreateExamSession(SessionInput{
		ExamID: exam.ID, RoomID: roomID("303"), Name: "判分场",
		StartAt: fmtTime(now.Add(-1 * time.Minute)), EndAt: fmtTime(now.Add(30 * time.Minute)),
		StudentExamNos: []string{"S001", "S002", "S003"},
	}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		examNo string
		code   string
		score  float64
		source string
		status string
		part   string
	}{
		{"S001", "print(int(input()) ** 2)", 20, "run_ok", "success", "通过全部 2 个测试用例"},
		{"S002", "print(int(input()) * 2)", 10, "run_partial", "wrong_answer", "通过 1/2 个测试用例"},
		{"S003", "print(42)", 0, "run_fail", "wrong_answer", "通过 0/2 个测试用例"},
	}
	for _, c := range cases {
		answers := map[string]json.RawMessage{"q1": json.RawMessage(`{"code":` + mustJSON(t, c.code) + `}`)}
		if err := svc.StudentSaveDraft(c.examNo, sess.ID, answers); err != nil {
			t.Fatal(err)
		}
		rev, _, err := svc.StudentSubmit(c.examNo, sess.ID, answers, "", "")
		if err != nil {
			t.Fatal(err)
		}
		var subID int64
		if err := svc.db.QueryRow(`SELECT id FROM submissions WHERE session_id=? AND exam_no=?`, sess.ID, c.examNo).Scan(&subID); err != nil {
			t.Fatal(err)
		}
		svc.processRun(runJob{SubmissionID: subID, QuestionID: "q1", Revision: rev})
		var status, source, comment string
		var score float64
		if err := svc.db.QueryRow(`SELECT status, score, source, comment FROM submission_scores WHERE submission_id=? AND question_id='q1'`, subID).
			Scan(&status, &score, &source, &comment); err != nil {
			t.Fatal(err)
		}
		if status != "graded" || score != c.score || source != c.source || !strings.Contains(comment, c.part) {
			t.Fatalf("%s: got status=%s score=%v source=%s comment=%q, want %s %v %s %q", c.examNo, status, score, source, comment, status, c.score, c.source, c.part)
		}
		var runStatus string
		if err := svc.db.QueryRow(`SELECT run_status FROM program_runs WHERE submission_id=? AND question_id='q1'`, subID).Scan(&runStatus); err != nil {
			t.Fatal(err)
		}
		if runStatus != c.status {
			t.Fatalf("%s: run_status=%s want %s", c.examNo, runStatus, c.status)
		}
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestProgramRequiresTestCases(t *testing.T) {
	svc, _ := newSessionTestService(t)
	bad := []model.Question{
		{ID: "q1", Type: "program", Stem: "<p>x</p>", Score: 10, Language: "python"},
		{ID: "q1", Type: "program", Stem: "<p>x</p>", Score: 10, Language: "python", TestCases: []model.TestCase{{Input: " ", Output: "\n"}}},
	}
	for i, q := range bad {
		_, err := svc.SaveExam(ExamInput{Title: "无有效测试用例", DurationMin: 60, Paper: model.Paper{Questions: []model.Question{q}}}, "admin")
		if err == nil {
			t.Fatalf("case %d: expected validation error", i)
		}
	}
}
