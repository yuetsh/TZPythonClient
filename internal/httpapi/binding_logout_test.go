package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"tzpython"
	"tzpython/internal/auth"
	"tzpython/internal/service"
	"tzpython/internal/store"
)

func TestAdminLogoutKeepsRoomBindingAndData(t *testing.T) {
	var calls int
	var got map[string]string
	center := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/rooms/unbind" {
			http.NotFound(w, r)
			return
		}
		calls++
		_ = json.NewDecoder(r.Body).Decode(&got)
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "message": "ok"})
	}))
	defer center.Close()

	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := store.Migrate(db, tzpython.MigrationsFS); err != nil {
		t.Fatal(err)
	}
	svc := service.New(db, dir, "test", nil)
	token, err := svc.SetupAdmin("张老师", "secret1")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.SaveReportConfig(service.ReportConfig{
		URL: center.URL + "/api/report", Token: "tok-1", RoomID: "room-1",
		School: "测试学校", RoomName: "1号机房",
	}, "张老师"); err != nil {
		t.Fatal(err)
	}
	if err := svc.SaveStudent(service.StudentInput{ExamNo: "S001", Name: "张三"}); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest("POST", "/api/admin/logout", nil)
	req.AddCookie(&http.Cookie{Name: adminCookie, Value: token})
	req.Header.Set("X-CSRF-Token", auth.CSRFForToken(token))
	rec := httptest.NewRecorder()
	New(svc, "test", nil).Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("logout status=%d body=%s", rec.Code, rec.Body.String())
	}
	if calls != 0 {
		t.Fatalf("logout should not call center unbind, got %d calls with %v", calls, got)
	}
	cfg := svc.GetReportConfig()
	if cfg.Token != "tok-1" || cfg.RoomID != "room-1" {
		t.Fatalf("local binding should be kept after logout: %+v", cfg)
	}
	if st, err := svc.RoomBindingStatus("张老师"); err != nil || st.Status != "approved" {
		t.Fatalf("binding state after logout = %+v err=%v", st, err)
	}
	students, err := svc.ListStudents("", "", "", "")
	if err != nil || len(students) != 1 {
		t.Fatalf("students after logout = %d err=%v, want 1", len(students), err)
	}
	if _, _, ok := svc.GetSession("admin", token); ok {
		t.Fatal("admin session should be deleted after logout")
	}
}
