package service

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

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
	// 原本机学校/机房：绑定生效后应自动更新为新绑定的学校/机房，且保留 Python 路径
	if err := svc.UpdateGeneralSettings("old-room", "旧学校", "/usr/bin/python3"); err != nil {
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
	if gs.School != "测试学校" || gs.PythonPath != "/usr/bin/python3" {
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

func TestLogoutRebindKeepsBusinessData(t *testing.T) {
	bindCalls := 0
	unbindCalls := 0
	center := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/rooms/bind":
			bindCalls++
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0, "message": "ok",
				"data": map[string]any{
					"status": "approved", "school": "测试学校", "room_name": "1号机房",
					"room_id": "room-1", "token": fmt.Sprintf("tok-%d", bindCalls),
				},
			})
		case "/api/rooms/unbind":
			unbindCalls++
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "message": "ok"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer center.Close()

	svc, _ := newSessionTestService(t)
	if err := svc.SaveReportConfig(ReportConfig{URL: center.URL + "/api/report"}, "张老师"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.StartRoomBinding("测试学校", "1号机房", "room-1", "张老师"); err != nil {
		t.Fatal(err)
	}

	exam := newTestExam(t, svc, "绑定数据保留")
	now := time.Now().UTC()
	sess, err := svc.CreateExamSession(SessionInput{
		ExamID: exam.ID, StartAt: now.Add(-time.Minute).Format(time.RFC3339),
		EndAt: now.Add(time.Hour).Format(time.RFC3339), StudentExamNos: []string{"S001"},
	}, "张老师")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.StudentLogin("S001", "张三", "10.0.0.1"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.StudentSubmit("S001", sess.ID, map[string]json.RawMessage{
		"q1": json.RawMessage(`{"bool":true}`),
	}, "10.0.0.1", "test"); err != nil {
		t.Fatal(err)
	}

	tables := []string{
		"students", "classes", "rooms", "exams", "exam_sessions", "exam_session_students",
		"student_login_bindings", "submissions", "submission_scores", "uploads",
	}
	snapshot := func() map[string]int {
		t.Helper()
		out := make(map[string]int, len(tables))
		for _, table := range tables {
			var n int
			if err := svc.db.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&n); err != nil {
				t.Fatalf("count %s: %v", table, err)
			}
			out[table] = n
		}
		return out
	}
	before := snapshot()
	if before["students"] != 3 || before["exams"] != 1 || before["exam_sessions"] != 1 || before["submissions"] != 1 {
		t.Fatalf("test data not prepared: %v", before)
	}

	if err := svc.ReleaseRoomBinding("张老师"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.StartRoomBinding("测试学校", "1号机房", "room-1", "张老师"); err != nil {
		t.Fatal(err)
	}

	after := snapshot()
	for _, table := range tables {
		if after[table] != before[table] {
			t.Fatalf("%s changed after logout/rebind: %d -> %d", table, before[table], after[table])
		}
	}
	if bindCalls != 2 || unbindCalls != 1 {
		t.Fatalf("center bind/unbind calls = %d/%d, want 2/1", bindCalls, unbindCalls)
	}
	if cfg := svc.GetReportConfig(); cfg.Token != "tok-2" || cfg.RoomID != "room-1" {
		t.Fatalf("report config after rebind = %+v", cfg)
	}
	if st, err := svc.RoomBindingStatus("张老师"); err != nil || st.Status != "approved" {
		t.Fatalf("binding state after rebind = %+v err=%v", st, err)
	}
}
