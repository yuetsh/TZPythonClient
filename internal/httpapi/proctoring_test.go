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
	"tzpython/internal/auth"
	"tzpython/internal/model"
	"tzpython/internal/service"
	"tzpython/internal/store"
)

func TestSessionMonitorAndUnbindEndpoints(t *testing.T) {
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
	if _, _, err := svc.ImportStudents([]service.ImportRow{
		{ExamNo: "S001", Name: "张三", ClassName: "一班"},
		{ExamNo: "S002", Name: "李四", ClassName: "一班"},
	}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SetupAdmin("admin", "secret123"); err != nil {
		t.Fatal(err)
	}
	adminToken, err := svc.CreateSession("admin", "admin", "", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	exam, err := svc.SaveExam(service.ExamInput{Title: "监考测试", DurationMin: 30, Paper: model.Paper{Questions: []model.Question{{ID: "q1", Type: "judge", Score: 1, Stem: "判断", Answer: json.RawMessage("true")}}}}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	sess, err := svc.CreateExamSession(service.SessionInput{
		ExamID: exam.ID, Name: "第一场",
		StartAt: now.Add(-time.Minute).Format(time.RFC3339), EndAt: now.Add(30 * time.Minute).Format(time.RFC3339),
		StudentExamNos: []string{"S001", "S002"},
	}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	handler := New(svc, "test", nil).Handler()

	login := func(body, remote string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/api/student/login", strings.NewReader(body))
		req.RemoteAddr = remote
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	if rec := login(`{"name":"张三","exam_no":"S001"}`, "10.0.0.1:1234"); rec.Code != 200 {
		t.Fatalf("student login failed: %d %s", rec.Code, rec.Body.String())
	}
	if rec := login(`{"name":"李四","exam_no":"S002"}`, "10.0.0.1:1234"); rec.Code != 400 || !strings.Contains(rec.Body.String(), "机位") {
		t.Fatalf("occupied machine login should fail: %d %s", rec.Code, rec.Body.String())
	}

	adminReq := func(method, path string, withCSRF bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, nil)
		req.AddCookie(&http.Cookie{Name: adminCookie, Value: adminToken})
		if withCSRF {
			req.Header.Set("X-CSRF-Token", auth.CSRFForToken(adminToken))
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	rec := adminReq("GET", "/api/admin/sessions/"+sess.ID+"/monitor", false)
	if rec.Code != 200 {
		t.Fatalf("monitor failed: %d %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Data service.SessionMonitor `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Data.BoundCount != 1 || resp.Data.OnlineCount != 1 || len(resp.Data.Students) != 2 {
		t.Fatalf("monitor = %+v", resp.Data)
	}
	foundReject := false
	for _, ev := range resp.Data.Events {
		if ev.ExamNo == "S002" && ev.Result == "reject" {
			foundReject = true
		}
	}
	if !foundReject {
		t.Fatalf("monitor events missing reject: %+v", resp.Data.Events)
	}

	if rec := adminReq("DELETE", "/api/admin/sessions/"+sess.ID+"/bindings/S001", false); rec.Code != 403 {
		t.Fatalf("unbind without CSRF should be 403, got %d", rec.Code)
	}
	if rec := adminReq("DELETE", "/api/admin/sessions/"+sess.ID+"/bindings/S001", true); rec.Code != 200 {
		t.Fatalf("unbind failed: %d %s", rec.Code, rec.Body.String())
	}
	rec = adminReq("GET", "/api/admin/sessions/"+sess.ID+"/monitor", false)
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Data.BoundCount != 0 || resp.Data.OnlineCount != 0 {
		t.Fatalf("monitor after unbind = %+v", resp.Data)
	}
	if rec := login(`{"name":"张三","exam_no":"S001"}`, "10.0.0.2:1234"); rec.Code != 200 {
		t.Fatalf("login from new machine after unbind failed: %d %s", rec.Code, rec.Body.String())
	}
}
