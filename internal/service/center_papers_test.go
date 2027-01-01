package service

import (
	"encoding/json"
	"mime"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tzpython"
	"tzpython/internal/model"
	"tzpython/internal/store"
)

func TestPullAndImportCenterPapers(t *testing.T) {
	paperJSON := []byte(`{
	  "title": "数据中心模拟卷",
	  "duration_min": 45,
	  "paper": {"questions": [
	    {"id": "q1", "type": "judge", "stem": "<p>1+1=2</p>", "score": 5, "answer": true}
	  ]}
	}`)
	p1UpdatedAt := "2026-12-31T00:00:00Z"
	paperZip := makeZip(t, map[string][]byte{
		"paper/paper.json":      []byte(`{"title":"压缩包试卷","paper":{"questions":[{"id":"q1","type":"judge","stem":"<p>zip</p>","score":5,"answer":false}]}}`),
		"paper/images/fig1.png": []byte("not-a-real-png"),
	})

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/papers":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0, "message": "ok",
				"data": map[string]any{"papers": []map[string]any{
					{"id": "p1", "title": "数据中心模拟卷", "filename": "模拟卷.json", "size": len(paperJSON), "updated_at": p1UpdatedAt},
					{"id": "p2", "title": "压缩包试卷", "filename": "压缩卷.zip", "size": len(paperZip), "updated_at": "2026-12-31T00:00:00Z"},
				}},
			})
		case "/api/papers/p1/download":
			w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": "模拟卷.json"}))
			_, _ = w.Write(paperJSON)
		case "/api/papers/p2/download":
			w.Header().Set("Content-Disposition", `attachment; filename="fallback.zip"`)
			_, _ = w.Write(paperZip)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := store.Migrate(db, tzpython.MigrationsFS); err != nil {
		t.Fatal(err)
	}
	svc := New(db, dir, "test", nil)
	if err := svc.SaveReportConfig(ReportConfig{URL: srv.URL + "/api/report", School: "测试学校", RoomName: "1号机房"}, "teacher"); err != nil {
		t.Fatal(err)
	}

	list, err := svc.PullCenterPapers()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].ID != "p1" || list[0].Title != "数据中心模拟卷" || list[1].ID != "p2" {
		t.Fatalf("papers = %+v", list)
	}

	// 拉取 JSON 试卷（中文文件名从 Content-Disposition 解析）
	e, err := svc.ImportCenterPaper("p1", "teacher")
	if err != nil {
		t.Fatal(err)
	}
	if e.Title != "数据中心模拟卷" || e.DurationMin != 45 || e.QuestionCount != 1 {
		t.Fatalf("imported json exam = %+v", e)
	}
	if e.Source != ExamSourceCenter || e.AnswersReady {
		t.Fatalf("imported exam source/answers_ready = %+v", e)
	}
	if e.Paper == nil || e.Paper.Questions[0].Answer != nil {
		t.Fatalf("imported center paper should not keep answers: %+v", e.Paper)
	}

	// 数据中心修改后重新拉取：原地更新同一份本机试卷，不产生重复记录
	paperJSON = []byte(`{
	  "title": "数据中心模拟卷（修订）",
	  "duration_min": 50,
	  "paper": {"questions": [
	    {"id": "q1", "type": "judge", "stem": "<p>1+1=2（修订）</p>", "score": 10, "answer": true}
	  ]}
	}`)
	p1UpdatedAt = "2027-01-01T08:00:00Z"
	updated, err := svc.ImportCenterPaper("p1", "teacher")
	if err != nil {
		t.Fatalf("resync pull error = %v", err)
	}
	if updated.ID != e.ID || updated.Title != "数据中心模拟卷（修订）" || updated.DurationMin != 50 || updated.TotalScore != 10 {
		t.Fatalf("resynced exam unexpected: %+v", updated)
	}
	if updated.CenterUpdatedAt != p1UpdatedAt || updated.AnswersReady {
		t.Fatalf("resynced center_updated_at/answers_ready unexpected: %+v", updated)
	}
	if updated.Paper == nil || len(updated.Paper.Questions) != 1 || updated.Paper.Questions[0].Answer != nil {
		t.Fatalf("resynced paper should be hidden answers: %+v", updated.Paper)
	}
	var examCount int
	if err := svc.db.QueryRow(`SELECT COUNT(*) FROM exams WHERE center_paper_id='p1'`).Scan(&examCount); err != nil {
		t.Fatal(err)
	}
	if examCount != 1 {
		t.Fatalf("center paper p1 exam count=%d, want 1", examCount)
	}
	// 已有学生作答时，结构兼容的修正（仅改题干/分值）仍可同步
	now := nowStr()
	if _, err := svc.db.Exec(`INSERT INTO submissions(session_id, exam_id, exam_no, answers_json, status, grading_status, revision, client_uuid, submitted_at, synced, created_at, updated_at)
		VALUES('',?,'S001','{}','submitted','graded',1,'u1',?,0,?,?)`, e.ID, now, now, now); err != nil {
		t.Fatal(err)
	}
	paperJSON = []byte(`{
	  "title": "数据中心模拟卷（二次修订）",
	  "duration_min": 50,
	  "paper": {"questions": [
	    {"id": "q1", "type": "judge", "stem": "<p>1+1=2（二次修订）</p>", "score": 12, "answer": true}
	  ]}
	}`)
	p1UpdatedAt = "2027-01-01T09:00:00Z"
	updated, err = svc.ImportCenterPaper("p1", "teacher")
	if err != nil {
		t.Fatalf("compatible resync with submissions error = %v", err)
	}
	if updated.Title != "数据中心模拟卷（二次修订）" || updated.TotalScore != 12 || updated.CenterUpdatedAt != p1UpdatedAt {
		t.Fatalf("compatible resync unexpected: %+v", updated)
	}

	// 已有作答时，结构发生变化（新增题目）不允许更新
	paperJSON = []byte(`{
	  "title": "数据中心模拟卷（结构变化）",
	  "duration_min": 50,
	  "paper": {"questions": [
	    {"id": "q1", "type": "judge", "stem": "<p>1+1=2</p>", "score": 12, "answer": true},
	    {"id": "q2", "type": "judge", "stem": "<p>新增题目</p>", "score": 5, "answer": true}
	  ]}
	}`)
	p1UpdatedAt = "2027-01-01T10:00:00Z"
	if _, err := svc.ImportCenterPaper("p1", "teacher"); err == nil || !strings.Contains(err.Error(), "结构发生变化") {
		t.Fatalf("incompatible resync with submissions error = %v", err)
	}

	// 考试进行中且结构发生变化不允许更新
	if _, err := svc.db.Exec(`INSERT INTO exam_sessions(id, exam_id, room_id, name, start_at, end_at, status, created_at, updated_at) VALUES('s_run',?,?,'进行中场次',? ,?,'running',?,?)`,
		e.ID, "", time.Now().UTC().Add(-5*time.Minute).Format(time.RFC3339), time.Now().UTC().Add(60*time.Minute).Format(time.RFC3339), now, now); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ImportCenterPaper("p1", "teacher"); err == nil || !strings.Contains(err.Error(), "考试进行中") {
		t.Fatalf("incompatible resync while running error = %v", err)
	}

	// 拉取 ZIP 试卷（标题取压缩包内 JSON 的 title）
	e, err = svc.ImportCenterPaper("p2", "teacher")
	if err != nil {
		t.Fatal(err)
	}
	if e.Title != "压缩包试卷" || e.QuestionCount != 1 {
		t.Fatalf("imported zip exam = %+v", e)
	}

	if _, err := svc.ImportCenterPaper("missing", "teacher"); err == nil || !strings.Contains(err.Error(), "找不到") {
		t.Fatalf("missing paper error = %v", err)
	}
	if _, err := svc.ImportCenterPaper(" ", "teacher"); err == nil {
		t.Fatal("expected error for empty id")
	}
}

