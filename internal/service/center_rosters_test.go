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
	teacherCSV := []byte("学校,姓名,准考证号\n椒江二职,王老师,T001\n")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/rosters":
			// 新版数据中心要求必须带 school 参数
			if r.URL.Query().Get("school") != "椒江二职" {
				http.Error(w, "missing school", http.StatusBadRequest)
				return
			}
			kind := r.URL.Query().Get("kind")
			all := []map[string]any{
				{"id": "r1", "school": "椒江二职", "kind": "student", "title": "全校学生名单", "filename": "全校学生名单.csv", "size": len(csvData), "updated_at": "2026-12-31T00:00:00Z"},
				{"id": "r2", "school": "椒江二职", "kind": "teacher", "title": "任课教师名单", "filename": "任课教师名单.csv", "size": len(teacherCSV), "updated_at": "2026-12-31T00:00:00Z"},
				{"id": "r3", "school": "临海职校", "kind": "student", "title": "外校学生名单", "filename": "外校学生名单.csv", "size": len(csvData), "updated_at": "2026-12-31T00:00:00Z"},
			}
			var list []map[string]any
			for _, it := range all {
				if kind == "" || it["kind"] == kind {
					list = append(list, it)
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0, "message": "ok",
				"data": map[string]any{"rosters": list},
			})
		case "/api/rosters/r1/download":
			w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": "全校学生名单.csv"}))
			_, _ = w.Write(csvData)
		case "/api/rosters/r2/download":
			w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": "任课教师名单.csv"}))
			_, _ = w.Write(teacherCSV)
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
	if err := svc.SaveReportConfig(ReportConfig{URL: srv.URL + "/api/report", School: "椒江二职", RoomName: "1号机房"}, "teacher"); err != nil {
		t.Fatal(err)
	}

	// 未设置本机学校时不能拉取
	if _, err := svc.PullCenterRosters(""); err == nil || !strings.Contains(err.Error(), "本机学校") {
		t.Fatalf("pull without local school error = %v", err)
	}
	if err := svc.UpdateGeneralSettings("", "椒江二职", ""); err != nil {
		t.Fatal(err)
	}

	list, err := svc.PullCenterRosters("")
	if err != nil {
		t.Fatal(err)
	}
	// 只保留本校名单（模拟数据中心返回了其他学校的名单，客户端也会过滤）
	if len(list) != 1 || list[0].ID != "r1" || list[0].Title != "全校学生名单" || list[0].School != "椒江二职" {
		t.Fatalf("student rosters = %+v", list)
	}
	teachers, err := svc.PullCenterRosters("teacher")
	if err != nil {
		t.Fatal(err)
	}
	if len(teachers) != 1 || teachers[0].ID != "r2" || teachers[0].Kind != "teacher" {
		t.Fatalf("teacher rosters = %+v", teachers)
	}

	filename, data, err := svc.DownloadCenterRoster("r1")
	if err != nil {
		t.Fatal(err)
	}
	if filename != "全校学生名单.csv" || string(data) != string(csvData) {
		t.Fatalf("download = %q %q", filename, data)
	}

	// 教师名单导入后班级为「教师」，其他学校的行被跳过，未填学校的行归入本机学校
	imported, errs, err := svc.ImportTeacherStudents([]ImportRow{
		{ExamNo: "T001", School: "椒江二职", Name: "王老师"},
		{ExamNo: "T002", School: "临海职校", Name: "李老师"},
		{ExamNo: "T003", Name: "赵老师"},
	}, false)
	if err != nil || imported != 2 || len(errs) != 1 || !strings.Contains(errs[0], "临海职校") {
		t.Fatalf("import teacher = %d %v %v", imported, errs, err)
	}
	var classID string
	if err := db.QueryRow(`SELECT class_id FROM students WHERE exam_no='T001'`).Scan(&classID); err != nil {
		t.Fatal(err)
	}
	var className string
	if err := db.QueryRow(`SELECT name FROM classes WHERE id=?`, classID).Scan(&className); err != nil {
		t.Fatal(err)
	}
	if className != TeacherClassName {
		t.Fatalf("teacher class = %q, want %q", className, TeacherClassName)
	}
	var otherCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM students WHERE exam_no='T002'`).Scan(&otherCount); err != nil || otherCount != 0 {
		t.Fatalf("other school row should be skipped: count=%d err=%v", otherCount, err)
	}
	var t3School string
	if err := db.QueryRow(`SELECT school FROM students WHERE exam_no='T003'`).Scan(&t3School); err != nil || t3School != "椒江二职" {
		t.Fatalf("empty school should default to local school: %q err=%v", t3School, err)
	}

	if _, _, err := svc.DownloadCenterRoster("missing"); err == nil || !strings.Contains(err.Error(), "找不到") {
		t.Fatalf("missing roster error = %v", err)
	}
	if _, _, err := svc.DownloadCenterRoster(" "); err == nil {
		t.Fatal("expected error for empty id")
	}
}
