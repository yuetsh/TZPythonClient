package service

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"tzpython/internal/model"
)

func newRunTestService(t *testing.T) *Service {
	t.Helper()
	svc, roomID := newSessionTestService(t)
	svc.RefreshPython()
	if p, err := svc.PythonPath(); err != nil || p == "" {
		t.Fatalf("内置 Python 初始化失败: %v", err)
	}
	paper := model.Paper{Questions: []model.Question{
		{
			ID: "q1", Type: "program", Stem: "<p>编程题</p>", Score: 30,
			Language: "python", TestCases: []model.TestCase{{Input: "3\n4\n", Output: "7\n"}}, TimeLimitMS: 2000,
			Reference: "print(int(input()) + int(input()))",
		},
		{
			ID: "q2", Type: "blank", Stem: "<p>代码填空</p>", Score: 10,
			CodeTemplate: "print({{1}} + {{2}})",
			Blanks:       []model.BlankSpec{{Accept: []string{"3"}}, {Accept: []string{"4"}}},
		},
		{
			ID: "q3", Type: "judge", Stem: "<p>1+1=2</p>", Score: 5, Answer: json.RawMessage(`true`),
		},
	}}
	exam, err := svc.SaveExam(ExamInput{Title: "试运行试卷", DurationMin: 60, Paper: paper}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if _, err := svc.CreateExamSession(SessionInput{
		ExamID: exam.ID, RoomID: roomID("303"), Name: "试运行场",
		StartAt: fmtTime(now.Add(-1 * time.Minute)), EndAt: fmtTime(now.Add(30 * time.Minute)),
		StudentExamNos: []string{"S001"},
	}, "admin"); err != nil {
		t.Fatal(err)
	}
	_ = exam
	return svc
}

func TestRunStudentCodeProgramAndBlank(t *testing.T) {
	svc := newRunTestService(t)

	res, err := svc.RunStudentCode("S001", svc.CurrentSession().ID, "q1", "a = int(input())\nb = int(input())\nprint(a + b)", nil, "3\n4\n")
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != "success" || strings.TrimSpace(res.Stdout) != "7" {
		t.Fatalf("program run unexpected: %+v", res)
	}

	res, err = svc.RunStudentCode("S001", svc.CurrentSession().ID, "q1", "import sys\nprint(len(sys.stdin.read()))", nil, "")
	if err != nil || strings.TrimSpace(res.Stdout) != "0" {
		t.Fatalf("trial should not receive hidden input: %+v %v", res, err)
	}
	// 运行失败信息应返回给前端
	res, err = svc.RunStudentCode("S001", svc.CurrentSession().ID, "q1", "raise ValueError('boom')", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != "failed" || !strings.Contains(res.Stderr, "boom") {
		t.Fatalf("program failure unexpected: %+v", res)
	}

	// 代码填空：将空格代入模板后运行
	res, err = svc.RunStudentCode("S001", svc.CurrentSession().ID, "q2", "", []string{"10", "20"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != "success" || strings.TrimSpace(res.Stdout) != "30" {
		t.Fatalf("blank run unexpected: %+v", res)
	}

	// 学生自填测试输入（stdin）用于 input()
	res, err = svc.RunStudentCode("S001", svc.CurrentSession().ID, "q2", "", []string{"2", "int(input())"}, "4\n")
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != "success" || strings.TrimSpace(res.Stdout) != "6" {
		t.Fatalf("blank run with input unexpected: %+v", res)
	}
	// 程序题填写测试输入时覆盖题目默认 run_input
	res, err = svc.RunStudentCode("S001", svc.CurrentSession().ID, "q1", "a = int(input())\nb = int(input())\nprint(a * b)", nil, "5\n6\n")
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != "success" || strings.TrimSpace(res.Stdout) != "30" {
		t.Fatalf("program run with custom input unexpected: %+v", res)
	}

	// 未填写任何空格时拒绝
	if _, err := svc.RunStudentCode("S001", svc.CurrentSession().ID, "q2", "", []string{"", "  "}, ""); err == nil {
		t.Fatal("expected error for empty blanks")
	}

	// 不支持试运行的题型
	if _, err := svc.RunStudentCode("S001", svc.CurrentSession().ID, "q3", "", nil, ""); err == nil {
		t.Fatal("expected error for judge question")
	}
	// 题目不存在
	if _, err := svc.RunStudentCode("S001", svc.CurrentSession().ID, "nope", "print(1)", nil, ""); err == nil {
		t.Fatal("expected error for unknown question")
	}
	// 空代码
	if _, err := svc.RunStudentCode("S001", svc.CurrentSession().ID, "q1", "   ", nil, ""); err == nil {
		t.Fatal("expected error for empty code")
	}
}

func TestRunStudentCodeRequiresRunningAndUnsubmitted(t *testing.T) {
	svc := newRunTestService(t)

	// 不在名单的学生不能运行
	if _, err := svc.RunStudentCode("S002", svc.CurrentSession().ID, "q1", "print(1)", nil, ""); err == nil {
		t.Fatal("expected error for student without session")
	}

	// 提交后不能运行
	if err := svc.SaveDraftSequence("S001", svc.CurrentSession().ID, map[string]json.RawMessage{"q1": json.RawMessage(`{"code":"print(1)"}`)}, 1); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.StudentSubmit("S001", svc.CurrentSession().ID, nil, "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RunStudentCode("S001", svc.CurrentSession().ID, "q1", "print(1)", nil, ""); err == nil || !strings.Contains(err.Error(), "已提交") {
		t.Fatalf("expected submitted error, got %v", err)
	}

	// 考试结束后不能运行
	svc2, roomID := newSessionTestService(t)
	svc2.RefreshPython()
	if p, err := svc2.PythonPath(); err != nil || p == "" {
		t.Fatalf("内置 Python 初始化失败: %v", err)
	}
	exam2, err := svc2.SaveExam(ExamInput{
		Title: "已结束试卷", DurationMin: 60,
		Paper: model.Paper{Questions: []model.Question{{ID: "q1", Type: "program", Stem: "<p>p</p>", Score: 10, Language: "python", TestCases: []model.TestCase{{Input: "1\n", Output: "1\n"}}}}},
	}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	future := time.Now().UTC().Add(2 * time.Hour)
	sess, err := svc2.CreateExamSession(SessionInput{
		ExamID: exam2.ID, RoomID: roomID("303"), Name: "未来场",
		StartAt: fmtTime(future), EndAt: fmtTime(future.Add(30 * time.Minute)),
		StudentExamNos: []string{"S001"},
	}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc2.RunStudentCode("S001", sess.ID, "q1", "print(1)", nil, ""); err == nil || !strings.Contains(err.Error(), "未在进行中") {
		t.Fatalf("expected not running error, got %v", err)
	}
	if _, err := svc2.db.Exec(`UPDATE exam_sessions SET status='ended' WHERE id=?`, sess.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc2.RunStudentCode("S001", sess.ID, "q1", "print(1)", nil, ""); err == nil || !strings.Contains(err.Error(), "未在进行中") {
		t.Fatalf("expected not running error after end, got %v", err)
	}
}

// 在排队完成和读取试卷之间结束该场，过期请求不应再执行。
func TestRunCodeChecksSessionAfterWaiting(t *testing.T) {
	s := newRunTestService(t)
	id := s.CurrentSession().ID
	held := holdPythonCapacity(t, s)
	defer func() { releasePythonCapacity(s, held) }()
	done := make(chan error, 1)
	go func() {
		_, err := s.RunStudentCode("S001", id, "q1", "print(7)", nil, "")
		done <- err
	}()
	waitTrialState(t, s, "S001", "queued")
	_, err := s.db.Exec(`UPDATE exam_sessions SET status='ended' WHERE id=?`, id)
	if err != nil {
		t.Fatal(err)
	}
	releasePythonCapacity(s, held)
	held = nil
	if err = <-done; err == nil {
		t.Fatal("ran after close")
	}
}

func TestRunCodeRejectsConcurrentStudentRunAndReportsQueue(t *testing.T) {
	s := newRunTestService(t)
	id := s.CurrentSession().ID
	held := holdPythonCapacity(t, s)
	defer func() { releasePythonCapacity(s, held) }()
	done := make(chan error, 1)
	go func() {
		_, err := s.RunStudentCode("S001", id, "q1", "print(7)", nil, "")
		done <- err
	}()
	waitTrialState(t, s, "S001", "queued")

	status := s.StudentRunStatus("S001")
	if status.State != "queued" || status.Position != 1 || status.Queue.TrialQueued < 1 {
		t.Fatalf("queue status = %+v", status)
	}
	if _, err := s.RunStudentCode("S001", id, "q1", "print(8)", nil, ""); err == nil || !strings.Contains(err.Error(), "已有试运行") {
		t.Fatalf("second run should be rejected, got %v", err)
	}

	releasePythonCapacity(s, held)
	held = nil
	if err := <-done; err != nil {
		t.Fatalf("queued run failed: %v", err)
	}
	if status := s.StudentRunStatus("S001"); status.State != "idle" {
		t.Fatalf("completed run state = %+v", status)
	}
}

func holdPythonCapacity(t *testing.T, s *Service) []*pythonTicket {
	t.Helper()
	held := make([]*pythonTicket, 0, s.python.capacity())
	for i := 0; i < s.python.capacity(); i++ {
		ticket, ok := s.python.acquire(context.Background(), false, "")
		if !ok {
			t.Fatal("failed to hold Python capacity")
		}
		held = append(held, ticket)
	}
	return held
}

func releasePythonCapacity(s *Service, held []*pythonTicket) {
	for _, ticket := range held {
		s.python.release(ticket)
	}
}

func waitTrialState(t *testing.T, s *Service, examNo, want string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		state, _ := s.python.trialStatus(examNo)
		if state == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("trial state = %q, want %q", state, want)
		}
		time.Sleep(5 * time.Millisecond)
	}
}
