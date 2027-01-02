package service

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"tzpython"
	"tzpython/internal/store"
)

func TestRoomBindingFlow(t *testing.T) {
	bindCalls := 0
	center := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/rooms/bind" {
			http.NotFound(w, r)
			return
		}
		bindCalls++
		var in map[string]string
		_ = json.NewDecoder(r.Body).Decode(&in)
		if in["school"] != "测试学校" || in["room_name"] != "2号机房" || in["room_id"] != "room-2" || in["remark"] != "张老师" {
			t.Errorf("bind payload unexpected: %v", in)
		}
		if _, exists := in["previous_token"]; exists {
			t.Errorf("bind should not send previous credentials: %v", in)
		}
		if ua := r.Header.Get("User-Agent"); !strings.HasPrefix(ua, "tzpythonclient/") {
			t.Errorf("user-agent unexpected: %q", ua)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code": 0, "message": "ok",
			"data": map[string]any{
				"status": "approved", "school": "测试学校", "room_name": "2号机房", "room_id": "room-2", "token": "room-token",
			},
		})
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
	svc := New(db, dir, "test", nil)
	if err := svc.SaveReportConfig(ReportConfig{URL: center.URL + "/api/report"}, "张老师"); err != nil {
		t.Fatal(err)
	}
	st, err := svc.RoomBindingStatus("张老师")
	if err != nil || st.Status != "unbound" {
		t.Fatalf("initial binding state = %+v err=%v", st, err)
	}
	st, err = svc.StartRoomBinding("测试学校", "2号机房", "room-2", "张老师")
	if err != nil || st.Status != "approved" {
		t.Fatalf("bind = %+v err=%v", st, err)
	}
	cfg := svc.GetReportConfig()
	if cfg.Token != "room-token" || cfg.RoomID != "room-2" || cfg.School != "测试学校" || cfg.RoomName != "2号机房" {
		t.Fatalf("report config after bind = %+v", cfg)
	}
	gs := svc.GetGeneralSettings()
	if gs.School != "测试学校" || gs.RoomID == "" {
		t.Fatalf("general settings not synced to binding: %+v", gs)
	}
	var localRoom string
	if err := db.QueryRow(`SELECT name FROM rooms WHERE id=?`, gs.RoomID).Scan(&localRoom); err != nil || localRoom != "2号机房" {
		t.Fatalf("local room not synced: %q err=%v", localRoom, err)
	}
	st, err = svc.RoomBindingStatus("张老师")
	if err != nil || st.Status != "approved" || st.School != "测试学校" || st.RoomName != "2号机房" {
		t.Fatalf("bound state = %+v err=%v", st, err)
	}
	// 已绑定后不能重新绑定
	if _, err := svc.StartRoomBinding("测试学校", "1号机房", "room-1", "张老师"); err == nil {
		t.Fatalf("rebind should be rejected")
	}
	if bindCalls != 1 {
		t.Fatalf("bind should only call center once, got %d", bindCalls)
	}
}

func TestReleaseRoomBinding(t *testing.T) {
	fail := false
	var got map[string]string
	center := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/rooms/unbind" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewDecoder(r.Body).Decode(&got)
		if fail {
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 50000, "message": "boom"})
			return
		}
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
	svc := New(db, dir, "test", nil)
	if err := svc.SaveReportConfig(ReportConfig{
		URL: center.URL + "/api/report", Token: "tok-1", RoomID: "room-1", School: "测试学校", RoomName: "1号机房",
	}, "张老师"); err != nil {
		t.Fatal(err)
	}
	if err := svc.setJSON(settingBinding, RoomBindingRecord{
		School: "测试学校", RoomName: "1号机房", RoomID: "room-1", BoundAt: "2027-01-02 10:00:00", BoundName: "张老师",
	}); err != nil {
		t.Fatal(err)
	}
	// 数据中心不可达时失败并保留本机凭据
	fail = true
	if err := svc.ReleaseRoomBinding("张老师"); err == nil {
		t.Fatalf("expected release error")
	}
	if cfg := svc.GetReportConfig(); cfg.Token != "tok-1" || cfg.RoomID != "room-1" {
		t.Fatalf("local binding should be kept on failure: %+v", cfg)
	}
	fail = false
	if err := svc.ReleaseRoomBinding("张老师"); err != nil {
		t.Fatal(err)
	}
	if got["room_id"] != "room-1" || got["token"] != "tok-1" {
		t.Fatalf("unbind payload unexpected: %v", got)
	}
	cfg := svc.GetReportConfig()
	if cfg.Token != "" || cfg.RoomID != "" || cfg.School != "测试学校" || cfg.RoomName != "1号机房" {
		t.Fatalf("local binding should be cleared: %+v", cfg)
	}
	if st, err := svc.RoomBindingStatus("张老师"); err != nil || st.Status != "unbound" {
		t.Fatalf("binding state after release = %+v err=%v", st, err)
	}
}

// newTestCenter 仅绑定接口免鉴权。名单、试卷和答案请求须携带绑定返回的令牌。
func newTestCenter(t *testing.T, handle http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/rooms/bind" && r.Method == http.MethodPost {
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": centerBindResult{
				Status: "approved", School: "椒江二职", RoomName: "301", RoomID: "room-301", Token: "room-test-token",
			}})
			return
		}
		if r.Header.Get("Authorization") != "Bearer room-test-token" {
			t.Errorf("missing or incorrect room token for %s", r.URL.Path)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		handle(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func bindTestCenter(t *testing.T, svc *Service, url string) {
	t.Helper()
	if err := svc.SaveReportConfig(ReportConfig{URL: url + "/api/report"}, "张老师"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.StartRoomBinding("椒江二职", "301", "room-301", "张老师"); err != nil {
		t.Fatal(err)
	}
}
