package service

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestClosingSessionBlocksAnswersAndReport(t *testing.T) {
	svc, room := newSessionTestService(t)
	e := newTestExam(t, svc, "宽限期")
	now := time.Now()
	ss, err := svc.CreateExamSession(SessionInput{ExamID: e.ID, RoomID: room("303"), StartAt: fmtTime(now.Add(-time.Minute)), EndAt: fmtTime(now.Add(time.Minute)), StudentExamNos: []string{"S001", "S002"}}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = svc.StudentSubmit("S001", ss.ID, nil, "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err = svc.db.Exec("UPDATE exam_sessions SET end_at=? WHERE id=?", fmtTime(now.Add(-5*time.Second)), ss.ID); err != nil {
		t.Fatal(err)
	}
	admin, _ := svc.GetExamSession(ss.ID)
	student, _ := svc.StudentGetExamForSession("S002", ss.ID)
	if admin.Status != "closing" || student.Status != "closing" || len(student.Questions) != 0 {
		t.Errorf("admin=%s student=%s, questions=%d", admin.Status, student.Status, len(student.Questions))
	}
	if allowed, _ := svc.centerAnswersAllowedLocked(e.ID); allowed {
		t.Error("answers available during grace")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("early report reached center") }))
	defer server.Close()
	if err = svc.SaveReportConfig(ReportConfig{URL: server.URL, Token: "tok"}, "admin"); err != nil {
		t.Fatal(err)
	}
	if _, err = svc.PushNow(); err == nil {
		t.Error("reported during grace period")
	}
}

func TestClosingSessionCannotLoseUnsubmittedExam(t *testing.T) {
	s, room := newSessionTestService(t)
	e := newTestExam(t, s, "收卷中")
	now := time.Now()
	ss, err := s.CreateExamSession(SessionInput{ExamID: e.ID, RoomID: room("303"), StartAt: fmtTime(now.Add(-time.Minute)), EndAt: fmtTime(now.Add(-time.Second)), StudentExamNos: []string{"S001"}}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	if err = s.DeleteExam(e.ID, "admin"); err == nil {
		t.Fatal("deleted paper before last submission")
	}
	if _, _, err = s.StudentSubmit("S001", ss.ID, nil, "", ""); err != nil {
		t.Fatal(err)
	}
}

func TestReportRejectsIgnoredAndInvalidReceipts(t *testing.T) {
	svc, room := newSessionTestService(t)
	e := newTestExam(t, svc, "回执")
	now := time.Now()
	ss, err := svc.CreateExamSession(SessionInput{ExamID: e.ID, RoomID: room("303"), StartAt: fmtTime(now.Add(-time.Minute)), EndAt: fmtTime(now.Add(time.Minute)), StudentExamNos: []string{"S001"}}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = svc.StudentSubmit("S001", ss.ID, nil, "", ""); err != nil {
		t.Fatal(err)
	}
	if err = svc.EndExamSession(ss.ID, "admin", false); err != nil {
		t.Fatal(err)
	}
	for _, reply := range []string{`{"code":0,"data":{"batch_id":"BATCH","received":1,"ignored":1,"duplicates":0}}`, `{"code":0,"data":{"batch_id":"BATCH","received":1,"ignored":1}}`, `{"code":0,"data":{"batch_id":"other","received":1,"inserted":1}}`, `{"code":0}`, "invalid"} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var b ReportBatch
			if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
				t.Error(err)
			}
			w.Write([]byte(strings.ReplaceAll(reply, "BATCH", b.BatchID)))
		}))
		if err := svc.SaveReportConfig(ReportConfig{URL: server.URL, Token: "tok"}, "admin"); err != nil {
			t.Fatal(err)
		}
		n, err := svc.PushNow()
		server.Close()
		var synced int
		if qerr := svc.db.QueryRow("SELECT synced FROM submissions").Scan(&synced); qerr != nil {
			t.Fatal(qerr)
		}
		if n != 0 || err == nil || synced != 0 {
			t.Fatalf("false success for %s, pushed=%d synced=%d err=%v", reply, n, synced, err)
		}
	}
}

