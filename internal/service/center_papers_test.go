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

func TestPullAndImportCenterPapers(t *testing.T) {
	paperJSON := []byte(`{
	  "title": "数据中心模拟卷",
	  "duration_min": 45,
	  "paper": {"questions": [
	    {"id": "q1", "type": "judge", "stem": "<p>1+1=2</p>", "score": 5, "answer": true}
	  ]}
	}`)
	paperZip := makeZip(t, map[string][]byte{
		"paper/paper.json":      []byte(`{"title":"压缩包试卷","paper":{"questions":[{"id":"q1","type":"judge","stem":"<p>zip</p>","score":5,"answer":false}]}}`),
		"paper/images/fig1.png": []byte("not-a-real-png"),
	})

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/papers":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0, "message": "ok",
				"data": map[string]any{"papers": []map[string]any{
					{"id": "p1", "title": "数据中心模拟卷", "filename": "模拟卷.json", "size": len(paperJSON), "updated_at": "2026-12-31T00:00:00Z"},
					{"id": "p2", "title": "压缩包试卷", "filename": "压缩卷.zip", "size": len(paperZip), "updated_at": "2026-12-31T00:00:00Z"},
				}},
			})
		case "/api/papers/p1/download":
			w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": "模拟卷.json"}))
			_, _ = w.Write(paperJSON)
		case "/api/papers/p2/download":
			w.Header().Set("Content-Disposition", `attachment; filename="fallback.zip"`)
			_, _ = w.Write(paperZip)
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

	list, err := svc.PullCenterPapers()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].ID != "p1" || list[0].Title != "数据中心模拟卷" || list[1].ID != "p2" {
		t.Fatalf("papers = %+v", list)
	}

	// 拉取 JSON 试卷（中文文件名从 Content-Disposition 解析）
	e, err := svc.ImportCenterPaper("p1", "teacher")
	if err != nil {
		t.Fatal(err)
	}
	if e.Title != "数据中心模拟卷" || e.DurationMin != 45 || e.QuestionCount != 1 {
		t.Fatalf("imported json exam = %+v", e)
	}

	// 拉取 ZIP 试卷（标题取压缩包内 JSON 的 title）
	e, err = svc.ImportCenterPaper("p2", "teacher")
	if err != nil {
		t.Fatal(err)
	}
	if e.Title != "压缩包试卷" || e.QuestionCount != 1 {
		t.Fatalf("imported zip exam = %+v", e)
	}

	if _, err := svc.ImportCenterPaper("missing", "teacher"); err == nil || !strings.Contains(err.Error(), "找不到") {
		t.Fatalf("missing paper error = %v", err)
	}
	if _, err := svc.ImportCenterPaper(" ", "teacher"); err == nil {
		t.Fatal("expected error for empty id")
	}
}
