package service

import (
	"strings"
	"testing"
	"time"
)

func TestStudentLoginWindowAndRoster(t *testing.T) {
	svc, roomID := newSessionTestService(t)
	exam := newTestExam(t, svc, "登录窗口")
	now := time.Now().UTC()

	// S001 的场次 2 小时后开考：还未到登录时间
	if _, err := svc.CreateExamSession(SessionInput{
		ExamID: exam.ID, RoomID: roomID("303"), Name: "下午场",
		StartAt: fmtTime(now.Add(2 * time.Hour)), EndAt: fmtTime(now.Add(3 * time.Hour)),
		StudentExamNos: []string{"S001"},
	}, "admin"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.StudentLogin("S001", "张三", "10.0.0.1"); err == nil || !strings.Contains(err.Error(), "尚未到登录时间") {
		t.Fatalf("login too early should fail, got %v", err)
	}

	// S002 的场次已结束
	if _, err := svc.CreateExamSession(SessionInput{
		ExamID: exam.ID, RoomID: roomID("304"), Name: "上午场",
		StartAt: fmtTime(now.Add(-2 * time.Hour)), EndAt: fmtTime(now.Add(-time.Hour)),
		StudentExamNos: []string{"S002"},
	}, "admin"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.StudentLogin("S002", "李四", "10.0.0.2"); err == nil || !strings.Contains(err.Error(), "已结束") {
		t.Fatalf("ended session login should fail, got %v", err)
	}

	// S003 不在任何场次名单
	if _, _, err := svc.StudentLogin("S003", "王五", "10.0.0.3"); err == nil || !strings.Contains(err.Error(), "不在当前考试场次") {
		t.Fatalf("student not in roster should fail, got %v", err)
	}
}

func TestStudentLoginMachineBindingAndMonitor(t *testing.T) {
	svc, roomID := newSessionTestService(t)
	exam := newTestExam(t, svc, "机位绑定")
	now := time.Now().UTC()
	sess, err := svc.CreateExamSession(SessionInput{
		ExamID: exam.ID, RoomID: roomID("303"), Name: "第一场",
		StartAt: fmtTime(now.Add(-time.Minute)), EndAt: fmtTime(now.Add(30 * time.Minute)),
		StudentExamNos: []string{"S001", "S002"},
	}, "admin")
	if err != nil {
		t.Fatal(err)
	}

	first, _, err := svc.StudentLoginWithUA("S001", "张三", "10.0.0.1", "TestUA")
	if err != nil {
		t.Fatal(err)
	}
	// 别的考生不能在已绑定的机位登录
	if _, _, err := svc.StudentLogin("S002", "李四", "10.0.0.1"); err == nil || !strings.Contains(err.Error(), "该机位已绑定其他考生") {
		t.Fatalf("occupied machine login should fail, got %v", err)
	}
	token2, _, err := svc.StudentLogin("S002", "李四", "10.0.0.2")
	if err != nil {
		t.Fatal(err)
	}
	// 同一考号换机被拒绝
	if _, _, err := svc.StudentLogin("S001", "张三", "10.0.0.3"); err == nil || !strings.Contains(err.Error(), "其他机位") {
		t.Fatalf("relogin from another machine should fail, got %v", err)
	}
	// 同一机位重新登录替换旧会话
	token1b, _, err := svc.StudentLogin("S001", "张三", "10.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, ok := svc.GetSession("student", first); ok {
		t.Fatal("old session should be invalidated")
	}

	m, err := svc.GetSessionMonitor(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if m.StudentCount != 2 || m.BoundCount != 2 || m.OnlineCount != 2 {
		t.Fatalf("monitor counts = %+v", m)
	}
	var s1 SessionMonitorStudent
	for _, st := range m.Students {
		if st.ExamNo == "S001" {
			s1 = st
		}
	}
	if s1.IP != "10.0.0.1" || s1.BoundAt == "" || !s1.Online || s1.Name != "张三" {
		t.Fatalf("S001 monitor row = %+v", s1)
	}
	foundReject := false
	for _, ev := range m.Events {
		if ev.ExamNo == "S002" && ev.IP == "10.0.0.1" && ev.Result == "reject" && strings.Contains(ev.Reason, "机位") {
			foundReject = true
		}
		if ev.ExamNo == "S001" && ev.Result == "ok" && ev.UA == "TestUA" {
			foundReject = foundReject || false
		}
	}
	if !foundReject {
		t.Fatalf("monitor should include occupied-machine reject event: %+v", m.Events)
	}

	// 监考解除绑定后，学生当前登录下线，可从新机位重新登录
	if err := svc.UnbindStudentSession(sess.ID, "S001", "admin"); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := svc.GetSession("student", token1b); ok {
		t.Fatal("unbound student session should be invalidated")
	}
	if _, _, ok := svc.GetSession("student", token2); !ok {
		t.Fatal("other student's session should stay valid")
	}
	if _, _, err := svc.StudentLogin("S001", "张三", "10.0.0.3"); err != nil {
		t.Fatalf("login from new machine after unbind should succeed: %v", err)
	}
}

func TestStudentLoginBindingIsPerSession(t *testing.T) {
	svc, roomID := newSessionTestService(t)
	exam := newTestExam(t, svc, "多场次")
	now := time.Now().UTC()
	s1, err := svc.CreateExamSession(SessionInput{
		ExamID: exam.ID, RoomID: roomID("303"), Name: "第一场",
		StartAt: fmtTime(now.Add(-time.Minute)), EndAt: fmtTime(now.Add(10 * time.Minute)),
		StudentExamNos: []string{"S001"},
	}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	token1, _, err := svc.StudentLogin("S001", "张三", "10.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.EndExamSession(s1.ID, "admin", false); err != nil {
		t.Fatal(err)
	}

	// 同一机房下一场在 30 分钟内开考：新场次重新绑定机位，不受上一场影响
	s2, err := svc.CreateExamSession(SessionInput{
		ExamID: exam.ID, RoomID: roomID("303"), Name: "第二场",
		StartAt: fmtTime(now.Add(5 * time.Minute)), EndAt: fmtTime(now.Add(30 * time.Minute)),
		StudentExamNos: []string{"S001"},
	}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	token2, _, err := svc.StudentLogin("S001", "张三", "10.0.0.2")
	if err != nil {
		t.Fatalf("next session should allow binding a new machine: %v", err)
	}
	if _, _, ok := svc.GetSession("student", token1); ok {
		t.Fatal("old session token should be invalidated by new login")
	}
	if _, _, err := svc.StudentLogin("S001", "张三", "10.0.0.1"); err == nil || !strings.Contains(err.Error(), "其他机位") {
		t.Fatalf("second session should stay bound to its own machine, got %v", err)
	}

	var ip1, ip2 string
	if err := svc.db.QueryRow(`SELECT ip FROM student_login_bindings WHERE session_id=? AND exam_no='S001'`, s1.ID).Scan(&ip1); err != nil {
		t.Fatal(err)
	}
	if err := svc.db.QueryRow(`SELECT ip FROM student_login_bindings WHERE session_id=? AND exam_no='S001'`, s2.ID).Scan(&ip2); err != nil {
		t.Fatal(err)
	}
	if ip1 != "10.0.0.1" || ip2 != "10.0.0.2" {
		t.Fatalf("bindings should be independent per session: s1=%q s2=%q", ip1, ip2)
	}
	if _, _, ok := svc.GetSession("student", token2); !ok {
		t.Fatal("new session token should be valid")
	}
}
