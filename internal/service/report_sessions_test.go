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
	if _, _, err := svc.StudentSubmit("S001", s1.ID, answers, "10.0.0.1", "test"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.StudentSubmit("S003", s2.ID, answers, "10.0.0.2", "test"); err != nil {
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

	for _, ss := range []*Session{s1, s2} {
		if err := svc.EndExamSession(ss.ID, "admin", false); err != nil {
			t.Fatal(err)
		}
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
		writeReceipt(w, b)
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
	exam := newTestExam(t, svc, "未全部判分检查")
	now := time.Now().UTC()
	start, end := fmtTime(now.Add(-time.Minute)), fmtTime(now.Add(10*time.Minute))

	sess, err := svc.CreateExamSession(SessionInput{
		ExamID: exam.ID, RoomID: roomID("303"), Name: "第一场",
		StartAt: start, EndAt: end, StudentExamNos: []string{"S001"},
	}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	answers := map[string]json.RawMessage{"q1": json.RawMessage(`{"bool":true}`)}
	if _, _, err := svc.StudentSubmit("S001", sess.ID, answers, "10.0.0.1", "test"); err != nil {
		t.Fatal(err)
	}

	if err := svc.EndExamSession(sess.ID, "admin", false); err != nil {
		t.Fatal(err)
	}
	called := 0
	center := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called++
		var b ReportBatch
		if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
			t.Error(err)
		}
		writeReceipt(w, b)
	}))
	defer center.Close()
	if err := svc.SaveReportConfig(ReportConfig{URL: center.URL, Token: "tok", School: "测试学校", RoomName: "1号机房"}, "admin"); err != nil {
		t.Fatal(err)
	}

	// 模拟仍有试卷未完成判分
	if _, err := svc.db.Exec(`UPDATE submissions SET grading_status='grading' WHERE exam_no='S001'`); err != nil {
		t.Fatal(err)
	}
	if n, err := svc.PushNow(); err == nil || n != 0 || !strings.Contains(err.Error(), "未完成判分") {
		t.Fatalf("PushNow with ungraded = %d, %v; want error 未完成判分", n, err)
	}
	if called != 0 {
		t.Fatalf("center should not be called when ungraded, called=%d", called)
	}

	// 全部判分完成后允许上报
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

func TestRescoreAfterReportResyncsWithScoreVersion(t *testing.T) {
	svc, roomID := newSessionTestService(t)
	exam := newTestExam(t, svc, "改分后重报测试")
	now := time.Now().UTC()
	sess, err := svc.CreateExamSession(SessionInput{
		ExamID: exam.ID, RoomID: roomID("303"), Name: "第一场",
		StartAt: fmtTime(now.Add(-time.Minute)), EndAt: fmtTime(now.Add(10 * time.Minute)),
		StudentExamNos: []string{"S001"},
	}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.StudentSubmit("S001", sess.ID, map[string]json.RawMessage{"q1": json.RawMessage(`{"bool":true}`)}, "10.0.0.1", "test"); err != nil {
		t.Fatal(err)
	}

	if err := svc.EndExamSession(sess.ID, "admin", false); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var batches []ReportBatch
	center := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b ReportBatch
		if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
			t.Errorf("bad batch: %v", err)
		}
		mu.Lock()
		batches = append(batches, b)
		mu.Unlock()
		writeReceipt(w, b)
	}))
	defer center.Close()
	if err := svc.SaveReportConfig(ReportConfig{URL: center.URL, Token: "tok", School: "测试学校", RoomName: "1号机房"}, "admin"); err != nil {
		t.Fatal(err)
	}

	if n, err := svc.PushNow(); err != nil || n != 1 {
		t.Fatalf("first push = %d, %v", n, err)
	}
	var id int64
	var rev, scoreVer, syncedVer int
	if err := svc.db.QueryRow(`SELECT id, revision, score_version, synced_version FROM submissions WHERE exam_no='S001'`).Scan(&id, &rev, &scoreVer, &syncedVer); err != nil {
		t.Fatal(err)
	}
	if scoreVer < 1 || syncedVer != scoreVer {
		t.Fatalf("after first push score_version=%d synced_version=%d", scoreVer, syncedVer)
	}
	baseVer := scoreVer

	// 改分（例如管理员调整分数/重新判分）后应递增成绩版本并重置待上报
	tx, err := svc.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(`UPDATE submission_scores SET score=2 WHERE submission_id=? AND question_id='q1'`, id); err != nil {
		tx.Rollback()
		t.Fatal(err)
	}
	if err := recompute(tx, id, exam.Paper); err != nil {
		tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	var synced int
	var total float64
	if err := svc.db.QueryRow(`SELECT score_version, synced, total_score FROM submissions WHERE id=?`, id).Scan(&scoreVer, &synced, &total); err != nil {
		t.Fatal(err)
	}
	if scoreVer != baseVer+1 || synced != 0 || total != 2 {
		t.Fatalf("after rescore score_version=%d synced=%d total=%v (base %d)", scoreVer, synced, total, baseVer)
	}

	if n, err := svc.PushNow(); err != nil || n != 1 {
		t.Fatalf("rescore push = %d, %v", n, err)
	}
	mu.Lock()
	if len(batches) != 2 {
		t.Fatalf("batches = %d, want 2", len(batches))
	}
	rec := batches[1].Records[0]
	if rec.ScoreVersion != baseVer+1 || rec.Revision != rev || rec.TotalScore == nil || *rec.TotalScore != 2 {
		t.Fatalf("rescore record = %+v", rec)
	}
	mu.Unlock()
	if err := svc.db.QueryRow(`SELECT synced, synced_version FROM submissions WHERE id=?`, id).Scan(&synced, &syncedVer); err != nil {
		t.Fatal(err)
	}
	if synced != 1 || syncedVer != baseVer+1 {
		t.Fatalf("after rescore push synced=%d synced_version=%d", synced, syncedVer)
	}

	// 成绩未变化时重复重算不应再次标记待上报
	tx, err = svc.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if err := recompute(tx, id, exam.Paper); err != nil {
		tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := svc.db.QueryRow(`SELECT score_version, synced FROM submissions WHERE id=?`, id).Scan(&scoreVer, &synced); err != nil {
		t.Fatal(err)
	}
	if scoreVer != baseVer+1 || synced != 1 {
		t.Fatalf("unchanged recompute mutated sync state: score_version=%d synced=%d", scoreVer, synced)
	}
	if n, err := svc.PushNow(); err != nil || n != 0 {
		t.Fatalf("unchanged push = %d, %v", n, err)
	}
}

func writeReceipt(w http.ResponseWriter, b ReportBatch) {
	_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"batch_id": b.BatchID, "received": len(b.Records), "inserted": len(b.Records), "ignored": 0, "duplicates": 0}})
}
