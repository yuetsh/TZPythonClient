package service

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"tzpython/internal/model"
)

func TestRetryGradingOnlyFailedTasks(t *testing.T) {
	s, room := newSessionTestService(t)
	paper := model.Paper{Questions: []model.Question{
		{ID: "a", Type: "program", Stem: "输出 2", Score: 10, Language: "python", TestCases: []model.TestCase{{Output: "2"}}},
		{ID: "b", Type: "blank", Stem: "填空", Score: 5, CodeTemplate: "print({{1}})", Blanks: []model.BlankSpec{{Accept: []string{"2"}}}},
		{ID: "c", Type: "judge", Stem: "1+1=2", Score: 5, Answer: json.RawMessage("true")},
	}}
	exam, err := s.SaveExam(ExamInput{Title: "测试", DurationMin: 30, Paper: paper}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	sess, err := s.CreateExamSession(SessionInput{ExamID: exam.ID, RoomID: room("303"), StartAt: fmtTime(now.Add(-time.Minute)), EndAt: fmtTime(now.Add(time.Hour)), StudentExamNos: []string{"S001"}}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	s.SetPython("", errors.New("missing"))
	answers := map[string]json.RawMessage{
		"a": json.RawMessage(`{"code":"print(2)"}`),
		"b": json.RawMessage(`{"blanks":["1+1"]}`),
		"c": json.RawMessage(`{"bool":true}`),
	}
	rev, _, err := s.StudentSubmit("S001", sess.ID, answers, "", "")
	if err != nil {
		t.Fatal(err)
	}
	jobs, err := s.pendingRuns(-1)
	if err != nil || len(jobs) != 2 {
		t.Fatalf("pending: %v %v", jobs, err)
	}
	id := jobs[0].SubmissionID
	for _, job := range jobs {
		s.processRun(job)
	}
	d, err := s.GetSubmissionDetail(id)
	if err != nil || d.GradingStatus != "judge_error" || d.TotalScore != nil || len(d.Scores) != 3 || d.Scores[0].Score != nil || d.Scores[1].Score != nil || d.Scores[2].Score == nil || *d.Scores[2].Score != 5 {
		t.Fatalf("system failure should not grade as zero: %+v %v", d, err)
	}
	if out, err := s.ExportJSON(exam.ID); err != nil || !strings.Contains(string(out), `"total_score": null`) {
		t.Fatalf("export: %s %v", out, err)
	}
	if list, err := s.ListSubmissions(exam.ID, "", "judge_error", ""); err != nil || len(list) != 1 {
		t.Fatalf("filter: %v %v", list, err)
	}
	center := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("ungraded submission reported")
	}))
	defer center.Close()
	if err := s.SaveReportConfig(ReportConfig{URL: center.URL, Token: "tok"}, "admin"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PushNow(); err == nil {
		t.Fatal("ungraded submission should block reporting")
	}
	s.RefreshPython()
	if _, err := s.PythonPath(); err != nil {
		t.Skip(err)
	}
	if err := s.RetryGrading(id, "admin"); err != nil {
		t.Fatal(err)
	}
	if err := s.RetryGrading(id, "admin"); err == nil {
		t.Fatal("already pending")
	}
	for _, job := range jobs {
		s.processRun(job)
	}
	retry, err := s.pendingRuns(-1)
	if err != nil || len(retry) != 2 || retry[0].Revision <= rev {
		t.Fatalf("stale job accepted: %+v %v", retry, err)
	}
	for _, job := range retry {
		s.processRun(job)
	}
	d, err = s.GetSubmissionDetail(id)
	if err != nil || d.GradingStatus != "graded" || d.TotalScore == nil || *d.TotalScore != 20 || d.Synced || len(d.Runs) != 1 {
		t.Fatalf("retry: %+v %v", d, err)
	}
	if err := s.RetryGrading(id, "admin"); err == nil {
		t.Fatal("must not retry final scores")
	}
}

func TestProgramSystemFailureVsStudentError(t *testing.T) {
	q := model.Question{Score: 10, TestCases: []model.TestCase{{Output: "2"}}}
	for _, code := range []string{"", "import os"} {
		got := gradeProgramByRun("", q, code)
		if got.SystemError || got.Score != 0 || got.Source != "run_fail" {
			t.Fatalf("student failure: %+v", got)
		}
	}
	if out := gradeProgramByRun(t.TempDir(), q, "print(2)"); !out.SystemError {
		t.Fatalf("cannot start interpreter: %+v", out)
	}
}

func TestRegradeAndStaleReport(t *testing.T) {
	s, room := newSessionTestService(t)
	exam := newTestExam(t, s, "重判")
	now := time.Now()
	session, err := s.CreateExamSession(SessionInput{ExamID: exam.ID, RoomID: room("303"), StartAt: fmtTime(now.Add(-time.Minute)), EndAt: fmtTime(now.Add(time.Hour)), StudentExamNos: []string{"S001"}}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.StudentSubmit("S001", session.ID, map[string]json.RawMessage{"q1": json.RawMessage(`{"bool":true}`)}, "", ""); err != nil {
		t.Fatal(err)
	}
	if err := s.EndExamSession(session.ID, "admin", false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`UPDATE exams SET source='center',center_paper_id='p1',center_updated_at='v1',center_paper_version='pv1' WHERE id=?`, exam.ID); err != nil {
		t.Fatal(err)
	}
	answersVersion := "pv1"
	center := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/papers/p1/answers" {
			_, _ = w.Write([]byte(`{"code":0,"data":{"paper_id":"p1","updated_at":"v1","version":"` + answersVersion + `","questions":[{"id":"q1","type":"judge","answer":false}]}}`))
			return
		}
		var batch ReportBatch
		if err := json.NewDecoder(r.Body).Decode(&batch); err != nil {
			t.Error(err)
			return
		}
		rec := batch.Records[0]
		if rec.Revision == 1 {
			if _, err := s.FetchCenterAnswers(exam.ID, "admin"); err != nil {
				t.Error(err)
			}
		} else if rec.TotalScore == nil || *rec.TotalScore != 0 {
			t.Errorf("bad resubmission: %+v", rec)
		}
		writeReceipt(w, batch)
	}))
	defer center.Close()
	if err := s.SaveReportConfig(ReportConfig{URL: center.URL + "/api/report", Token: "tok"}, "admin"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PushNow(); err == nil || !strings.Contains(err.Error(), "成绩已更新") {
		t.Fatalf("old receipt should not mark synced: %v", err)
	}
	if n, err := s.PushNow(); err != nil || n != 1 {
		t.Fatalf("repush: %d %v", n, err)
	}
	// updated_at 相同但试卷内容版本不一致时也必须拒绝
	answersVersion = "pv9"
	if _, err := s.FetchCenterAnswers(exam.ID, "admin"); err == nil || !strings.Contains(err.Error(), "版本") {
		t.Fatalf("mismatched content version accepted: %v", err)
	}
	answersVersion = "pv2"
	if _, err := s.db.Exec(`UPDATE exams SET center_updated_at='v2'`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FetchCenterAnswers(exam.ID, "admin"); err == nil || !strings.Contains(err.Error(), "更新时间") {
		t.Fatalf("mismatched version accepted: %v", err)
	}
	if n, err := s.PushNow(); err != nil || n != 0 {
		t.Fatalf("duplicate: %d %v", n, err)
	}
}
