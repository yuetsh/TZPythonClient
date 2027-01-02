package service

import (
	"encoding/json"
	"testing"
	"time"
)

func TestStudentSoftDeleteAndRestore(t *testing.T) {
	svc, roomID := newSessionTestService(t)
	exam := newTestExam(t, svc, "软删除测试")
	now := time.Now().UTC()
	sess, err := svc.CreateExamSession(SessionInput{
		ExamID: exam.ID, RoomID: roomID("303"), Name: "第一场",
		StartAt: fmtTime(now.Add(-time.Minute)), EndAt: fmtTime(now.Add(30 * time.Minute)),
		StudentExamNos: []string{"S001", "S002"},
	}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	answers := map[string]json.RawMessage{"q1": json.RawMessage(`{"bool":true}`)}
	if _, _, err := svc.StudentSubmit("S001", sess.ID, answers, "10.0.0.1", "test"); err != nil {
		t.Fatal(err)
	}

	// 删除学生：软删除，不再出现在正常列表，但保留在学生行与场次名单中
	if err := svc.DeleteStudent("S001"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if err := svc.DeleteStudent("S001"); err == nil {
		t.Fatal("second delete should return not found")
	}
	list, err := svc.ListStudents("", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, st := range list {
		if st.ExamNo == "S001" {
			t.Fatal("deleted student should not be in active list")
		}
	}
	deleted, err := svc.ListDeletedStudents("", "", "", "")
	if err != nil || len(deleted) != 1 || deleted[0].ExamNo != "S001" || deleted[0].Name != "张三" || deleted[0].DeletedAt == "" {
		t.Fatalf("deleted list = %+v err=%v", deleted, err)
	}

	// 已删除学生不能登录
	if _, _, err := svc.StudentLogin("S001", "张三", "10.0.0.2"); err == nil {
		t.Fatal("deleted student should not login")
	}

	// 历史场次名单、人数、提交与导出中的姓名/学校/班级都保留
	got, err := svc.GetExamSession(sess.ID)
	if err != nil || got.StudentCount != 2 || len(got.Students) != 2 {
		t.Fatalf("session after delete = %+v err=%v", got, err)
	}
	foundName := false
	for _, st := range got.Students {
		if st.ExamNo == "S001" && st.Name == "张三" && st.ClassName == "一班" {
			foundName = true
		}
	}
	if !foundName {
		t.Fatalf("deleted student info missing in session roster: %+v", got.Students)
	}
	if rows := exportRows(t, svc, exam.ID); len(rows) != 2 || rows[1][2] != "张三" || rows[1][1] != "一班" {
		t.Fatalf("export after delete: %v", rows)
	}
	// 恢复后可重新登录、重新出现在列表
	if err := svc.RestoreStudent("S001"); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if err := svc.RestoreStudent("S001"); err != nil {
		t.Fatalf("restore active student should be no-op: %v", err)
	}
	if err := svc.RestoreStudent("S999"); err == nil {
		t.Fatal("restore unknown student should fail")
	}
	if _, _, err := svc.StudentLogin("S001", "张三", "10.0.0.2"); err != nil {
		t.Fatalf("restored student should login: %v", err)
	}
	list, _ = svc.ListStudents("", "", "", "")
	found := false
	for _, st := range list {
		if st.ExamNo == "S001" {
			found = true
		}
	}
	if !found {
		t.Fatal("restored student should appear in active list")
	}

	// 重新导入同一考号同样会恢复
	if err := svc.DeleteStudent("S001"); err != nil {
		t.Fatal(err)
	}
	if imported, errs, err := svc.ImportStudents([]ImportRow{{ExamNo: "S001", Name: "张三", ClassName: "一班", RoomID: "303"}}, false); err != nil || imported != 1 || len(errs) != 0 {
		t.Fatalf("reimport: imported=%d errs=%v err=%v", imported, errs, err)
	}
	if _, _, err := svc.StudentLogin("S001", "张三", "10.0.0.2"); err != nil {
		t.Fatalf("reimported student should login: %v", err)
	}
	// 收卷后，即使考生已被软删除，上报批次也应保留其姓名和班级。
	if err := svc.EndExamSession(sess.ID, "admin", false); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteStudent("S001"); err != nil {
		t.Fatal(err)
	}
	batch, _, err := svc.buildReportBatch(exam.ID, sess.ID, sess.Name, ReportConfig{RoomID: "room-1", School: "测试学校", RoomName: "1号机房"})
	if err != nil || len(batch.Records) != 1 || batch.Records[0].Name != "张三" || batch.Records[0].ClassName != "一班" {
		t.Fatalf("report after delete = %+v err=%v", batch.Records, err)
	}
}

func TestReplaceImportSoftDeletesMissingStudents(t *testing.T) {
	svc, roomID := newSessionTestService(t)
	exam := newTestExam(t, svc, "替换导入测试")
	now := time.Now().UTC()
	sess, err := svc.CreateExamSession(SessionInput{
		ExamID: exam.ID, RoomID: roomID("303"), Name: "第一场",
		StartAt: fmtTime(now.Add(-time.Minute)), EndAt: fmtTime(now.Add(30 * time.Minute)),
		StudentExamNos: []string{"S001"},
	}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	answers := map[string]json.RawMessage{"q1": json.RawMessage(`{"bool":true}`)}
	if _, _, err := svc.StudentSubmit("S001", sess.ID, answers, "10.0.0.1", "test"); err != nil {
		t.Fatal(err)
	}

	// 全量替换为只含 S003 的名单：S001/S002 变为已删除，但场次名单与提交保留
	if imported, errs, err := svc.ImportStudents([]ImportRow{{ExamNo: "S003", Name: "王五", ClassName: "二班", RoomID: "304"}}, true); err != nil || imported != 1 || len(errs) != 0 {
		t.Fatalf("replace import: imported=%d errs=%v err=%v", imported, errs, err)
	}
	active, err := svc.ListStudents("", "", "", "")
	if err != nil || len(active) != 1 || active[0].ExamNo != "S003" {
		t.Fatalf("active after replace = %+v err=%v", active, err)
	}
	deleted, err := svc.ListDeletedStudents("", "", "", "")
	if err != nil || len(deleted) != 2 {
		t.Fatalf("deleted after replace = %+v err=%v", deleted, err)
	}
	got, err := svc.GetExamSession(sess.ID)
	if err != nil || got.StudentCount != 1 || got.Students[0].Name != "张三" {
		t.Fatalf("session roster lost after replace import: %+v err=%v", got, err)
	}
	if rows := exportRows(t, svc, exam.ID); len(rows) != 2 || rows[1][2] != "张三" {
		t.Fatalf("export lost name: %v", rows)
	}
}

func TestExamSubmittedExamNos(t *testing.T) {
	svc, roomID := newSessionTestService(t)
	exam := newTestExam(t, svc, "已提交考号测试")
	other := newTestExam(t, svc, "另一张试卷")
	now := time.Now().UTC()
	s1, err := svc.CreateExamSession(SessionInput{
		ExamID: exam.ID, RoomID: roomID("303"), Name: "第一场",
		StartAt: fmtTime(now.Add(-time.Minute)), EndAt: fmtTime(now.Add(30 * time.Minute)),
		StudentExamNos: []string{"S001", "S002"},
	}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	s2, err := svc.CreateExamSession(SessionInput{
		ExamID: other.ID, RoomID: roomID("303"), Name: "另一卷场",
		StartAt: fmtTime(now.Add(2 * time.Hour)), EndAt: fmtTime(now.Add(3 * time.Hour)),
		StudentExamNos: []string{"S003"},
	}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	answers := map[string]json.RawMessage{"q1": json.RawMessage(`{"bool":true}`)}
	if _, _, err := svc.StudentSubmit("S001", s1.ID, answers, "10.0.0.1", "test"); err != nil {
		t.Fatal(err)
	}
	nos, err := svc.ExamSubmittedExamNos(exam.ID)
	if err != nil || len(nos) != 1 || nos[0] != "S001" {
		t.Fatalf("submitted exam nos = %v err=%v", nos, err)
	}
	otherNos, err := svc.ExamSubmittedExamNos(other.ID)
	if err != nil || len(otherNos) != 0 {
		t.Fatalf("other exam submitted nos = %v err=%v", otherNos, err)
	}
	_ = s1
	_ = s2
}