func TestPullCenterPaperReadOnlyAndFetchAnswersAfterExam(t *testing.T) {
	paperJSON := []byte(`{
	  "title": "无答案拉取卷",
	  "duration_min": 30,
	  "paper": {"questions": [
	    {"id": "q1", "type": "single", "stem": "<p>1+1=?</p>", "score": 5,
	     "options": [{"key":"A","text":"2"},{"key":"B","text":"3"}], "answer": ["A"]},
	    {"id": "q2", "type": "blank", "stem": "<p>填空</p>", "score": 5,
	     "code_template": "print({{1}})", "blanks": [{"accept": ["42"]}]}
	  ]}
	}`)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/papers":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0, "message": "ok",
				"data": map[string]any{"papers": []map[string]any{
					{"id": "p1", "title": "无答案拉取卷", "filename": "卷.json", "size": len(paperJSON)},
				}},
			})
		case "/api/papers/p1/download":
			_, _ = w.Write(paperJSON) // 即使旧数据中心仍带答案，教师机导入也会丢弃
		case "/api/papers/p1/answers":
			if r.Header.Get("Authorization") != "Bearer tok" {
				w.WriteHeader(http.StatusUnauthorized)
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 40100, "message": "请提供机房上报令牌"})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0, "message": "ok",
				"data": map[string]any{
					"paper_id": "p1",
					"questions": []map[string]any{
						{"id": "q1", "type": "single", "answer": []string{"A"}},
						{"id": "q2", "type": "blank", "blanks": []map[string]any{{"accept": []string{"42"}}}},
					},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	svc, _ := newImportTestService(t)
	if err := svc.SaveReportConfig(ReportConfig{URL: srv.URL + "/api/report", Token: "tok", School: "测试学校", RoomName: "1号机房"}, "teacher"); err != nil {
		t.Fatal(err)
	}
	e, err := svc.ImportCenterPaper("p1", "teacher")
	if err != nil {
		t.Fatal(err)
	}
	if e.Paper.Questions[0].Answer != nil || len(e.Paper.Questions[1].Blanks[0].Accept) != 0 {
		t.Fatalf("answers leaked into imported paper: %+v", e.Paper)
	}
	got, err := svc.GetExam(e.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Paper.Questions[0].Answer != nil {
		t.Fatal("GetExam should hide answers for pulled paper")
	}

	// 拉取的试卷不能修改
	_, err = svc.SaveExam(ExamInput{
		ID: e.ID, Title: "改标题", DurationMin: 30,
		Paper: model.Paper{Questions: []model.Question{{ID: "q1", Type: "single", Stem: "<p>x</p>", Score: 5}}},
	}, "teacher")
	if err == nil || !strings.Contains(err.Error(), "不能修改") {
		t.Fatalf("SaveExam on pulled paper error = %v", err)
	}

	// 没有已结束场次时不能获取答案
	if _, err := svc.FetchCenterAnswers(e.ID, "teacher"); err == nil {
		t.Fatal("expected error before sessions end")
	}

	// 安排并结束场次，模拟一名学生已提交（无答案时客观题先记 0）
	now := nowStr()
	if _, err := svc.db.Exec(`INSERT INTO exam_sessions(id, exam_id, room_id, name, start_at, end_at, status, created_at, updated_at) VALUES('s1',?,?,'场次1',? ,?,'ended',?,?)`,
		e.ID, "", now, now, now, now); err != nil {
		t.Fatal(err)
	}
	res, err := svc.db.Exec(`INSERT INTO submissions(session_id, exam_id, exam_no, answers_json, status, grading_status, revision, client_uuid, submitted_at, synced, created_at, updated_at)
		VALUES('s1',?,'S001','{"q1":{"choice":"A"},"q2":{"blanks":["42"]}}','submitted','graded',1,'u1',?,0,?,?)`, e.ID, now, now, now)
	if err != nil {
		t.Fatal(err)
	}
	subID, _ := res.LastInsertId()
	if _, err := svc.db.Exec(`INSERT INTO submission_scores(submission_id, question_id, qtype, max_score, score, status, source, updated_at) VALUES(?,?,?,?,0,'auto','objective',?)`, subID, "q1", "single", 5.0, now); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.db.Exec(`INSERT INTO submission_scores(submission_id, question_id, qtype, max_score, score, status, source, updated_at) VALUES(?,?,?,?,0,'auto','objective',?)`, subID, "q2", "blank", 5.0, now); err != nil {
		t.Fatal(err)
	}

	n, err := svc.FetchCenterAnswers(e.ID, "teacher")
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("regraded = %d, want 1", n)
	}
	var total float64
	var gradingStatus string
	if err := svc.db.QueryRow(`SELECT total_score, grading_status FROM submissions WHERE id=?`, subID).Scan(&total, &gradingStatus); err != nil {
		t.Fatal(err)
	}
	if total != 10 || gradingStatus != "graded" {
		t.Fatalf("after regrade total=%v status=%s, want 10 graded", total, gradingStatus)
	}
	// 答案只保存在本地数据库用于判分，管理端接口仍不返回
	raw, err := svc.loadExam(e.ID)
	if err != nil {
		t.Fatal(err)
	}
	if raw.AnswersReady != true || len(raw.Paper.Questions[0].Choices()) == 0 {
		t.Fatal("fetched answers should be stored for grading")
	}
	got, _ = svc.GetExam(e.ID)
	if got.AnswersReady != true || got.Paper.Questions[0].Answer != nil || len(got.Paper.Questions[1].Blanks[0].Accept) != 0 {
		t.Fatal("admin API must still hide answers after fetch")
	}
}

