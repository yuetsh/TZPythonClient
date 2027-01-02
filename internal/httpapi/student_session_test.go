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

func TestStudentLoginByNameAndScopedOptions(t *testing.T) {
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "exam.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := store.Migrate(db, tzpython.MigrationsFS); err != nil {
		t.Fatal(err)
	}
	svc := service.New(db, dir, "test", nil)
	rows := []service.ImportRow{
		{ExamNo: "001", Name: "张三", ClassName: "一班"},
		{ExamNo: "002", Name: "张三", ClassName: "一班"},
		{ExamNo: "003", Name: "王五", ClassName: "二班"},
		{ExamNo: "004", Name: "李四", ClassName: "二班"},
		{ExamNo: "005", Name: "安明", ClassName: "一班"},
	}
	if n, _, err := svc.ImportStudents(rows, false); err != nil || n != len(rows) {
		t.Fatal(n, err)
	}
	handler := New(svc, "test", nil).Handler()
	options := func(want string) {
		t.Helper()
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest("GET", "/api/student/students", nil))
		var out struct{ Data []map[string]string }
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &out) != nil || out.Data == nil {
			t.Errorf("options: %d %s", rec.Code, rec.Body.String())
			return
		}
		got, _ := json.Marshal(out.Data)
		if string(got) != want {
			t.Errorf("public login options = %s, want %s", got, want)
		}
	}
	options("[]")
	exam, err := svc.SaveExam(service.ExamInput{Title: "登录测试", DurationMin: 30, Paper: model.Paper{Questions: []model.Question{{ID: "q", Type: "judge", Score: 1, Stem: "判断", Answer: json.RawMessage("true")}}}}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	create := func(start time.Time, nos ...string) string {
		t.Helper()
		ss, err := svc.CreateExamSession(service.SessionInput{ExamID: exam.ID, StartAt: start.Format(time.RFC3339), EndAt: start.Add(30 * time.Minute).Format(time.RFC3339), StudentExamNos: nos}, "admin")
		if err != nil {
			t.Fatal(err)
		}
		return ss.ID
	}
	create(now.Add(time.Hour), "003")
	options(`[{"class_name":"二班","name":"王五"}]`)
	running := create(now.Add(-time.Minute), "001", "002", "004", "005")
	if _, err := db.Exec("UPDATE students SET status='disabled' WHERE exam_no='004'"); err != nil {
		t.Fatal(err)
	}
	// 按准考证号排序（001 张三在 005 安明之前），与后台学生名单一致
	options(`[{"class_name":"一班","name":"张三"},{"class_name":"一班","name":"安明"}]`)
	for _, in := range []struct{ body, wantNo string }{
		{`{"exam_no":"001","login_code":"1234abcd"}`, ""},
		{`{"name":"王五","exam_no":"001"}`, ""},
		{`{"name":"张三","exam_no":"001"}`, "001"},
		{`{"name":"张三","exam_no":"002"}`, "002"},
	} {
		req := httptest.NewRequest("POST", "/api/student/login", strings.NewReader(in.body))
		if in.wantNo == "001" {
			req.RemoteAddr = "10.0.0.1:1234"
		} else if in.wantNo == "002" {
			req.RemoteAddr = "10.0.0.2:1234"
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		cookies := rec.Result().Cookies()
		if in.wantNo == "" {
			if rec.Code != 400 || len(cookies) != 0 {
				t.Errorf("unexpected login: %d %s", rec.Code, rec.Body.String())
			}
		} else if rec.Code != 200 || len(cookies) != 1 {
			t.Errorf("failed login: %d %s", rec.Code, rec.Body.String())
		} else if no, _, valid := svc.GetSession("student", cookies[0].Value); !valid || no != in.wantNo {
			t.Errorf("wrong student: %s, want %s", no, in.wantNo)
		}
	}
	if err := svc.EndExamSession(running, "admin", false); err != nil {
		t.Fatal(err)
	}
	options(`[{"class_name":"二班","name":"王五"}]`)
}
