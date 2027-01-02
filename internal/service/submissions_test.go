package service

import (
	"encoding/json"
	"testing"
	"time"
)

func TestListSubmissionsAcrossMultipleSessions(t *testing.T) {
	svc, roomID := newSessionTestService(t)
	exam := newTestExam(t, svc, "多场次试卷")
	now := time.Now().UTC()

	s1, err := svc.CreateExamSession(SessionInput{
		ExamID: exam.ID, RoomID: roomID("303"), Name: "进行中场",
		StartAt: fmtTime(now.Add(-1 * time.Minute)), EndAt: fmtTime(now.Add(30 * time.Minute)),
		StudentExamNos: []string{"S001"},
	}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	s2, err := svc.CreateExamSession(SessionInput{
		ExamID: exam.ID, RoomID: roomID("303"), Name: "未开始场",
		StartAt: fmtTime(now.Add(40 * time.Minute)), EndAt: fmtTime(now.Add(100 * time.Minute)),
		StudentExamNos: []string{"S002"},
	}, "admin")
	if err != nil {
		t.Fatal(err)
	}

	list, err := svc.ListSubmissions(exam.ID, "", "all", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("all view should include both sessions, got %+v", list)
	}
	byNo := map[string]SubmissionListItem{}
	for _, it := range list {
		byNo[it.ExamNo] = it
	}
	if it := byNo["S001"]; it.SessionID != s1.ID || it.SessionName != "进行中场" {
		t.Fatalf("unexpected S001 item: %+v", it)
	}
	if it := byNo["S002"]; it.SessionID != s2.ID || it.SessionName != "未开始场" {
		t.Fatalf("unexpected S002 item: %+v", it)
	}

	list, err = svc.ListSubmissions(exam.ID, "", "unsubmitted", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("unsubmitted view should include both sessions, got %+v", list)
	}

	// 按场次筛选
	byS1, err := svc.ListSubmissions(exam.ID, s1.ID, "all", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(byS1) != 1 || byS1[0].ExamNo != "S001" {
		t.Fatalf("session filter should return only S001, got %+v", byS1)
	}
	byS2, err := svc.ListSubmissions(exam.ID, s2.ID, "unsubmitted", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(byS2) != 1 || byS2[0].ExamNo != "S002" {
		t.Fatalf("session filter should return only S002, got %+v", byS2)
	}
	// 只传场次不传考试也能按该场次所属考试筛选
	bySessionOnly, err := svc.ListSubmissions("", s2.ID, "all", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(bySessionOnly) != 1 || bySessionOnly[0].ExamNo != "S002" || bySessionOnly[0].ExamID != exam.ID {
		t.Fatalf("session-only filter failed, got %+v", bySessionOnly)
	}
}

func TestListExamStudentsMultiSessionDedupe(t *testing.T) {
	svc, roomID := newSessionTestService(t)
	exam := newTestExam(t, svc, "补考试卷")
	now := time.Now().UTC()

	// 第一场已结束，S001 已提交
	s1, err := svc.CreateExamSession(SessionInput{
		ExamID: exam.ID, RoomID: roomID("303"), Name: "第一场",
		StartAt: fmtTime(now.Add(-90 * time.Minute)), EndAt: fmtTime(now.Add(-30 * time.Minute)),
		StudentExamNos: []string{"S001"},
	}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	ts := nowStr()
	if _, err := svc.db.Exec(`INSERT INTO submissions(session_id, exam_id, exam_no, answers_json, status, grading_status, revision, client_uuid, started_at, submitted_at, ip, ua, synced, created_at, updated_at)
		VALUES(?,?,?,'{}','submitted','graded',1,'cu1',?,?,'','',0,?,?)`, s1.ID, exam.ID, "S001", ts, ts, ts, ts); err != nil {
		t.Fatal(err)
	}

	all, err := svc.ListSubmissions(exam.ID, "", "all", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 1 || all[0].Status != "submitted" || all[0].SessionID != s1.ID {
		t.Fatalf("expected S001 submitted in first session, got %+v", all)
	}
	unsub, err := svc.ListSubmissions(exam.ID, "", "unsubmitted", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(unsub) != 0 {
		t.Fatalf("submitted student should not appear in unsubmitted view, got %+v", unsub)
	}

	// 新增补考场次（未开始）：S001 补考、S002 正常
	s2, err := svc.CreateExamSession(SessionInput{
		ExamID: exam.ID, RoomID: roomID("303"), Name: "补考",
		StartAt: fmtTime(now.Add(40 * time.Minute)), EndAt: fmtTime(now.Add(100 * time.Minute)),
		StudentExamNos: []string{"S001", "S002"},
	}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	all, err = svc.ListSubmissions(exam.ID, "", "all", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 {
		t.Fatalf("all view should list both students once, got %+v", all)
	}
	for _, it := range all {
		if it.SessionID != s2.ID || it.SessionName != "补考" {
			t.Fatalf("expected current (upcoming makeup) session for %s, got %+v", it.ExamNo, it)
		}
	}
	unsub, err = svc.ListSubmissions(exam.ID, "", "unsubmitted", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(unsub) != 2 {
		t.Fatalf("makeup session students should appear as unsubmitted, got %+v", unsub)
	}

	// 选择「全部考试」时名单视图应返回空列表
	if list, err := svc.ListSubmissions("", "", "all", ""); err != nil || len(list) != 0 {
		t.Fatalf("all exams roster view should be empty, got %+v err=%v", list, err)
	}
}

func TestListExamStudentsStatusMatrix(t *testing.T) {
	svc, roomID := newSessionTestService(t)
	exam := newTestExam(t, svc, "状态检查")
	now := time.Now().UTC()
	sess, err := svc.CreateExamSession(SessionInput{
		ExamID: exam.ID, RoomID: roomID("303"), Name: "进行中",
		StartAt: fmtTime(now.Add(-1 * time.Minute)), EndAt: fmtTime(now.Add(30 * time.Minute)),
		StudentExamNos: []string{"S001", "S002", "S003"},
	}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	statusOf := func() map[string]string {
		list, err := svc.ListSubmissions(exam.ID, "", "all", "")
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]string{}
		for _, it := range list {
			out[it.ExamNo] = it.Status
		}
		return out
	}

	// 未登录且无草稿：未登录未作答
	if st := statusOf(); st["S001"] != "unsubmitted" || st["S002"] != "unsubmitted" || st["S003"] != "unsubmitted" {
		t.Fatalf("initial statuses = %v", st)
	}
	// 已登录未作答
	token, _, err := svc.StudentLogin("S001", studentLoginCode(t, svc, "S001"), "10.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	if st := statusOf(); st["S001"] != "online" {
		t.Fatalf("after login = %v", st)
	}
	// 已登录且有草稿：作答中
	if err := svc.StudentSaveDraft("S001", sess.ID, map[string]json.RawMessage{"q1": json.RawMessage(`{"bool":true}`)}); err != nil {
		t.Fatal(err)
	}
	if st := statusOf(); st["S001"] != "draft" {
		t.Fatalf("after draft = %v", st)
	}
	// 退出登录后保留草稿，不再显示作答中
	svc.DeleteSession("student", token)
	if st := statusOf(); st["S001"] != "draft_offline" {
		t.Fatalf("after logout = %v", st)
	}
	// 未提交学生视图仍包含离线草稿学生
	unsub, err := svc.ListSubmissions(exam.ID, "", "unsubmitted", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(unsub) != 3 {
		t.Fatalf("unsubmitted view should include offline draft, got %+v", unsub)
	}
	// 重新登录后恢复作答中
	if _, _, err := svc.StudentLogin("S001", studentLoginCode(t, svc, "S001"), "10.0.0.2"); err != nil {
		t.Fatal(err)
	}
	if st := statusOf(); st["S001"] != "draft" {
		t.Fatalf("after re-login = %v", st)
	}
	// 已提交状态不受登录态影响
	if _, _, err := svc.StudentSubmit("S001", sess.ID, nil, "10.0.0.2", "test"); err != nil {
		t.Fatal(err)
	}
	if st := statusOf(); st["S001"] != "submitted" {
		t.Fatalf("after submit = %v", st)
	}
	// 登录了但已退出且无草稿：未登录未作答
	token2, _, err := svc.StudentLogin("S002", studentLoginCode(t, svc, "S002"), "10.0.0.3")
	if err != nil {
		t.Fatal(err)
	}
	if st := statusOf(); st["S002"] != "online" {
		t.Fatalf("S002 after login = %v", st)
	}
	svc.DeleteSession("student", token2)
	if st := statusOf(); st["S002"] != "unsubmitted" {
		t.Fatalf("S002 after logout = %v", st)
	}
	// 学生被禁用显示已禁用
	if _, err := svc.db.Exec(`UPDATE students SET status='disabled' WHERE exam_no='S003'`); err != nil {
		t.Fatal(err)
	}
	if st := statusOf(); st["S003"] != "disabled" {
		t.Fatalf("disabled student status = %v", st)
	}
	// 学生被删除显示已删除
	if err := svc.DeleteStudent("S003"); err != nil {
		t.Fatal(err)
	}
	if st := statusOf(); st["S003"] != "deleted" {
		t.Fatalf("deleted student status = %v", st)
	}
}

func TestListExamStudentsEndedSessionStatus(t *testing.T) {
	svc, roomID := newSessionTestService(t)
	exam := newTestExam(t, svc, "结束状态检查")
	now := time.Now().UTC()
	s, err := svc.CreateExamSession(SessionInput{
		ExamID: exam.ID, RoomID: roomID("303"), Name: "进行中",
		StartAt: fmtTime(now.Add(-1 * time.Minute)), EndAt: fmtTime(now.Add(30 * time.Minute)),
		StudentExamNos: []string{"S001", "S002"},
	}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	statusOf := func() map[string]string {
		list, err := svc.ListSubmissions(exam.ID, "", "all", "")
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]string{}
		for _, it := range list {
			out[it.ExamNo] = it.Status
		}
		return out
	}
	if _, _, err := svc.StudentLogin("S001", studentLoginCode(t, svc, "S001"), "10.0.0.1"); err != nil {
		t.Fatal(err)
	}
	if st := statusOf(); st["S001"] != "online" || st["S002"] != "unsubmitted" {
		t.Fatalf("running statuses = %v", st)
	}
	if _, _, err := svc.StudentSubmit("S002", s.ID, map[string]json.RawMessage{"q1": json.RawMessage(`{"bool":true}`)}, "10.0.0.2", "test"); err != nil {
		t.Fatal(err)
	}
	if err := svc.EndExamSession(s.ID, "admin", false); err != nil {
		t.Fatal(err)
	}
	// 场次结束后：已提交仍为已提交，未提交（即使仍在线）显示缺考
	if st := statusOf(); st["S001"] != "absent" || st["S002"] != "submitted" {
		t.Fatalf("ended statuses = %v", st)
	}
	// 缺考仍在“未提交学生”视图中
	unsub, err := svc.ListSubmissions(exam.ID, "", "unsubmitted", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(unsub) != 1 || unsub[0].ExamNo != "S001" || unsub[0].Status != "absent" {
		t.Fatalf("unsubmitted after end = %+v", unsub)
	}
}

func TestListExamStudentsHeartbeatTimeout(t *testing.T) {
	svc, roomID := newSessionTestService(t)
	exam := newTestExam(t, svc, "心跳检查")
	now := time.Now().UTC()
	sess, err := svc.CreateExamSession(SessionInput{
		ExamID: exam.ID, RoomID: roomID("303"), Name: "进行中",
		StartAt: fmtTime(now.Add(-1 * time.Minute)), EndAt: fmtTime(now.Add(30 * time.Minute)),
		StudentExamNos: []string{"S001"},
	}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	statusOf := func() string {
		list, err := svc.ListSubmissions(exam.ID, "", "all", "")
		if err != nil {
			t.Fatal(err)
		}
		if len(list) != 1 {
			t.Fatalf("expected 1 student, got %+v", list)
		}
		return list[0].Status
	}
	token, _, err := svc.StudentLogin("S001", studentLoginCode(t, svc, "S001"), "10.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	if st := statusOf(); st != "online" {
		t.Fatalf("after login = %s", st)
	}
	if err := svc.StudentSaveDraft("S001", sess.ID, map[string]json.RawMessage{"q1": json.RawMessage(`{"bool":true}`)}); err != nil {
		t.Fatal(err)
	}
	if st := statusOf(); st != "draft" {
		t.Fatalf("after draft = %s", st)
	}
	// 关页/断网超过心跳窗口：即使在登录态也不再显示作答中
	stale := fmtTime(now.Add(-studentOnlineWindow - 5*time.Second))
	if _, err := svc.db.Exec(`UPDATE sessions SET last_seen_at=? WHERE kind='student' AND subject='S001'`, stale); err != nil {
		t.Fatal(err)
	}
	if st := statusOf(); st != "draft_offline" {
		t.Fatalf("after heartbeat timeout = %s", st)
	}
	// 恢复心跳（学生页内网轮询会持续刷新）后恢复作答中
	svc.TouchSession("student", token)
	if st := statusOf(); st != "draft" {
		t.Fatalf("after heartbeat resumed = %s", st)
	}
}

func TestListExamStudentsOnlineScopedToExam(t *testing.T) {
	svc, roomID := newSessionTestService(t)
	now := time.Now().UTC()

	otherExam := newTestExam(t, svc, "另一场考试")
	if _, err := svc.CreateExamSession(SessionInput{
		ExamID: otherExam.ID, RoomID: roomID("303"), Name: "进行中",
		StartAt: fmtTime(now.Add(-1 * time.Minute)), EndAt: fmtTime(now.Add(30 * time.Minute)),
		StudentExamNos: []string{"S003"},
	}, "admin"); err != nil {
		t.Fatal(err)
	}
	targetExam := newTestExam(t, svc, "待考考试")
	if _, err := svc.CreateExamSession(SessionInput{
		ExamID: targetExam.ID, RoomID: roomID("303"), Name: "未开始",
		StartAt: fmtTime(now.Add(40 * time.Minute)), EndAt: fmtTime(now.Add(100 * time.Minute)),
		StudentExamNos: []string{"S003"},
	}, "admin"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.StudentLogin("S003", studentLoginCode(t, svc, "S003"), "10.0.0.9"); err != nil {
		t.Fatal(err)
	}
	list, err := svc.ListSubmissions(targetExam.ID, "", "all", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Status != "unsubmitted" {
		t.Fatalf("student logged in for another exam should not be marked online, got %+v", list)
	}
}
