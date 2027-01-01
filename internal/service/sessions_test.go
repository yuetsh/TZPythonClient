package service

import (
	"encoding/json"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"tzpython"
	"tzpython/internal/model"
	"tzpython/internal/store"
)

func newSessionTestService(t *testing.T) (*Service, func(string) string) {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := store.Migrate(db, tzpython.MigrationsFS); err != nil {
		t.Fatal(err)
	}
	svc := New(db, dir, "test", nil)
	rows := []ImportRow{
		{ExamNo: "S001", Name: "张三", ClassName: "一班", RoomID: "303"},
		{ExamNo: "S002", Name: "李四", ClassName: "一班", RoomID: "303"},
		{ExamNo: "S003", Name: "王五", ClassName: "二班", RoomID: "304"},
	}
	if imported, errs, err := svc.ImportStudents(rows, false); err != nil || imported != 3 || len(errs) != 0 {
		t.Fatalf("import: %d %v %v", imported, errs, err)
	}
	rooms, err := svc.ListRooms()
	if err != nil || len(rooms) != 2 {
		t.Fatalf("rooms: %v %v", rooms, err)
	}
	return svc, func(name string) string {
		var id string
		for _, r := range rooms {
			if r.Name == name {
				id = r.ID
			}
		}
		return id
	}
}

