package service

import (
	"encoding/json"
	"mime"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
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
	// 同一中心试卷再次拉取直接复用本机副本，不产生重复记录
	again, err := svc.ImportCenterPaper("p1", "teacher")
	if err != nil || again.ID != e.ID || again.Title != e.Title {
		t.Fatalf("reimport = %+v %v", again, err)
	}
	var examCount int
	if err := svc.db.QueryRow(`SELECT COUNT(*) FROM exams WHERE center_paper_id='p1'`).Scan(&examCount); err != nil {
		t.Fatal(err)
	}
	if examCount != 1 {
		t.Fatalf("center paper p1 exam count=%d, want 1", examCount)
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

func TestImportCenterPaperConcurrentDoesNotDuplicate(t *testing.T) {
	paperJSON := []byte(`{
	  "title": "并发拉取卷",
	  "duration_min": 30,
	  "paper": {"questions": [
	    {"id": "q1", "type": "judge", "stem": "<p>1+1=2</p>", "score": 5, "answer": true}
	  ]}
	}`)
	var mu sync.Mutex
	downloads := 0
	bothStarted := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/papers/p1/download" {
			http.NotFound(w, r)
			return
		}
		mu.Lock()
		downloads++
		if downloads == 2 {
			close(bothStarted)
		}
		mu.Unlock()
		select {
		case <-bothStarted:
		case <-time.After(5 * time.Second):
		}
		_, _ = w.Write(paperJSON)
	}))
	defer srv.Close()

	svc, _ := newImportTestService(t)
	if err := svc.SaveReportConfig(ReportConfig{URL: srv.URL + "/api/report", Token: "tok"}, "teacher"); err != nil {
		t.Fatal(err)
	}
	type importResult struct {
		exam *Exam
		err  error
	}
	results := make(chan importResult, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			e, err := svc.ImportCenterPaper("p1", "teacher")
			results <- importResult{exam: e, err: err}
		}()
	}
	wg.Wait()
	close(results)

	ids := map[string]bool{}
	for res := range results {
		if res.err != nil {
			t.Fatalf("concurrent import failed: %v", res.err)
		}
		if res.exam == nil || res.exam.ID == "" {
			t.Fatalf("concurrent import returned empty exam: %+v", res.exam)
		}
		ids[res.exam.ID] = true
	}
	if len(ids) != 1 {
		t.Fatalf("concurrent import created different exams: %v", ids)
	}
	var count int
	if err := svc.db.QueryRow(`SELECT COUNT(*) FROM exams WHERE source='center' AND center_paper_id='p1'`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("center paper exam count = %d, want 1", count)
	}
	mu.Lock()
	gotDownloads := downloads
	mu.Unlock()
	if gotDownloads != 2 {
		t.Fatalf("downloads = %d, want 2", gotDownloads)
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
