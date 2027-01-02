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
	const testIP = "10.0.0.1"
	token, err := svc.CreateSession("student", "001", first, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO student_login_bindings(session_id, exam_no, ip, bound_at) VALUES(?,?,?,?)`,
		first, "001", testIP, time.Now().UTC().Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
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
		req.RemoteAddr = testIP + ":1234"
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Errorf("%s %s got %d %s want %d", path, id, rec.Code, rec.Body.String(), want)
		}
	}
	send("PUT", "answers", first, 400)
	send("PUT", "answers", "", 400)
	send("POST", "submit", "", 400)
	send("POST", "submit", "unknown", 401)
	send("POST", "submit", first, 400)
	send("POST", "confirm", first, 200)
	// 第一场仍处于收卷宽限期，但旧 token 只能读取/操作第一场，不能写入第二场。
	send("PUT", "answers", second, 401)
	statusReq := httptest.NewRequest("GET", "/api/student/status", nil)
	statusReq.AddCookie(&http.Cookie{Name: studentCookie, Value: token})
	statusReq.RemoteAddr = testIP + ":1234"
	statusRec := httptest.NewRecorder()
	handler.ServeHTTP(statusRec, statusReq)
	var statusOut struct {
		Data struct {
			SessionID string `json:"session_id"`
			ExamState string `json:"exam_status"`
		} `json:"data"`
	}
	if statusRec.Code != 200 || json.Unmarshal(statusRec.Body.Bytes(), &statusOut) != nil ||
		statusOut.Data.SessionID != first {
		t.Fatalf("old session status = %d %s, want session %q", statusRec.Code, statusRec.Body.String(), first)
	}
	// 进入第二场需要重新登录取得新 token。
	token, _, err = svc.StudentLogin("001", "考生", testIP)
	if err != nil {
		t.Fatal(err)
	}
	send("POST", "confirm", second, 400) // 教师机仍在计时，拒绝提前自动交卷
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
		{`{"exam_no":"001"}`, ""},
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

func TestStudentRunStatusEndpoint(t *testing.T) {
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
	if _, _, err := svc.ImportStudents([]service.ImportRow{{ExamNo: "S001", Name: "张三", ClassName: "一班"}}, false); err != nil {
		t.Fatal(err)
	}
	exam, err := svc.SaveExam(service.ExamInput{Title: "试运行状态", DurationMin: 30, Paper: model.Paper{Questions: []model.Question{
		{ID: "q1", Type: "judge", Score: 1, Stem: "判断", Answer: json.RawMessage("true")},
	}}}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	sess, err := svc.CreateExamSession(service.SessionInput{
		ExamID: exam.ID, Name: "第一场",
		StartAt: now.Add(-time.Minute).Format(time.RFC3339), EndAt: now.Add(30 * time.Minute).Format(time.RFC3339),
		StudentExamNos: []string{"S001"},
	}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	handler := New(svc, "test", nil).Handler()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/student/login", strings.NewReader(`{"name":"张三","exam_no":"S001"}`))
	req.RemoteAddr = "10.0.0.1:1234"
	handler.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("login: %d %s", rec.Code, rec.Body.String())
	}
	var token string
	for _, c := range rec.Result().Cookies() {
		if c.Name == studentCookie {
			token = c.Value
		}
	}
	if token == "" {
		t.Fatal("missing student cookie")
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("GET", "/api/student/run-status", nil)
	req.AddCookie(&http.Cookie{Name: studentCookie, Value: token})
	req.RemoteAddr = "10.0.0.1:1234"
	handler.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("run-status: %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Data service.StudentRunStatus `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Data.State != "idle" || out.Data.Position != 0 || out.Data.Queue.Capacity < 2 || out.Data.Queue.Running != 0 {
		t.Fatalf("run-status = %+v", out.Data)
	}
	if sess.ID == "" {
		t.Fatal("missing session")
	}
}

