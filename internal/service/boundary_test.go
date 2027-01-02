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
	student, _ := svc.StudentGetExam("S002")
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
	if _, err := svc.fetchCenterAnswers("exam", "v1", "t1"); err == nil || !strings.Contains(err.Error(), "未发布") {
		t.Fatalf("answer error=%v", err)
	}
}

func TestCenterCodesSharedAcrossRooms(t *testing.T) {
	code := "abcd1234"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/rosters/login-codes" || r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(403)
			return
		}
		var in struct{ School, Reset string }
		if json.NewDecoder(r.Body).Decode(&in) != nil || in.School != "A" {
			w.WriteHeader(400)
			return
		}
		if in.Reset == "S001" {
			code = "1122abcd"
		}
		json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"codes": map[string]string{"S001": code}}})
	}))
	defer server.Close()
	a, _ := newSessionTestService(t)
	b, _ := newSessionTestService(t)
	sel := CenterSelection{Students: []CenterStudentOption{{ExamNo: "S001", Name: "张三"}}}
	for _, s := range []*Service{a, b} {
		if err := s.UpdateGeneralSettings("", "A", ""); err != nil {
			t.Fatal(err)
		}
		if err := s.SaveReportConfig(ReportConfig{URL: server.URL + "/api/report", School: "A", Token: "tok"}, "admin"); err != nil {
			t.Fatal(err)
		}
		if n, _, err := s.ConfirmCenterSelection(sel); err != nil || n != 1 {
			t.Fatal(n, err)
		}
		if studentLoginCode(t, s, "S001") != "abcd1234" {
			t.Fatal("ignored code issued by center")
		}
	}
	tok, _, err := b.StudentLogin("S001", "abcd1234", "ip")
	if err != nil {
		t.Fatal(err)
	}
	if v, err := a.ResetStudentLoginCode("S001"); err != nil || v != "1122abcd" {
		t.Fatal("reset not synchronized", err)
	}
	if err = b.syncLoginCodes(); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := b.GetSession("student", tok); ok {
		t.Fatal("old remote session still valid")
	}
	if _, _, err = b.StudentLogin("S001", "1122abcd", "ip"); err != nil {
		t.Fatal(err)
	}
	server.Close()
	if _, _, err = b.ConfirmCenterSelection(sel); err == nil {
		t.Fatal("silent fallback to local codes")
	}
	if _, _, err = b.StudentLogin("S001", "1122abcd", "ip"); err != nil {
		t.Fatal("cannot use cached code offline", err)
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
	if view, err := s.StudentGetExam("S001"); err != nil || view.DraftSeq != 2 {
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
