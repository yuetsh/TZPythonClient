package service

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestSplitReportBatchByCountAndSize(t *testing.T) {
	records := make([]ReportRecord, 5)
	ids := make([]int64, 5)
	recordSizes := make([]int, 5)
	for i := range records {
		records[i] = ReportRecord{
			ClientUUID: fmt.Sprintf("uuid-%d", i),
			Revision:   1,
			ExamNo:     fmt.Sprintf("S%03d", i+1),
			Answers: map[string]json.RawMessage{
				"q1": json.RawMessage(`"` + strings.Repeat("x", 120+i*20) + `"`),
			},
		}
		ids[i] = int64(i + 1)
		raw, err := json.Marshal(records[i])
		if err != nil {
			t.Fatal(err)
		}
		recordSizes[i] = len(raw)
	}
	batch := ReportBatch{
		ExamID: "e1", SessionID: "s1", BatchID: "batch-1",
		Questions: []ReportQuestion{{ID: "q1", Stem: "题干", Score: 1}},
		Records:   records,
	}

	chunks, err := splitReportBatch(batch, ids, 2, 1<<30)
	if err != nil {
		t.Fatal(err)
	}
	if len(chunks) != 3 || len(chunks[0].records) != 2 || len(chunks[1].records) != 2 || len(chunks[2].records) != 1 {
		t.Fatalf("count split unexpected: %+v", chunks)
	}
	var gotIDs []int64
	for _, chunk := range chunks {
		gotIDs = append(gotIDs, chunk.ids...)
	}
	if fmt.Sprint(gotIDs) != fmt.Sprint(ids) {
		t.Fatalf("count split ids = %v, want %v", gotIDs, ids)
	}

	base := batch
	base.Records = []ReportRecord{}
	baseJSON, err := json.Marshal(base)
	if err != nil {
		t.Fatal(err)
	}
	maxRecord := 0
	for _, n := range recordSizes {
		if n > maxRecord {
			maxRecord = n
		}
	}
	maxBytes := len(baseJSON) + maxRecord + 10
	chunks, err = splitReportBatch(batch, ids, 100, maxBytes)
	if err != nil {
		t.Fatal(err)
	}
	if len(chunks) < 2 {
		t.Fatalf("byte split chunks = %d, want at least 2", len(chunks))
	}
	var allRecords []ReportRecord
	for _, chunk := range chunks {
		b := batch
		b.Records = chunk.records
		body, err := json.Marshal(b)
		if err != nil {
			t.Fatal(err)
		}
		if len(body) > maxBytes {
			t.Fatalf("chunk body = %d bytes, max = %d", len(body), maxBytes)
		}
		allRecords = append(allRecords, chunk.records...)
	}
	if len(allRecords) != len(records) {
		t.Fatalf("byte split records = %d, want %d", len(allRecords), len(records))
	}
	if _, err := splitReportBatch(batch, ids, 100, len(baseJSON)+1); err == nil {
		t.Fatal("oversized single record should be rejected")
	}
}

func TestPushNowSplitsSessionByRecordLimit(t *testing.T) {
	svc, roomID := newSessionTestService(t)
	exam := newTestExam(t, svc, "分批上报试卷")
	now := time.Now().UTC()
	sess, err := svc.CreateExamSession(SessionInput{
		ExamID: exam.ID, RoomID: roomID("303"), Name: "第一场",
		StartAt: fmtTime(now.Add(-time.Minute)), EndAt: fmtTime(now.Add(10 * time.Minute)),
		StudentExamNos: []string{"S001", "S002", "S003"},
	}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	answers := map[string]json.RawMessage{"q1": json.RawMessage(`{"bool":true}`)}
	for _, no := range []string{"S001", "S002", "S003"} {
		if _, _, err := svc.StudentSubmit(no, sess.ID, answers, "10.0.0.1", "test"); err != nil {
			t.Fatal(err)
		}
	}
	if err := svc.EndExamSession(sess.ID, "admin", false); err != nil {
		t.Fatal(err)
	}

	var batches []ReportBatch
	center := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var b ReportBatch
		if err := json.Unmarshal(body, &b); err != nil {
			t.Errorf("bad batch: %v", err)
		}
		batches = append(batches, b)
		writeReceipt(w, b)
	}))
	defer center.Close()
	if err := svc.SaveReportConfig(ReportConfig{
		URL: center.URL, Token: "tok", School: "测试学校", RoomName: "1号机房",
	}, "admin"); err != nil {
		t.Fatal(err)
	}
	svc.reportBatchMaxRecords = 2

	total, err := svc.PushNow()
	if err != nil {
		t.Fatalf("push: %v", err)
	}
	if total != 3 {
		t.Fatalf("pushed = %d, want 3", total)
	}
	if len(batches) != 2 {
		t.Fatalf("batches = %d, want 2", len(batches))
	}
	if len(batches[0].Records) != 2 || len(batches[1].Records) != 1 {
		t.Fatalf("batch sizes = %d/%d, want 2/1", len(batches[0].Records), len(batches[1].Records))
	}
	if batches[0].BatchID == batches[1].BatchID {
		t.Fatal("each chunk should use a distinct batch id")
	}
	seen := map[string]bool{}
	for _, b := range batches {
		for _, rec := range b.Records {
			if seen[rec.ExamNo] {
				t.Fatalf("duplicate record %s", rec.ExamNo)
			}
			seen[rec.ExamNo] = true
		}
	}
	if len(seen) != 3 {
		t.Fatalf("reported exam numbers = %v", seen)
	}
	var synced int
	if err := svc.db.QueryRow(`SELECT COUNT(*) FROM submissions WHERE synced=1`).Scan(&synced); err != nil || synced != 3 {
		t.Fatalf("synced = %d err=%v, want 3", synced, err)
	}
}
