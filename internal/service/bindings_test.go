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
	approved := false
	center := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/rooms/bind":
			var in map[string]string
			_ = json.NewDecoder(r.Body).Decode(&in)
			if in["school"] != "测试学校" || in["room_name"] != "1号机房" || in["room_id"] != "room-1" || in["remark"] != "张老师" {
				t.Errorf("bind payload unexpected: %v", in)
			}
			if ua := r.Header.Get("User-Agent"); !strings.HasPrefix(ua, "tzpythonclient/") {
				t.Errorf("user-agent unexpected: %q", ua)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0, "message": "ok",
				"data": map[string]any{"claim_id": "claim-1", "poll_token": "poll-1", "status": "pending"},
			})
		case "/api/rooms/bind/status":
			var in map[string]string
			_ = json.NewDecoder(r.Body).Decode(&in)
			if in["claim_id"] != "claim-1" || in["poll_token"] != "poll-1" {
				t.Errorf("status payload unexpected: %v", in)
			}
			if !approved {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"code": 0, "message": "ok",
					"data": map[string]any{"status": "pending", "school": "测试学校", "room_name": "1号机房", "room_id": "room-1"},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0, "message": "ok",
				"data": map[string]any{"status": "approved", "school": "测试学校", "room_name": "1号机房", "room_id": "room-1", "token": "room-token"},
			})
		default:
			http.NotFound(w, r)
		}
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
	if err := svc.SaveReportConfig(ReportConfig{URL: center.URL + "/api/report"}, "admin"); err != nil {
		t.Fatal(err)
	}

	st, err := svc.RoomBindingStatus("admin")
	if err != nil || st.Status != "unbound" {
		t.Fatalf("initial binding state = %+v err=%v", st, err)
	}
	st, err = svc.StartRoomBinding("测试学校", "1号机房", "room-1", "张老师", "admin")
	if err != nil || st.Status != "pending" {
		t.Fatalf("start binding = %+v err=%v", st, err)
	}
	st, err = svc.RoomBindingStatus("admin")
	if err != nil || st.Status != "pending" {
		t.Fatalf("pending binding state = %+v err=%v", st, err)
	}
	if cfg := svc.GetReportConfig(); cfg.Token != "" {
		t.Fatalf("token should not be set before approval: %+v", cfg)
	}

	approved = true
	st, err = svc.RoomBindingStatus("admin")
	if err != nil || st.Status != "approved" {
		t.Fatalf("approved binding state = %+v err=%v", st, err)
	}
	cfg := svc.GetReportConfig()
	if cfg.Token != "room-token" || cfg.RoomID != "room-1" || cfg.School != "测试学校" || cfg.RoomName != "1号机房" {
		t.Fatalf("report config after approval = %+v", cfg)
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
	}, "admin"); err != nil {
		t.Fatal(err)
	}
	if err := svc.setJSON(settingBinding, RoomBindingRecord{
		ClaimID: "c1", PollToken: "p1", School: "测试学校", RoomName: "1号机房", LastStatus: "approved",
	}); err != nil {
		t.Fatal(err)
	}
	// 数据中心不可达时失败并保留本机凭据
	fail = true
	if err := svc.ReleaseRoomBinding("admin"); err == nil {
		t.Fatalf("expected release error")
	}
	if cfg := svc.GetReportConfig(); cfg.Token != "tok-1" || cfg.RoomID != "room-1" {
		t.Fatalf("local binding should be kept on failure: %+v", cfg)
	}
	fail = false
	if err := svc.ReleaseRoomBinding("admin"); err != nil {
		t.Fatal(err)
	}
	if got["room_id"] != "room-1" || got["token"] != "tok-1" {
		t.Fatalf("unbind payload unexpected: %v", got)
	}
	cfg := svc.GetReportConfig()
	if cfg.Token != "" || cfg.RoomID != "" || cfg.School != "测试学校" || cfg.RoomName != "1号机房" {
		t.Fatalf("local binding should be cleared: %+v", cfg)
	}
	if st, err := svc.RoomBindingStatus("admin"); err != nil || st.Status != "unbound" {
		t.Fatalf("binding state after release = %+v err=%v", st, err)
	}
}

func TestRoomBindingRebindSendsPrevious(t *testing.T) {
	var got map[string]string
	center := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/rooms/bind":
			_ = json.NewDecoder(r.Body).Decode(&got)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0, "message": "ok",
				"data": map[string]any{"claim_id": "claim-3", "poll_token": "poll-3", "status": "approved"},
			})
		case "/api/rooms/bind/status":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0, "message": "ok",
				"data": map[string]any{"status": "approved", "school": "测试学校", "room_name": "2号机房", "room_id": "room-2", "token": "token-2"},
			})
		default:
			http.NotFound(w, r)
		}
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
		URL: center.URL + "/api/report", Token: "token-1", RoomID: "room-1", School: "测试学校", RoomName: "1号机房",
	}, "admin"); err != nil {
		t.Fatal(err)
	}
	st, err := svc.StartRoomBinding("测试学校", "2号机房", "room-2", "", "admin")
	if err != nil || st.Status != "approved" {
		t.Fatalf("rebind = %+v err=%v", st, err)
	}
	if got["previous_room_id"] != "room-1" || got["previous_token"] != "token-1" {
		t.Fatalf("rebind should carry previous binding: %v", got)
	}
	if cfg := svc.GetReportConfig(); cfg.Token != "token-2" || cfg.RoomID != "room-2" {
		t.Fatalf("report config after rebind = %+v", cfg)
	}
}

func TestRoomBindingAutoApproved(t *testing.T) {
	center := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/rooms/bind":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0, "message": "ok",
				"data": map[string]any{"claim_id": "claim-2", "poll_token": "poll-2", "status": "approved"},
			})
		case "/api/rooms/bind/status":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0, "message": "ok",
				"data": map[string]any{"status": "approved", "school": "测试学校", "room_name": "2号机房", "room_id": "room-2", "token": "room-token-2"},
			})
		default:
			http.NotFound(w, r)
		}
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
	if err := svc.SaveReportConfig(ReportConfig{URL: center.URL + "/api/report"}, "admin"); err != nil {
		t.Fatal(err)
	}
	// 原本机学校/机房：绑定生效后应自动更新为新绑定的学校/机房，且保留 Python 路径
	if err := svc.UpdateGeneralSettings("old-room", "旧学校", "/usr/bin/python3"); err != nil {
		t.Fatal(err)
	}
	st, err := svc.StartRoomBinding("测试学校", "2号机房", "room-2", "", "admin")
	if err != nil || st.Status != "approved" {
		t.Fatalf("auto-approved binding = %+v err=%v", st, err)
	}
	cfg := svc.GetReportConfig()
	if cfg.Token != "room-token-2" || cfg.RoomID != "room-2" || cfg.School != "测试学校" || cfg.RoomName != "2号机房" {
		t.Fatalf("report config after auto approval = %+v", cfg)
	}
	gs := svc.GetGeneralSettings()
	if gs.School != "测试学校" || gs.PythonPath != "/usr/bin/python3" {
		t.Fatalf("general settings not synced to binding: %+v", gs)
	}
	var localRoom string
	if err := db.QueryRow(`SELECT name FROM rooms WHERE id=?`, gs.RoomID).Scan(&localRoom); err != nil || localRoom != "2号机房" {
		t.Fatalf("local room not synced: %q err=%v", localRoom, err)
	}
}