func TestResyncRunningPaperPropagatesToStudent(t *testing.T) {
	paperJSON := []byte(`{
	  "title": "考试中修正卷",
	  "duration_min": 45,
	  "paper": {"questions": [
	    {"id": "q1", "type": "judge", "stem": "<p>旧题干</p>", "score": 5, "answer": true}
	  ]}
	}`)
	updatedAt := "2027-01-01T08:00:00Z"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/papers":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0, "message": "ok",
				"data": map[string]any{"papers": []map[string]any{
					{"id": "p1", "title": "考试中修正卷", "filename": "卷.json", "size": len(paperJSON), "updated_at": updatedAt},
				}},
			})
		case "/api/papers/p1/download":
			_, _ = w.Write(paperJSON)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	svc, roomID := newSessionTestService(t)
	if err := svc.SaveReportConfig(ReportConfig{URL: srv.URL + "/api/report", School: "测试学校", RoomName: "1号机房"}, "teacher"); err != nil {
		t.Fatal(err)
	}
	exam, err := svc.ImportCenterPaper("p1", "teacher")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if _, err := svc.CreateExamSession(SessionInput{
		ExamID: exam.ID, RoomID: roomID("303"), Name: "进行中场",
		StartAt: fmtTime(now.Add(-1 * time.Minute)), EndAt: fmtTime(now.Add(30 * time.Minute)),
		StudentExamNos: []string{"S001"},
	}, "admin"); err != nil {
		t.Fatal(err)
	}
	if err := svc.StudentSaveDraft("S001", map[string]json.RawMessage{"q1": json.RawMessage(`{"bool":true}`)}); err != nil {
		t.Fatal(err)
	}
	before, err := svc.StudentStatus("S001")
	if err != nil || before.ExamStatus != "running" || before.PaperVersion == "" {
		t.Fatalf("status before = %+v err=%v", before, err)
	}

	// 考试进行中，中心修正题干（结构不变）
	paperJSON = []byte(`{
	  "title": "考试中修正卷",
	  "duration_min": 45,
	  "paper": {"questions": [
	    {"id": "q1", "type": "judge", "stem": "<p>修正后的题干</p>", "score": 5, "answer": true}
	  ]}
	}`)
	updatedAt = "2027-01-01T09:00:00Z"
	updated, err := svc.ImportCenterPaper("p1", "teacher")
	if err != nil {
		t.Fatalf("resync while running error = %v", err)
	}
	if updated.ID != exam.ID || updated.CenterUpdatedAt != updatedAt {
		t.Fatalf("resynced exam = %+v", updated)
	}

	after, err := svc.StudentStatus("S001")
	if err != nil || after.ExamStatus != "running" || after.PaperVersion == before.PaperVersion {
		t.Fatalf("status after = %+v err=%v", after, err)
	}
	got, err := svc.StudentGetExam("S001")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Questions) != 1 || !strings.Contains(got.Questions[0].Stem, "修正后的题干") {
		t.Fatalf("student questions not refreshed: %+v", got.Questions)
	}
	if string(got.Answers["q1"]) != `{"bool":true}` {
		t.Fatalf("student draft answers lost: %s", got.Answers["q1"])
	}
}