func TestReportStemPreservesPython(t *testing.T) {
	if got := reportPlainStem("<pre>    print(42)</pre><p>继续</p>"); got != "    print(42)\n继续" {
		t.Errorf("lost leading indent or block: %q", got)
	}
	got := reportPlainStem("<pre><code>if x &lt; 3:\n    print(&quot;ok&quot;)\n\nprint(2)</code></pre>")
	if got != "if x < 3:\n    print(\"ok\")\n\nprint(2)" {
		t.Fatalf("stem=%q", got)
	}
}

func TestUnreleasedAnswerMessage(t *testing.T) {
	svc, _ := newSessionTestService(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(403)
		w.Write([]byte(`{"message":"数据中心尚未发布该试卷的答案"}`))
	}))
	defer srv.Close()
	if err := svc.SaveReportConfig(ReportConfig{URL: srv.URL, Token: "tok"}, "admin"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.fetchCenterAnswers("exam"); err == nil || !strings.Contains(err.Error(), "未发布") {
		t.Fatalf("answer error=%v", err)
	}
}

func TestConfirmCenterSelectionUsesLocalNamesOffline(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request during roster confirmation: %s", r.URL.Path)
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()
	s, room := newSessionTestService(t)
	if err := s.UpdateGeneralSettings("", "A"); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveReportConfig(ReportConfig{URL: server.URL + "/api/report", School: "A", Token: "tok"}, "admin"); err != nil {
		t.Fatal(err)
	}
	sel := CenterSelection{Students: []CenterStudentOption{{ExamNo: "S001", Name: "张三"}}}
	if n, _, err := s.ConfirmCenterSelection(sel); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	exam := newTestExam(t, s, "改名测试")
	nowT := time.Now().UTC()
	if _, err := s.CreateExamSession(SessionInput{ExamID: exam.ID, RoomID: room("303"), StartAt: fmtTime(nowT.Add(-time.Minute)), EndAt: fmtTime(nowT.Add(30 * time.Minute)), StudentExamNos: []string{"S001"}}, "admin"); err != nil {
		t.Fatal(err)
	}
	token, _, err := s.StudentLogin("S001", "张三", "ip")
	if err != nil {
		t.Fatal(err)
	}
	sel.Students[0].Name = "张小三"
	if n, _, err := s.ConfirmCenterSelection(sel); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	if _, _, ok := s.GetSession("student", token); ok {
		t.Fatal("old login survived a change of name")
	}
	if _, _, err := s.StudentLogin("S001", "张小三", "ip"); err != nil {
		t.Fatal(err)
	}
}

func TestDeadlineFreezesLatestDraft(t *testing.T) {
	s, room := newSessionTestService(t)
	e := newTestExam(t, s, "截止收卷")
	now := time.Now()
	ss, err := s.CreateExamSession(SessionInput{ExamID: e.ID, RoomID: room("303"), StartAt: fmtTime(now.Add(-time.Minute)), EndAt: fmtTime(now.Add(time.Minute)), StudentExamNos: []string{"S001"}}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	before := map[string]json.RawMessage{"q1": json.RawMessage(`{"bool":false}`)}
	final := map[string]json.RawMessage{"q1": json.RawMessage(`{"bool":true}`)}
	if err = s.SaveDraftSequence("S001", ss.ID, final, 2); err != nil {
		t.Fatal(err)
	}
	if err = s.SaveDraftSequence("S001", ss.ID, before, 1); err == nil {
		t.Fatal("stale draft accepted")
	}
	if view, err := s.StudentGetExamForSession("S001", ss.ID); err != nil || view.DraftSeq != 2 {
		t.Fatal(view, err)
	}
	if _, err = s.db.Exec("UPDATE exam_sessions SET end_at=? WHERE id=?", fmtTime(now.Add(-10*time.Second)), ss.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err = s.StudentSubmit("S001", ss.ID, before, "", ""); err == nil {
		t.Fatal("new answers allowed after deadline")
	}
	if _, _, err = s.StudentSubmit("S001", ss.ID, nil, "", ""); err != nil {
		t.Fatal(err)
	}
	var score float64
	if err = s.db.QueryRow("SELECT total_score FROM submissions WHERE session_id=?", ss.ID).Scan(&score); err != nil || score != 5 {
		t.Fatal("lost final draft", score, err)
	}
}
