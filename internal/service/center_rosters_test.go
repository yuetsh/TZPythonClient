package service

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"tzpython"
	"tzpython/internal/store"
)

func TestPullCenterCandidatesAndConfirm(t *testing.T) {
	srv := newTestCenter(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/roster-entries" || r.URL.Query().Get("school") != "椒江二职" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{
			"students": []CenterStudentOption{
				{School: "椒江二职", Name: "张三", ExamNo: "S001", ClassName: "计算机1班"},
				{School: "椒江二职", Name: "李四", ExamNo: "S002", ClassName: "计算机1班"},
				{School: "椒江二职", Name: "王五", ExamNo: "S003", ClassName: "计算机10班"},
				{School: "椒江二职", Name: "旧记录", ExamNo: "S001", ClassName: "计算机10班"},
				{School: "临海职校", Name: "外校生", ExamNo: "S004", ClassName: "计算机1班"}},
			"teachers": []CenterTeacherOption{
				{School: "椒江二职", Name: "王老师", ExamNo: CenterTeacherExamNo("椒江二职", "王老师")},
				{School: "椒江二职", Name: "李老师", ExamNo: "T001"},
				{School: "临海职校", Name: "外校老师", ExamNo: "T003"}},
		}})
	})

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
	if _, err := svc.PullCenterCandidates(); err == nil || !strings.Contains(err.Error(), "绑定") {
		t.Fatalf("pull before binding: %v", err)
	}
	bindTestCenter(t, svc, srv.URL)
	boundRoom := svc.GetGeneralSettings().RoomID
	if boundRoom == "" {
		t.Fatal("missing local room after binding")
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
	if cands.Teachers[0].ExamNo != "T001" || cands.Teachers[1].ExamNo != CenterTeacherExamNo("椒江二职", "王老师") {
		t.Fatalf("teachers should retain assigned exam numbers: %+v", cands.Teachers)
	}

	if _, _, err := svc.ConfirmCenterSelection(CenterSelection{}); err == nil {
		t.Fatal("empty selection should fail")
	}

	// 同时验证指定考号和自动分配考号的参试教师
	imported, errs, err := svc.ConfirmCenterSelection(CenterSelection{
		Students: []CenterStudentOption{{ExamNo: "S001", School: "椒江二职", Name: "张三", ClassName: "计算机1班"}},
		Teachers: []CenterTeacherOption{cands.Teachers[0], {School: "椒江二职", Name: "王老师"}},
		Replace:  true,
	})
	if err != nil || imported != 3 || len(errs) != 0 {
		t.Fatalf("confirm = %d %v %v", imported, errs, err)
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM students`).Scan(&count); err != nil || count != 3 {
		t.Fatalf("student count = %d, want 3: %v", count, err)
	}
	if st, err := svc.getStudent("T001"); err != nil || st.Name != "李老师" || st.School != "椒江二职" || st.ClassName != TeacherClassName || st.RoomID != boundRoom {
		t.Fatalf("teacher with assigned number: %+v, %v", st, err)
	}
	// 即使本地存在其他学校的同名班级，默认列表也只显示绑定学校的班级。
	if _, err := db.Exec(`INSERT INTO classes(id,school,name,created_at,updated_at) VALUES('foreign-class','外校','计算机1班',?,?)`, nowStr(), nowStr()); err != nil {
		t.Fatal(err)
	}
	classes, err := svc.ListClasses()
	if err != nil || len(classes) != 2 {
		t.Fatalf("classes after selection: %+v, %v", classes, err)
	}
	for _, c := range classes {
		if c.School != "椒江二职" {
			t.Fatalf("unexpected class: %+v", c)
		}
	}
	var roomID, className string
	if err := db.QueryRow(`SELECT st.room_id, c.name FROM students st JOIN classes c ON c.id=st.class_id WHERE st.exam_no='S001'`).Scan(&roomID, &className); err != nil {
		t.Fatal(err)
	}
	if roomID != boundRoom || className != "计算机1班" {
		t.Fatalf("student room/class = %q/%q, want %q/计算机1班", roomID, className, boundRoom)
	}
	teacherNo := CenterTeacherExamNo("椒江二职", "王老师")
	if err := db.QueryRow(`SELECT st.room_id, c.name FROM students st JOIN classes c ON c.id=st.class_id WHERE st.exam_no=?`, teacherNo).Scan(&roomID, &className); err != nil {
		t.Fatal(err)
	}
	if roomID != boundRoom || className != TeacherClassName {
		t.Fatalf("teacher room/class = %q/%q, want %q/%s", roomID, className, boundRoom, TeacherClassName)
	}
}
