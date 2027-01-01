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
		{School: "椒江二职", Name: "钱老师"},
	}, false)
	if err != nil || imported != 3 || len(errs) != 1 || !strings.Contains(errs[0], "临海职校") {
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
	// 教师名单没有准考证号时按学校+姓名自动生成
	autoNo := CenterTeacherExamNo("椒江二职", "钱老师")
	if err := db.QueryRow(`SELECT school FROM students WHERE exam_no=?`, autoNo).Scan(&t3School); err != nil || t3School != "椒江二职" {
		t.Fatalf("teacher without exam_no should be imported with generated exam_no %q: school=%q err=%v", autoNo, t3School, err)
	}

	if _, _, err := svc.DownloadCenterRoster("missing"); err == nil || !strings.Contains(err.Error(), "找不到") {
		t.Fatalf("missing roster error = %v", err)
	}
	if _, _, err := svc.DownloadCenterRoster(" "); err == nil {
		t.Fatal("expected error for empty id")
	}
}

func TestPullCenterCandidatesAndConfirm(t *testing.T) {
	studentCSV := []byte("学校,班级,姓名,准考证号\n椒江二职,计算机1班,张三,S001\n椒江二职,计算机1班,李四,S002\n椒江二职,计算机10班,王五,S003\n临海职校,计算机1班,外校生,S004\n")
	teacherCSV := []byte("学校,姓名\n椒江二职,王老师\n椒江二职,李老师\n临海职校,外校老师\n")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/rosters":
			kind := r.URL.Query().Get("kind")
			var list []map[string]any
			if kind == "teacher" {
				list = []map[string]any{{"id": "t1", "school": "椒江二职", "kind": "teacher", "title": "教师名单", "filename": "教师名单.csv", "size": len(teacherCSV)}}
			} else {
				list = []map[string]any{{"id": "s1", "school": "椒江二职", "kind": "student", "title": "学生名单", "filename": "学生名单.csv", "size": len(studentCSV)}}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "message": "ok", "data": map[string]any{"rosters": list}})
		case "/api/rosters/s1/download":
			w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": "学生名单.csv"}))
			_, _ = w.Write(studentCSV)
		case "/api/rosters/t1/download":
			w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": "教师名单.csv"}))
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
	room, err := svc.CreateRoom("301", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.UpdateGeneralSettings(room.ID, "椒江二职", ""); err != nil {
		t.Fatal(err)
	}

	cands, err := svc.PullCenterCandidates()
	if err != nil {
		t.Fatal(err)
	}
	if len(cands.Students) != 3 {
		t.Fatalf("students = %+v", cands.Students)
	}
	if len(cands.Classes) != 2 || cands.Classes[0].Name != "计算机1班" || cands.Classes[0].StudentCount != 2 || cands.Classes[1].Name != "计算机10班" || cands.Classes[1].StudentCount != 1 {
		t.Fatalf("classes = %+v", cands.Classes)
	}
	if len(cands.Teachers) != 2 || cands.Teachers[0].Name == "" {
		t.Fatalf("teachers = %+v", cands.Teachers)
	}
	if cands.Teachers[0].ExamNo != CenterTeacherExamNo("椒江二职", "李老师") || cands.Teachers[1].ExamNo != CenterTeacherExamNo("椒江二职", "王老师") {
		t.Fatalf("teachers should carry generated exam_no: %+v", cands.Teachers)
	}

	if _, _, err := svc.ConfirmCenterSelection(CenterSelection{}); err == nil {
		t.Fatal("empty selection should fail")
	}

	// 只选计算机1班的张三和任课老师王老师，作为本机房本场考试考生
	imported, errs, err := svc.ConfirmCenterSelection(CenterSelection{
		Students: []CenterStudentOption{{ExamNo: "S001", School: "椒江二职", Name: "张三", ClassName: "计算机1班"}},
		Teachers: []CenterTeacherOption{{School: "椒江二职", Name: "王老师"}},
		Replace:  true,
	})
	if err != nil || imported != 2 || len(errs) != 0 {
		t.Fatalf("confirm = %d %v %v", imported, errs, err)
	}
	var count int
	_ = db.QueryRow(`SELECT COUNT(*) FROM students`).Scan(&count)
	if count != 2 {
		t.Fatalf("student count = %d, want 2", count)
	}
	var roomID, className string
	if err := db.QueryRow(`SELECT st.room_id, c.name FROM students st JOIN classes c ON c.id=st.class_id WHERE st.exam_no='S001'`).Scan(&roomID, &className); err != nil {
		t.Fatal(err)
	}
	if roomID != room.ID || className != "计算机1班" {
		t.Fatalf("student room/class = %q/%q, want %q/计算机1班", roomID, className, room.ID)
	}
	teacherNo := CenterTeacherExamNo("椒江二职", "王老师")
	if err := db.QueryRow(`SELECT st.room_id, c.name FROM students st JOIN classes c ON c.id=st.class_id WHERE st.exam_no=?`, teacherNo).Scan(&roomID, &className); err != nil {
		t.Fatal(err)
	}
	if roomID != room.ID || className != TeacherClassName {
		t.Fatalf("teacher room/class = %q/%q, want %q/%s", roomID, className, room.ID, TeacherClassName)
	}
}
