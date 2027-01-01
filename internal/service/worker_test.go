package service

import (
	"testing"
)

func TestClaimNextJobPreventsDuplicateClaims(t *testing.T) {
	svc, _ := newSessionTestService(t)
	now := nowStr()
	res, err := svc.db.Exec(`INSERT INTO submissions(session_id, exam_id, exam_no, answers_json, status, grading_status, revision, client_uuid, synced, created_at, updated_at)
		VALUES('', 'exam-1', 'S001', '{}', 'submitted', 'grading', 1, 'uuid-1', 0, ?, ?)`, now, now)
	if err != nil {
		t.Fatal(err)
	}
	subID, _ := res.LastInsertId()
	if _, err := svc.db.Exec(`INSERT INTO submission_scores(submission_id, question_id, qtype, max_score, score, status, source, comment, run_status, updated_at)
		VALUES(?, 'q1', 'program', 10, NULL, 'pending_run', '', '', '', ?)`, subID, now); err != nil {
		t.Fatal(err)
	}

	job, ok := svc.claimNextJob()
	if !ok || job.SubmissionID != subID || job.QuestionID != "q1" || job.Revision != 1 {
		t.Fatalf("first claim = %+v ok=%v", job, ok)
	}
	if dup, ok := svc.claimNextJob(); ok {
		t.Fatalf("duplicate claim while job in flight: %+v", dup)
	}
	svc.releaseJob(job, false)
	if again, ok := svc.claimNextJob(); !ok || again != job {
		t.Fatalf("claim after release = %+v ok=%v, want %+v", again, ok, job)
	}
	svc.releaseJob(job, false)
}
