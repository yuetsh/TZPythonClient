package service

import (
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

	list, err := svc.ListSubmissions(exam.ID, "all", "")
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

	list, err = svc.ListSubmissions(exam.ID, "unsubmitted", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("unsubmitted view should include both sessions, got %+v", list)
	}
}
