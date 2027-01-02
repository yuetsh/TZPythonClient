package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tzpython"
	"tzpython/internal/model"
	"tzpython/internal/service"
	"tzpython/internal/store"
)

func TestLateSubmissionBelongsOnlyToNamedSession(t *testing.T) {
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "exam.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = store.Migrate(db, tzpython.MigrationsFS); err != nil {
		t.Fatal(err)
	}
	svc := service.New(db, dir, "test", nil)
	if err = svc.SaveStudent(service.StudentInput{ExamNo: "001", Name: "考生"}); err != nil {
		t.Fatal(err)
	}
	token, err := svc.CreateSession("student", "001", "", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	handler := New(svc, "test", nil).Handler()
	create := func(title string, from, to time.Time) string {
		e, err := svc.SaveExam(service.ExamInput{Title: title, DurationMin: 20, Paper: model.Paper{Questions: []model.Question{{ID: "q1", Type: "judge", Score: 1, Stem: "判断", Answer: json.RawMessage("true")}}}}, "admin")
		if err != nil {
			t.Fatal(err)
		}
		ss, err := svc.CreateExamSession(service.SessionInput{ExamID: e.ID, StartAt: from.Format(time.RFC3339), EndAt: to.Format(time.RFC3339), StudentExamNos: []string{"001"}}, "admin")
		if err != nil {
			t.Fatal(err)
		}
		return ss.ID
	}
	cut := time.Now().UTC().Add(-5 * time.Second)
	first := create("第一场", cut.Add(-time.Hour), cut)
	second := create("第二场", cut, cut.Add(time.Hour))
	send := func(method, path, id string, want int) {
		t.Helper()
		payload := map[string]any{"session_id": id, "answers": map[string]any{"q1": map[string]bool{"bool": true}}}
		if path == "confirm" {
			path = "submit"
			delete(payload, "answers")
			payload["closing_only"] = true
		}
		body, _ := json.Marshal(payload)
		req := httptest.NewRequest(method, "/api/student/"+path, strings.NewReader(string(body)))
		req.AddCookie(&http.Cookie{Name: studentCookie, Value: token})
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Errorf("%s %s got %d %s want %d", path, id, rec.Code, rec.Body.String(), want)
		}
	}
	send("PUT", "answers", first, 400)
	send("PUT", "answers", "", 400)
	send("POST", "submit", "", 400)
	send("POST", "submit", "unknown", 400)
	send("POST", "submit", first, 400)
	send("POST", "confirm", second, 400) // 教师机仍在计时，拒绝提前自动交卷
	send("POST", "confirm", first, 200)
	var id string
	if err := db.QueryRow("SELECT session_id FROM submissions WHERE status='submitted'").Scan(&id); err != nil || id != first {
		t.Fatalf("late submit went to %q, want %q, err=%v", id, first, err)
	}
	send("PUT", "answers", second, 200)
	send("POST", "submit", second, 200)
}
