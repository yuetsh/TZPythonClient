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
			w.Header().Set("X-Paper-Updated-At", p1UpdatedAt)
			w.Header().Set("X-Paper-Version", "pv1")
			w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": "模拟卷.json"}))
			_, _ = w.Write(paperJSON)
		case "/api/papers/p2/download":
			w.Header().Set("X-Paper-Updated-At", "v2")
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
	if e.CenterPaperVersion != "pv1" {
		t.Fatalf("imported center paper version = %q, want pv1", e.CenterPaperVersion)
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
		VALUES('',?,'S001','{}','submitted','waiting_answers',1,'u1',?,0,?,?)`, e.ID, now, now, now); err != nil {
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
			w.Header().Set("X-Paper-Updated-At", "v1")
			_, _ = w.Write(paperJSON) // 导入时清除答案
		case "/api/papers/p1/answers":
			if r.Header.Get("Authorization") != "Bearer tok" {
				w.WriteHeader(http.StatusUnauthorized)
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 40100, "message": "请提供机房上报令牌"})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0, "message": "ok",
				"data": map[string]any{
					"paper_id": "p1", "updated_at": "v1",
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

	// 模拟等待标准答案的提交。
	now := nowStr()
	if _, err := svc.db.Exec(`INSERT INTO exam_sessions(id, exam_id, room_id, name, start_at, end_at, status, created_at, updated_at) VALUES('s1',?,?,'场次1',? ,?,'ended',?,?)`,
		e.ID, "", now, now, now, now); err != nil {
		t.Fatal(err)
	}
	res, err := svc.db.Exec(`INSERT INTO submissions(session_id, exam_id, exam_no, answers_json, status, grading_status, revision, client_uuid, submitted_at, synced, created_at, updated_at)
		VALUES('s1',?,'S001','{"q1":{"choice":"A"},"q2":{"blanks":["42"]}}','submitted','waiting_answers',1,'u1',?,0,?,?)`, e.ID, now, now, now)
	if err != nil {
		t.Fatal(err)
	}
	subID, _ := res.LastInsertId()
	if _, err := svc.db.Exec(`INSERT INTO submission_scores(submission_id, question_id, qtype, max_score, score, status, source, updated_at) VALUES(?,?,?,?,NULL,'waiting_answers','',?)`, subID, "q1", "single", 5.0, now); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.db.Exec(`INSERT INTO submission_scores(submission_id, question_id, qtype, max_score, score, status, source, updated_at) VALUES(?,?,?,?,NULL,'waiting_answers','',?)`, subID, "q2", "blank", 5.0, now); err != nil {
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
			w.Header().Set("X-Paper-Updated-At", updatedAt)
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
	sess, err := svc.CreateExamSession(SessionInput{
		ExamID: exam.ID, RoomID: roomID("303"), Name: "进行中场",
		StartAt: fmtTime(now.Add(-1 * time.Minute)), EndAt: fmtTime(now.Add(30 * time.Minute)),
		StudentExamNos: []string{"S001"},
	}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.StudentSaveDraft("S001", sess.ID, map[string]json.RawMessage{"q1": json.RawMessage(`{"bool":true}`)}); err != nil {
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

func TestCenterCorrectionPreservesImagesAndRegradesSubmittedWork(t *testing.T) {
	s, room := newSessionTestService(t)
	s.RefreshPython()
	if _, err := s.PythonPath(); err != nil {
		t.Skip(err)
	}
	paper := `{"title":"带图试卷","duration_min":30,"questions":[
		{"id":"q1","type":"judge","score":5,"stem":"看图判断<img src='data:image/png;base64,` + tinyPNGBase64 + `'>"},
		{"id":"q2","type":"program","score":10,"stem":"输出数字","language":"python","test_cases":[{"input":"","output":"1"}]}
	]}`
	pull := func(version, doc string) *Exam {
		t.Helper()
		e, err := s.importExamFileWithSource("paper.json", []byte(doc), "teacher", ExamSourceCenter, "p1", version)
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	first := pull("v1", paper)
	now := time.Now()
	sess, err := s.CreateExamSession(SessionInput{
		ExamID: first.ID, RoomID: room("303"), StartAt: fmtTime(now.Add(-time.Minute)), EndAt: fmtTime(now.Add(time.Hour)),
		StudentExamNos: []string{"S001"},
	}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	answers := map[string]json.RawMessage{"q1": json.RawMessage(`{"bool":true}`), "q2": json.RawMessage(`{"code":"print(1)"}`)}
	if _, _, err := s.StudentSubmit("S001", sess.ID, answers, "", ""); err != nil {
		t.Fatal(err)
	}
	runAndCheck := func(want float64) {
		t.Helper()
		jobs, err := s.pendingRuns(-1)
		if err != nil || len(jobs) != 1 {
			t.Fatalf("pending: %+v, %v", jobs, err)
		}
		s.processRun(jobs[0])
		d, err := s.GetSubmissionDetail(jobs[0].SubmissionID)
		if err != nil || len(d.Scores) != 2 || d.Scores[1].Score == nil || *d.Scores[1].Score != want ||
			d.GradingStatus != "waiting_answers" || d.TotalScore != nil || d.Synced {
			t.Fatalf("expected program score %.2f and pending total: %+v, %v", want, d, err)
		}
	}
	runAndCheck(10)
	second := pull("v2", strings.Replace(paper, `"output":"1"`, `"output":"2"`, 1))
	if first.Paper.Questions[0].Stem != second.Paper.Questions[0].Stem {
		t.Fatal("a hidden test case change must not change the displayed image URL")
	}
	runAndCheck(0)
	const gif = "data:image/gif;base64,R0lGODlhAQABAIAAAAAAAP///ywAAAAAAQABAAACAUwAOw=="
	replaced := pull("v3", strings.Replace(paper, "data:image/png;base64,"+tinyPNGBase64, gif, 1))
	if replaced.Paper.Questions[0].Stem == first.Paper.Questions[0].Stem || uploadCount(t, s.dataDir) != 1 {
		t.Fatal("a changed image must get a new URL and replace the unused image")
	}
	if _, _, err := s.StudentSubmit("S001", sess.ID, answers, "", ""); err == nil {
		t.Fatal("a correction must not unlock a submitted exam")
	}
}

func TestDisputeRulesForEarlierAndLaterSubmissions(t *testing.T) {
	s, room := newSessionTestService(t)
	paper := `{"title":"统一处理","duration_min":30,"questions":[
	    {"id":"a","type":"judge","score":5,"stem":"判断"},
	    {"id":"b","type":"program","score":20,"stem":"编程","test_cases":[{"input":"","output":"2"}]},
	    {"id":"c","type":"blank","score":10,"stem":"填空","code_template":"print({{1}})","blanks":[{"accept":[]}]}
	]}`
	pull := func(version, doc string) (*Exam, error) {
		return s.importExamFileWithSource("paper.json", []byte(doc), "admin", ExamSourceCenter, "p", version)
	}
	if _, err := pull("", paper); err == nil {
		t.Fatal("missing paper version accepted")
	}
	e, err := pull("v1", paper)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	sess, err := s.CreateExamSession(SessionInput{
		ExamID: e.ID, RoomID: room("303"), StartAt: fmtTime(now.Add(-time.Minute)), EndAt: fmtTime(now.Add(time.Hour)),
		StudentExamNos: []string{"S001", "S002"},
	}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.StudentSubmit("S001", sess.ID, map[string]json.RawMessage{"a": json.RawMessage(`{"bool":false}`)}, "", ""); err != nil {
		t.Fatal(err)
	}
	jobs, err := s.pendingRuns(-1)
	if err != nil || len(jobs) != 1 {
		t.Fatalf("expected one pending program: %v %v", jobs, err)
	}
	fixed := strings.NewReplacer(`"id":"a"`, `"id":"a","scoring":"full_credit"`, `"id":"b"`, `"id":"b","scoring":"void"`, `"id":"c"`, `"id":"c","scoring":"full_credit"`).Replace(paper)
	if _, err := pull("v2", strings.Replace(fixed, "void", "unknown", 1)); err == nil {
		t.Fatal("accepted unknown rule")
	}
	if e, err := pull("v2", fixed); err != nil || e.TotalScore != 15 {
		t.Fatalf("corrected paper: %+v %v", e, err)
	}
	s.processRun(jobs[0])
	if _, _, err := s.StudentSubmit("S002", sess.ID, map[string]json.RawMessage{}, "", ""); err != nil {
		t.Fatal(err)
	}
	graded, err := s.ListSubmissions(e.ID, "", "graded", "")
	if err != nil || len(graded) != 2 {
		t.Fatalf("graded: %+v %v", graded, err)
	}
	for _, sub := range graded {
		d, err := s.GetSubmissionDetail(sub.ID)
		if err != nil || d.TotalScore == nil || *d.TotalScore != 15 || len(d.Runs) != 0 || len(d.Scores) != 3 ||
			d.Scores[0].Source != "full_credit" || d.Scores[1].Score != nil || d.Scores[1].MaxScore != 0 || d.Scores[1].Source != "void" || d.Scores[2].Source != "full_credit" {
			t.Fatalf("incorrect adjusted scores: %+v %v", d, err)
		}
	}
	if data, err := s.ExportCSV(e.ID); err != nil || strings.Count(string(data), "作废") != 2 {
		t.Fatalf("CSV: %s %v", data, err)
	}
	if e, err := pull("v3", paper); err != nil || e.TotalScore != 35 {
		t.Fatalf("restored paper: %+v %v", e, err)
	}
	if pending, err := s.pendingRuns(-1); err != nil || len(pending) != 2 {
		t.Fatalf("restored tasks: %v %v", pending, err)
	}
	d, err := s.GetSubmissionDetail(jobs[0].SubmissionID)
	if err != nil || d.TotalScore != nil || string(d.Answers["a"]) != `{"bool":false}` {
		t.Fatalf("answer after restoration: %+v %v", d, err)
	}
}

func TestRejectMissingAnswerVersionAndMismatchedScoring(t *testing.T) {
	s, _ := newSessionTestService(t)
	e, err := s.importExamFileWithSource("test.json", []byte(`{"title":"计分规则","questions":[{"id":"q","type":"judge","stem":"判断","score":5,"scoring":"void"}]}`), "admin", ExamSourceCenter, "p1", "v1")
	if err != nil {
		t.Fatal(err)
	}
	now := nowStr()
	if _, err := s.db.Exec(`INSERT INTO exam_sessions(id, exam_id, room_id, name, start_at, end_at, status, created_at, updated_at)
		VALUES('s',?,'','已结束',?,?,'ended',?,?)`, e.ID, now, now, now, now); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ version, scoring, want string }{
		{"", "void", "同步试卷"},
		{"v1", "full_credit", "计分方式"},
	} {
		tc := tc
		center := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{
				"paper_id": "p1", "updated_at": tc.version,
				"questions": []map[string]any{{"id": "q", "type": "judge", "answer": true, "scoring": tc.scoring}},
			}})
		}))
		defer center.Close()
		if err := s.SaveReportConfig(ReportConfig{URL: center.URL + "/api/report", Token: "tok"}, "admin"); err != nil {
			t.Fatal(err)
		}
		if _, err := s.FetchCenterAnswers(e.ID, "admin"); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("expected %q, got %v", tc.want, err)
		}
		if saved, err := s.loadExam(e.ID); err != nil || saved.AnswersReady || saved.Paper.Questions[0].Answer != nil {
			t.Fatalf("invalid answers persisted: %+v %v", saved, err)
		}
	}
}
