package service

import (
	"encoding/json"
	"mime"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"tzpython"
	"tzpython/internal/store"
)

func TestPullAndDownloadCenterRosters(t *testing.T) {
	csvData := []byte("准考证号,姓名,班级\nS001,张三,计算机1班\n")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/rosters":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0, "message": "ok",
				"data": map[string]any{"rosters": []map[string]any{
					{"id": "r1", "title": "全校学生名单", "filename": "全校学生名单.csv", "size": len(csvData), "updated_at": "2026-12-31T00:00:00Z"},
				}},
			})
		case "/api/rosters/r1/download":
			w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": "全校学生名单.csv"}))
			_, _ = w.Write(csvData)
		default:
			http.NotFound(w, r)
		}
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
	if err := svc.SaveReportConfig(ReportConfig{URL: srv.URL + "/api/report", School: "测试学校", RoomName: "1号机房"}, "teacher"); err != nil {
		t.Fatal(err)
	}

	list, err := svc.PullCenterRosters()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != "r1" || list[0].Title != "全校学生名单" {
		t.Fatalf("rosters = %+v", list)
	}

	filename, data, err := svc.DownloadCenterRoster("r1")
	if err != nil {
		t.Fatal(err)
	}
	if filename != "全校学生名单.csv" || string(data) != string(csvData) {
		t.Fatalf("download = %q %q", filename, data)
	}

	if _, _, err := svc.DownloadCenterRoster("missing"); err == nil || !strings.Contains(err.Error(), "找不到") {
		t.Fatalf("missing roster error = %v", err)
	}
	if _, _, err := svc.DownloadCenterRoster(" "); err == nil {
		t.Fatal("expected error for empty id")
	}
}