func TestStudentSessionRejectsIPChangeAndScheduleEdit(t *testing.T) {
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
	for _, st := range []service.StudentInput{
		{ExamNo: "S001", Name: "张三"},
		{ExamNo: "S002", Name: "李四"},
	} {
		if err := svc.SaveStudent(st); err != nil {
			t.Fatal(err)
		}
	}
	exam, err := svc.SaveExam(service.ExamInput{Title: "场次绑定", DurationMin: 30, Paper: model.Paper{Questions: []model.Question{{ID: "q1", Type: "judge", Score: 1, Stem: "判断", Answer: json.RawMessage("true")}}}}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if _, err := svc.CreateExamSession(service.SessionInput{
		ExamID: exam.ID, StartAt: now.Add(-time.Minute).Format(time.RFC3339), EndAt: now.Add(5 * time.Minute).Format(time.RFC3339),
		StudentExamNos: []string{"S001"},
	}, "admin"); err != nil {
		t.Fatal(err)
	}
	scheduled, err := svc.CreateExamSession(service.SessionInput{
		ExamID: exam.ID, StartAt: now.Add(10 * time.Minute).Format(time.RFC3339), EndAt: now.Add(40 * time.Minute).Format(time.RFC3339),
		StudentExamNos: []string{"S002"},
	}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	handler := New(svc, "test", nil).Handler()
	login := func(name, examNo, ip string) *http.Cookie {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"name": name, "exam_no": examNo})
		req := httptest.NewRequest("POST", "/api/student/login", strings.NewReader(string(body)))
		req.RemoteAddr = ip + ":1234"
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("student login %s status=%d %s", examNo, rec.Code, rec.Body.String())
		}
		cookies := rec.Result().Cookies()
		if len(cookies) != 1 {
			t.Fatalf("student login %s cookies=%d", examNo, len(cookies))
		}
		return cookies[0]
	}
	getExam := func(cookie *http.Cookie, ip string) int {
		t.Helper()
		req := httptest.NewRequest("GET", "/api/student/exam", nil)
		req.AddCookie(cookie)
		req.RemoteAddr = ip + ":1234"
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec.Code
	}

	cookie := login("张三", "S001", "10.0.0.1")
	if code := getExam(cookie, "10.0.0.1"); code != 200 {
		t.Fatalf("same-IP exam request status=%d, want 200", code)
	}
	if code := getExam(cookie, "10.0.0.2"); code != 401 {
		t.Fatalf("changed-IP exam request status=%d, want 401", code)
	}
	// 令牌被踢掉后，同一绑定机位重新登录仍应可用。
	cookie = login("张三", "S001", "10.0.0.1")
	if code := getExam(cookie, "10.0.0.1"); code != 200 {
		t.Fatalf("relogin after IP rejection status=%d, want 200", code)
	}

	// 修改考试场次会清掉已建立的绑定，旧令牌必须重新登录。
	cookie = login("李四", "S002", "10.0.0.3")
	if code := getExam(cookie, "10.0.0.3"); code != 200 {
		t.Fatalf("scheduled session exam request status=%d, want 200", code)
	}
	if _, err := svc.UpdateExamSession(scheduled.ID, service.SessionInput{
		StartAt: now.Add(20 * time.Minute).Format(time.RFC3339), EndAt: now.Add(50 * time.Minute).Format(time.RFC3339),
		StudentExamNos: []string{"S002"},
	}, "admin"); err != nil {
		t.Fatal(err)
	}
	if code := getExam(cookie, "10.0.0.3"); code != 401 {
		t.Fatalf("exam request after schedule edit status=%d, want 401", code)
	}
	// 重新登录后绑定新场次信息，仍可正常查看。
	cookie = login("李四", "S002", "10.0.0.3")
	if code := getExam(cookie, "10.0.0.3"); code != 200 {
		t.Fatalf("relogin after schedule edit status=%d, want 200", code)
	}
}
