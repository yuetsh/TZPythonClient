package service

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestPushNowBySessionAndExport(t *testing.T) {
	svc, roomID := newSessionTestService(t)
	exam := newTestExam(t, svc, "场次上报测试")
	now := time.Now().UTC()
	start, end := fmtTime(now.Add(-time.Minute)), fmtTime(now.Add(10*time.Minute))

	s1, err := svc.CreateExamSession(SessionInput{
		ExamID: exam.ID, RoomID: roomID("303"), Name: "第一场",
		StartAt: start, EndAt: end, StudentExamNos: []string{"S001"},
	}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	s2, err := svc.CreateExamSession(SessionInput{
		ExamID: exam.ID, RoomID: roomID("304"), Name: "第二场",
		StartAt: start, EndAt: end, StudentExamNos: []string{"S003"},
	}, "admin")
	if err != nil {
		t.Fatal(err)
	}

	answers := map[string]json.RawMessage{"q1": json.RawMessage(`{"bool":true}`)}
	if _, _, err := svc.StudentSubmit("S001", answers, "10.0.0.1", "test"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.StudentSubmit("S003", answers, "10.0.0.2", "test"); err != nil {
		t.Fatal(err)
	}

	// 导出包含场次字段
	exported, err := svc.ExportJSON(exam.ID)
	if err != nil {
		t.Fatal(err)
	}
	var recs []ReportRecord
	if err := json.Unmarshal(exported, &recs); err != nil {
		t.Fatal(err)
	}
	if len(recs) != 2 {
		t.Fatalf("export records = %d", len(recs))
	}
	seenExport := map[string]string{}
	for _, r := range recs {
		seenExport[r.SessionID] = r.SessionName
	}
	if seenExport[s1.ID] != "第一场" || seenExport[s2.ID] != "第二场" {
		t.Fatalf("export session fields unexpected: %+v", seenExport)
	}
	csvData, err := svc.ExportCSV(exam.ID)
	if err != nil || !strings.Contains(string(csvData), "场次") || !strings.Contains(string(csvData), "第一场") {
		t.Fatalf("csv missing session column: %v", err)
	}

	var mu sync.Mutex
	var batches []ReportBatch
	center := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var b ReportBatch
		if err := json.Unmarshal(body, &b); err != nil {
			t.Errorf("bad batch: %v", err)
		}
		mu.Lock()
		batches = append(batches, b)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":0,"message":"ok"}`))
	}))
	defer center.Close()

	if err := svc.SaveReportConfig(ReportConfig{
		URL: center.URL, Token: "tok", School: "测试学校", RoomName: "1号机房",
	}, "admin"); err != nil {
		t.Fatal(err)
	}

	total, err := svc.PushNow()
	if err != nil {
		t.Fatalf("push: %v", err)
	}
	if total != 2 {
		t.Fatalf("pushed = %d, want 2", total)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(batches) != 2 {
		t.Fatalf("batches = %d, want 2", len(batches))
	}
	seen := map[string]string{}
	for _, b := range batches {
		if len(b.Records) != 1 {
			t.Fatalf("batch records = %d, want 1", len(b.Records))
		}
		seen[b.SessionID] = b.SessionName
		if b.Records[0].SessionID != b.SessionID || b.Records[0].SessionName != b.SessionName {
			t.Fatalf("record session mismatch: batch=%+v rec=%+v", b, b.Records[0])
		}
	}
	if seen[s1.ID] != "第一场" || seen[s2.ID] != "第二场" {
		t.Fatalf("batches session fields unexpected: %+v", seen)
	}
	// 已全部同步，再次推送不产生批次
	if n, err := svc.PushNow(); err != nil || n != 0 {
		t.Fatalf("second push = %d, %v", n, err)
	}
}

func TestPushNowRequiresAllGraded(t *testing.T) {
	svc, roomID := newSessionTestService(t)
	exam := newTestExam(t, svc, "未全部阅卷检查")
	now := time.Now().UTC()
	start, end := fmtTime(now.Add(-time.Minute)), fmtTime(now.Add(10*time.Minute))

	if _, err := svc.CreateExamSession(SessionInput{
		ExamID: exam.ID, RoomID: roomID("303"), Name: "第一场",
		StartAt: start, EndAt: end, StudentExamNos: []string{"S001"},
	}, "admin"); err != nil {
		t.Fatal(err)
	}
	answers := map[string]json.RawMessage{"q1": json.RawMessage(`{"bool":true}`)}
	if _, _, err := svc.StudentSubmit("S001", answers, "10.0.0.1", "test"); err != nil {
		t.Fatal(err)
	}

	called := 0
	center := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called++
		_, _ = w.Write([]byte(`{"code":0,"message":"ok"}`))
	}))
	defer center.Close()
	if err := svc.SaveReportConfig(ReportConfig{URL: center.URL, Token: "tok", School: "测试学校", RoomName: "1号机房"}, "admin"); err != nil {
		t.Fatal(err)
	}

	// 模拟仍有试卷未完成阅卷
	if _, err := svc.db.Exec(`UPDATE submissions SET grading_status='pending_grade' WHERE exam_no='S001'`); err != nil {
		t.Fatal(err)
	}
	if n, err := svc.PushNow(); err == nil || n != 0 || !strings.Contains(err.Error(), "未完成阅卷") {
		t.Fatalf("PushNow with ungraded = %d, %v; want error 未完成阅卷", n, err)
	}
	if called != 0 {
		t.Fatalf("center should not be called when ungraded, called=%d", called)
	}

	// 全部阅卷完成后允许上报
	if _, err := svc.db.Exec(`UPDATE submissions SET grading_status='graded' WHERE exam_no='S001'`); err != nil {
		t.Fatal(err)
	}
	if n, err := svc.PushNow(); err != nil || n != 1 {
		t.Fatalf("PushNow after graded = %d, %v; want 1", n, err)
	}
	if called != 1 {
		t.Fatalf("center called = %d, want 1", called)
	}
}