func newTestExam(t *testing.T, svc *Service, title string) *Exam {
	t.Helper()
	answer := json.RawMessage(`true`)
	paper := model.Paper{Questions: []model.Question{{ID: "q1", Type: "judge", Stem: "<p>1+1=2</p>", Score: 5, Answer: answer}}}
	e, err := svc.SaveExam(ExamInput{Title: title, DurationMin: 60, Paper: paper}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestSessionsRosterScopeAndTime(t *testing.T) {
	svc, roomID := newSessionTestService(t)
	exam := newTestExam(t, svc, "测试试卷")
	now := time.Now().UTC()
	start := now.Add(-1 * time.Minute)
	end := now.Add(30 * time.Minute)

	// S001 在 303 机房的本场
	s1, err := svc.CreateExamSession(SessionInput{
		ExamID: exam.ID, RoomID: roomID("303"), Name: "第一场",
		StartAt: fmtTime(start), EndAt: fmtTime(end), StudentExamNos: []string{"S001"},
	}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	if s1.Status != "running" || s1.StudentCount != 1 {
		t.Fatalf("unexpected session: %+v", s1)
	}

	// 不在名单的学生看不到考试
	got, err := svc.StudentGetExam("S002")
	if err != nil || got.Status != "no_exam" {
		t.Fatalf("S002 should have no exam, got %+v err=%v", got, err)
	}
	// 名单内学生可以进入答题
	got, err = svc.StudentGetExam("S001")
	if err != nil || got.Status != "running" || got.SessionID != s1.ID || len(got.Questions) != 1 {
		t.Fatalf("S001 should be running, got %+v err=%v", got, err)
	}

	// 同机房时间重叠被拒绝
	if _, err := svc.CreateExamSession(SessionInput{
		ExamID: exam.ID, RoomID: roomID("303"), Name: "冲突场",
		StartAt: fmtTime(now), EndAt: fmtTime(now.Add(10 * time.Minute)), StudentExamNos: []string{"S002"},
	}, "admin"); err == nil {
		t.Fatal("expected room time conflict")
	}
	// 不同机房但同一考生时间重叠被拒绝
	if _, err := svc.CreateExamSession(SessionInput{
		ExamID: exam.ID, RoomID: roomID("304"), Name: "考生冲突场",
		StartAt: fmtTime(now), EndAt: fmtTime(now.Add(10 * time.Minute)), StudentExamNos: []string{"S001"},
	}, "admin"); err == nil {
		t.Fatal("expected student time conflict")
	}
	// 不同机房、不同考生、重叠时间允许并行
	s2, err := svc.CreateExamSession(SessionInput{
		ExamID: exam.ID, RoomID: roomID("304"), Name: "第二场",
		StartAt: fmtTime(now), EndAt: fmtTime(now.Add(10 * time.Minute)), StudentExamNos: []string{"S003"},
	}, "admin")
	if err != nil {
		t.Fatalf("parallel session in another room should work: %v", err)
	}
	got, err = svc.StudentGetExam("S003")
	if err != nil || got.Status != "running" || got.SessionID != s2.ID {
		t.Fatalf("S003 should see its own session, got %+v err=%v", got, err)
	}

	// 未来开始的场次：先显示 ready，不能保存草稿或提交
	futureStart := now.Add(10 * time.Minute)
	s3, err := svc.CreateExamSession(SessionInput{
		ExamID: exam.ID, RoomID: roomID("304"), Name: "下一场",
		StartAt: fmtTime(futureStart), EndAt: fmtTime(futureStart.Add(20 * time.Minute)), StudentExamNos: []string{"S002"},
	}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	got, err = svc.StudentGetExam("S002")
	if err != nil || got.Status != "ready" || got.SessionID != s3.ID || got.StartAt == "" {
		t.Fatalf("S002 should be ready with start time, got %+v err=%v", got, err)
	}
	if err := svc.StudentSaveDraft("S002", map[string]json.RawMessage{"q1": json.RawMessage(`{"bool":true}`)}); err == nil {
		t.Fatal("draft before start should fail")
	}

	// 进行中场次可保存草稿并提交
	answers := map[string]json.RawMessage{"q1": json.RawMessage(`{"bool":true}`)}
	if err := svc.StudentSaveDraft("S001", answers); err != nil {
		t.Fatalf("save draft: %v", err)
	}
	if _, _, err := svc.StudentSubmit("S001", answers, "10.0.0.1", "test"); err != nil {
		t.Fatalf("submit: %v", err)
	}
	got, err = svc.StudentGetExam("S001")
	if err != nil || !got.Submitted {
		t.Fatalf("S001 should be submitted, got %+v err=%v", got, err)
	}

	// 结束场次后状态变为 ended，草稿自动提交
	_ = svc.StudentSaveDraft("S001", answers)
	if err := svc.EndExamSession(s1.ID, "admin", false); err != nil {
		t.Fatal(err)
	}
	got, _ = svc.StudentGetExam("S001")
	if got.Status != "ended" {
		t.Fatalf("S001 should be ended, got %+v", got)
	}
}

func TestLegacyMigrationToSessions(t *testing.T) {
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "legacy.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	// 只应用 0004 之前的迁移，模拟旧版本数据库
	legacy := fstest.MapFS{}
	for _, name := range []string{"0001_init.sql", "0002_students_school.sql", "0003_clear_student_passwords.sql"} {
		b, err := fs.ReadFile(tzpython.MigrationsFS, "migrations/"+name)
		if err != nil {
			t.Fatal(err)
		}
		legacy["migrations/"+name] = &fstest.MapFile{Data: b}
	}
	if err := store.Migrate(db, legacy); err != nil {
		t.Fatal(err)
	}
	now := nowStr()
	stmts := []string{
		`INSERT INTO rooms(id,name,created_at,updated_at) VALUES('r1','303','` + now + `','` + now + `')`,
		`INSERT INTO students(exam_no,name,class_id,room_id,password_hash,updated_at) VALUES('S001','张三','','r1','','` + now + `')`,
		`INSERT INTO exams(id,title,paper_json,status,start_at,end_at,room_id,updated_at) VALUES('e1','旧试卷','{"questions":[]}','running','` + now + `','2999-01-01T00:00:00Z','r1','` + now + `')`,
		`INSERT INTO submissions(id,session_id,exam_id,exam_no,status,created_at,updated_at) VALUES(1,'','e1','S001','draft','` + now + `','` + now + `')`,
	}
	// 旧表没有 session_id 列，去掉该列插入
	stmts[3] = `INSERT INTO submissions(id,exam_id,exam_no,status,created_at,updated_at) VALUES(1,'e1','S001','draft','` + now + `','` + now + `')`
	for _, q := range stmts {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("legacy setup %q: %v", q, err)
		}
	}
	if err := store.Migrate(db, tzpython.MigrationsFS); err != nil {
		t.Fatalf("migrate 0004: %v", err)
	}
	var sessionID, rosterNo, subSession string
	if err := db.QueryRow(`SELECT id FROM exam_sessions WHERE exam_id='e1'`).Scan(&sessionID); err != nil {
		t.Fatalf("legacy session not created: %v", err)
	}
	if err := db.QueryRow(`SELECT exam_no FROM exam_session_students WHERE session_id=?`, sessionID).Scan(&rosterNo); err != nil || rosterNo != "S001" {
		t.Fatalf("legacy roster: %q %v", rosterNo, err)
	}
	if err := db.QueryRow(`SELECT session_id FROM submissions WHERE id=1`).Scan(&subSession); err != nil || subSession != sessionID {
		t.Fatalf("legacy submission session: %q %v", subSession, err)
	}
	// 迁移后旧场次仍在进行，学生应能拿到答卷
	svc := New(db, dir, "test", nil)
	got, err := svc.StudentGetExam("S001")
	if err != nil || got.Status != "running" || got.SessionID != sessionID {
		t.Fatalf("legacy student exam: %+v err=%v", got, err)
	}
}

func TestCreateEmptySessionThenAssignRoster(t *testing.T) {
	svc, roomID := newSessionTestService(t)
	exam := newTestExam(t, svc, "先建场次后选考生")
	now := time.Now().UTC()
	start := now.Add(10 * time.Minute)
	end := start.Add(30 * time.Minute)

	// 创建场次时可以不选考生
	s1, err := svc.CreateExamSession(SessionInput{
		ExamID: exam.ID, RoomID: roomID("303"), Name: "空名单场",
		StartAt: fmtTime(start), EndAt: fmtTime(end),
	}, "admin")
	if err != nil {
		t.Fatalf("create empty session: %v", err)
	}
	if s1.StudentCount != 0 {
		t.Fatalf("expected empty roster, got %d", s1.StudentCount)
	}
	// 编辑空名单场次信息也应允许
	if _, err := svc.UpdateExamSession(s1.ID, SessionInput{
		ExamID: exam.ID, RoomID: roomID("303"), Name: "空名单场（改）",
		StartAt: fmtTime(start), EndAt: fmtTime(end),
	}, "admin"); err != nil {
		t.Fatalf("update empty session settings: %v", err)
	}
	// 之后再为该场选择考生
	updated, err := svc.UpdateExamSession(s1.ID, SessionInput{
		ExamID: exam.ID, RoomID: roomID("303"), Name: "空名单场（改）",
		StartAt: fmtTime(start), EndAt: fmtTime(end), StudentExamNos: []string{"S001", "S002"},
	}, "admin")
	if err != nil {
		t.Fatalf("assign roster: %v", err)
	}
	if updated.StudentCount != 2 {
		t.Fatalf("expected 2 students, got %d", updated.StudentCount)
	}
	// 名单内学生可以进入答题
	got, err := svc.StudentGetExam("S001")
	if err != nil || got.Status != "ready" || got.SessionID != s1.ID {
		t.Fatalf("S001 should be ready, got %+v err=%v", got, err)
	}
}

func TestStudentLoginOptionsScopedToCurrentSession(t *testing.T) {
	svc, roomID := newSessionTestService(t)
	exam := newTestExam(t, svc, "登录名单按场次")
	now := time.Now().UTC()

	// 进行中的第一场：名单 S001、S002
	s1, err := svc.CreateExamSession(SessionInput{
		ExamID: exam.ID, RoomID: roomID("303"), Name: "第一场",
		StartAt: fmtTime(now.Add(-1 * time.Minute)), EndAt: fmtTime(now.Add(30 * time.Minute)),
		StudentExamNos: []string{"S001", "S002"},
	}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	// 未开始的第二场：名单 S003
	s2, err := svc.CreateExamSession(SessionInput{
		ExamID: exam.ID, RoomID: roomID("303"), Name: "第二场",
		StartAt: fmtTime(now.Add(60 * time.Minute)), EndAt: fmtTime(now.Add(90 * time.Minute)),
		StudentExamNos: []string{"S003"},
	}, "admin")
	if err != nil {
		t.Fatal(err)
	}

	gotNos := func() []string {
		var out []string
		for _, opt := range svc.StudentLoginOptions() {
			out = append(out, opt.ExamNo)
		}
		return out
	}
	// 第一场进行中，登录页只出现第一场考生
	if list := gotNos(); len(list) != 2 || list[0] != "S001" || list[1] != "S002" {
		t.Fatalf("login options during first session = %v", list)
	}
	// 第一场结束后，登录页切换到下一场（第二场）考生
	if err := svc.EndExamSession(s1.ID, "admin", false); err != nil {
		t.Fatal(err)
	}
	if list := gotNos(); len(list) != 1 || list[0] != "S003" {
		t.Fatalf("login options before second session = %v", list)
	}
	// 所有场次结束后回退为全部启用学生
	if err := svc.EndExamSession(s2.ID, "admin", false); err != nil {
		t.Fatal(err)
	}
	if list := gotNos(); len(list) != 3 {
		t.Fatalf("login options after all sessions ended = %v", list)
	}
}

func TestSessionRosterRejectsDisabledAndDeleted(t *testing.T) {
	svc, roomID := newSessionTestService(t)
	exam := newTestExam(t, svc, "名单校验")
	now := time.Now().UTC()
	start := fmtTime(now.Add(-time.Minute))
	end := fmtTime(now.Add(30 * time.Minute))

	// 禁用学生不能加入场次
	if _, err := svc.db.Exec(`UPDATE students SET status='disabled' WHERE exam_no='S002'`); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateExamSession(SessionInput{
		ExamID: exam.ID, RoomID: roomID("303"), Name: "禁用校验",
		StartAt: start, EndAt: end, StudentExamNos: []string{"S002"},
	}, "admin"); err == nil {
		t.Fatal("expected disabled student to be rejected")
	}

	// 已删除学生不能加入场次
	if err := svc.DeleteStudent("S001"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateExamSession(SessionInput{
		ExamID: exam.ID, RoomID: roomID("303"), Name: "删除校验",
		StartAt: start, EndAt: end, StudentExamNos: []string{"S001"},
	}, "admin"); err == nil {
		t.Fatal("expected deleted student to be rejected")
	}
}

func TestRunningSessionRosterUpdate(t *testing.T) {
	svc, roomID := newSessionTestService(t)
	exam := newTestExam(t, svc, "进行中调整名单")
	now := time.Now().UTC()
	start := now.Add(-1 * time.Minute)
	end := now.Add(30 * time.Minute)

	s1, err := svc.CreateExamSession(SessionInput{
		ExamID: exam.ID, RoomID: roomID("303"), Name: "第一场",
		StartAt: fmtTime(start), EndAt: fmtTime(end), StudentExamNos: []string{"S001"},
	}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	// 进行中可以新增考生，名称/时间保持不变
	updated, err := svc.UpdateExamSession(s1.ID, SessionInput{
		ExamID: exam.ID, RoomID: roomID("303"), Name: "改名不应生效",
		StartAt: fmtTime(now.Add(5 * time.Minute)), EndAt: fmtTime(end), StudentExamNos: []string{"S001", "S002"},
	}, "admin")
	if err != nil {
		t.Fatalf("add student while running: %v", err)
	}
	if updated.StudentCount != 2 || updated.Name != "第一场" || updated.StartAt != fmtTime(start) {
		t.Fatalf("unexpected updated session: %+v", updated)
	}
	got, err := svc.StudentGetExam("S002")
	if err != nil || got.Status != "running" || got.SessionID != s1.ID {
		t.Fatalf("newly added S002 should see running exam, got %+v err=%v", got, err)
	}

	// 已登录考生不能移除
	if _, _, err := svc.StudentLogin("S001", "张三", "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.UpdateExamSession(s1.ID, SessionInput{
		ExamID: exam.ID, RoomID: roomID("303"), Name: "第一场",
		StartAt: fmtTime(start), EndAt: fmtTime(end), StudentExamNos: []string{"S002"},
	}, "admin"); err == nil {
		t.Fatal("expected removing logged-in student to fail")
	}

	// 场次结束后不能修改名单
	if err := svc.EndExamSession(s1.ID, "admin", false); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.UpdateExamSession(s1.ID, SessionInput{
		ExamID: exam.ID, RoomID: roomID("303"), Name: "第一场",
		StartAt: fmtTime(start), EndAt: fmtTime(end), StudentExamNos: []string{"S001", "S002", "S003"},
	}, "admin"); err == nil {
		t.Fatal("expected updating ended session to fail")
	}
}

func TestServerEnforcesEndTimeAgainstClockTampering(t *testing.T) {
	svc, roomID := newSessionTestService(t)
	exam := newTestExam(t, svc, "时间防篡改")
	now := time.Now().UTC()
	sess, err := svc.CreateExamSession(SessionInput{
		ExamID: exam.ID, RoomID: roomID("303"), Name: "时间场",
		StartAt: fmtTime(now.Add(-1 * time.Minute)), EndAt: fmtTime(now.Add(30 * time.Minute)),
		StudentExamNos: []string{"S001"},
	}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.StudentSaveDraft("S001", map[string]json.RawMessage{"q1": json.RawMessage(`{"bool":true}`)}); err != nil {
		t.Fatal(err)
	}
	// 到达结束时间后，即使定时任务尚未把场次标记为 ended，服务端也应按结束时间拒绝保存、提交与试运行
	past := fmtTime(now.Add(-10 * time.Second))
	if _, err := svc.db.Exec(`UPDATE exam_sessions SET end_at=? WHERE id=?`, past, sess.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.StudentSaveDraft("S001", map[string]json.RawMessage{"q1": json.RawMessage(`{"bool":false}`)}); err == nil {
		t.Fatal("draft after end should be rejected")
	}
	if _, _, err := svc.StudentSubmit("S001", map[string]json.RawMessage{"q1": json.RawMessage(`{"bool":false}`)}, "", ""); err == nil {
		t.Fatal("submit after end should be rejected")
	}
	if _, err := svc.RunStudentCode("S001", "q1", "print(1)", nil, ""); err == nil || !strings.Contains(err.Error(), "未在进行中") {
		t.Fatalf("run after end should be rejected, got %v", err)
	}
	// 到点后服务端自动把已保存草稿交卷，不依赖学生端脚本
	svc.checkSessionTimeouts()
	var subStatus, answers string
	if err := svc.db.QueryRow(`SELECT status, answers_json FROM submissions WHERE session_id=? AND exam_no='S001'`, sess.ID).Scan(&subStatus, &answers); err != nil {
		t.Fatal(err)
	}
	if subStatus != "submitted" || !strings.Contains(answers, "true") {
		t.Fatalf("draft should be auto-submitted on end, got status=%s answers=%s", subStatus, answers)
	}
}
