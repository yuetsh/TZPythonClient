package service

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"tzpython"
	"tzpython/internal/store"
)

func TestCenterBaseURL(t *testing.T) {
	cases := map[string]string{
		"https://tzpython.xuyue.cc/api/report":     "https://tzpython.xuyue.cc",
		"https://tzpython.xuyue.cc/api/v1/report":  "https://tzpython.xuyue.cc",
		"http://127.0.0.1:9000/api/report/":        "http://127.0.0.1:9000",
		"http://example.com/report":                "http://example.com",
		"http://example.com/custom/api/report?x=1": "http://example.com/custom",
	}
	for in, want := range cases {
		got, err := centerBaseURL(in)
		if err != nil || got != want {
			t.Fatalf("centerBaseURL(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	if _, err := centerBaseURL("ftp://example.com/api/report"); err == nil {
		t.Fatal("expected error for non-http url")
	}
}

func TestPullReportDirectory(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/directory" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code": 0, "message": "ok",
			"data": map[string]any{
				"schools": []string{"测试学校", "另一学校"},
				"rooms": []map[string]string{
					{"school": "测试学校", "room_name": "2号机房"},
					{"school": "测试学校", "room_name": "1号机房"},
					{"school": "测试学校", "room_name": "1号机房"},
					{"school": "另一学校", "room_name": "A机房"},
				},
			},
		})
	}))
	defer srv.Close()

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
	if err := svc.SaveReportConfig(ReportConfig{Enabled: true, URL: srv.URL + "/api/report", School: "x", RoomName: "y", TeacherName: "z"}, "teacher"); err != nil {
		t.Fatal(err)
	}
	got, err := svc.PullReportDirectory()
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Schools) != 2 || got.Schools[0] != "另一学校" || got.Schools[1] != "测试学校" {
		t.Fatalf("schools = %v", got.Schools)
	}
	if len(got.Rooms) != 3 || got.Rooms[0].RoomName != "A机房" || got.Rooms[1].RoomName != "1号机房" || got.Rooms[2].RoomName != "2号机房" {
		t.Fatalf("rooms = %+v", got.Rooms)
	}
}
