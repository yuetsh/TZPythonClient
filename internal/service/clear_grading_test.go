package service

import (
	"database/sql"
	"testing"

	"tzpython/internal/model"
)

func insertPendingProgramSubmission(t *testing.T, svc *Service, examID string) int64 {
	t.Helper()
	n := nowStr()
	paper := `{"questions":[{"id":"q1","type":"program","stem":"<p>输出 2</p>","score":10,"language":"python","test_cases":[{"output":"2"}]}]}`
	if _, err := svc.db.Exec(`INSERT INTO exams(id,title,duration_min,paper_json,status,updated_at) VALUES(?,?,30,?,'unscheduled',?)`,
		examID, "判题竞态", paper, n); err != nil {
		t.Fatal(err)
	}
	res, err := svc.db.Exec(`INSERT INTO submissions(session_id, exam_id, exam_no, answers_json, status, grading_status, revision, client_uuid, synced, created_at, updated_at)
		VALUES('',?, 'S001', '{}', 'submitted', 'grading', 1, 'uuid-1', 0, ?, ?)`, examID, n, n)
	if err != nil {
		t.Fatal(err)
	}
	subID, err := res.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.db.Exec(`INSERT INTO submission_scores(submission_id, question_id, qtype, max_score, score, status, source, comment, run_status, updated_at)
		VALUES(?, 'q1', 'program', 10, NULL, 'pending_run', '', '', '', ?)`, subID, n); err != nil {
		t.Fatal(err)
	}
	return subID
}

func TestClearAllDataDropsStaleGradingResults(t *testing.T) {
	svc, _ := newSessionTestService(t)
	oldSubID := insertPendingProgramSubmission(t, svc, "old-exam")
	oldJob, ok := svc.claimNextJob()
	if !ok || oldJob.SubmissionID != oldSubID || oldJob.QuestionID != "q1" || oldJob.Revision != 1 {
		t.Fatalf("old job = %+v ok=%v", oldJob, ok)
	}
	if _, err := svc.ClearAllData(); err != nil {
		t.Fatal(err)
	}

	// 清空后重建同名 ID 的提交，模拟自增序列被重置、旧任务结果迟到。
	newSubID := insertPendingProgramSubmission(t, svc, "new-exam")
	if newSubID != oldSubID {
		t.Fatalf("submission id = %d, want reused id %d", newSubID, oldSubID)
	}
	newPaper := model.Paper{Questions: []model.Question{{
		ID: "q1", Type: "program", Stem: "<p>输出 2</p>", Score: 10, Language: "python",
		TestCases: []model.TestCase{{Output: "2"}},
	}}}
	// 模拟判题期间发生清空，旧结果在之后才返回并尝试保存。
	out := programOutcome{RunStatus: "success", Score: 10, Source: "run_ok"}
	if err := svc.finishRun(oldJob, &newPaper, true, out); err != nil {
		t.Fatal(err)
	}
	if done := svc.processRun(oldJob); !done {
		t.Fatal("stale job should be treated as done")
	}

	var status string
	var score sql.NullFloat64
	if err := svc.db.QueryRow(`SELECT status, score FROM submission_scores WHERE submission_id=? AND question_id='q1'`, newSubID).
		Scan(&status, &score); err != nil {
		t.Fatal(err)
	}
	if status != "pending_run" || score.Valid {
		t.Fatalf("new score was overwritten: status=%s score=%+v", status, score)
	}
	var runs int
	if err := svc.db.QueryRow(`SELECT COUNT(*) FROM program_runs WHERE submission_id=?`, newSubID).Scan(&runs); err != nil || runs != 0 {
		t.Fatalf("new program_runs = %d err=%v, want 0", runs, err)
	}
	var gradingStatus string
	var total sql.NullFloat64
	if err := svc.db.QueryRow(`SELECT grading_status, total_score FROM submissions WHERE id=?`, newSubID).
		Scan(&gradingStatus, &total); err != nil {
		t.Fatal(err)
	}
	if gradingStatus != "grading" || total.Valid {
		t.Fatalf("new submission was recomputed: grading_status=%s total=%+v", gradingStatus, total)
	}

	// 清空后的新任务应使用新的数据代次继续被认领。
	newJob, ok := svc.claimNextJob()
	if !ok || newJob.SubmissionID != newSubID || newJob.Generation == oldJob.Generation {
		t.Fatalf("new job = %+v ok=%v, old generation=%d", newJob, ok, oldJob.Generation)
	}
	svc.releaseJob(newJob, false)
}
