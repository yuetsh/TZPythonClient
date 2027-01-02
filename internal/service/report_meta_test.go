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

	"tzpython/internal/model"
)

func TestReportPlainStem(t *testing.T) {
	html := `<p>看图<img src="a.png"></p><p>选择<br>正确答案</p><script>alert(1)</script>`
	got := reportPlainStem(html)
	if strings.Contains(got, "<") || strings.Contains(got, "alert") {
		t.Fatalf("plain stem still contains html: %q", got)
	}
	if !strings.Contains(got, "[图片]") || !strings.Contains(got, "\n") {
		t.Fatalf("plain stem image/newline unexpected: %q", got)
	}
	long := strings.Repeat("题", 2100)
	got = reportPlainStem(long)
	if r := []rune(got); len(r) != 2001 || !strings.HasSuffix(got, "…") {
		t.Fatalf("long stem len=%d", len([]rune(got)))
	}
}

func TestReportPaperMeta(t *testing.T) {
	svc, _ := newSessionTestService(t)
	trimFalse := false
	paper := model.Paper{
		MultiplePartial: true,
		Questions: []model.Question{
			{
				ID: "q1", Type: "single", Stem: "<p>看图<img src=\"x.png\"></p>", Score: 5,
				Options: []model.Option{{Key: "A", Text: "甲"}, {Key: "B", Text: "乙"}},
				Answer:  json.RawMessage(`["B"]`),
			},
			{
				ID: "q2", Type: "blank", Stem: "<p>补全</p>", Score: 6,
				Blanks:       []model.BlankSpec{{Accept: []string{"print(1)", " print(1) "}, IgnoreCase: true, Trim: &trimFalse}},
				CodeTemplate: "for i in range(2):\n    {{1}}",
			},
			{
				ID: "q3", Type: "program", Stem: "<p>输出 1</p>", Score: 10,
				TestCases: []model.TestCase{{Input: "", Output: "1\n"}},
				Reference: "print(1)",
			},
		},
	}
	exam, err := svc.SaveExam(ExamInput{Title: "元数据试卷", DurationMin: 60, Paper: paper}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	partial, questions := reportPaperMeta(exam)
	if !partial || len(questions) != 3 {
		t.Fatalf("meta = %v len=%d", partial, len(questions))
	}
	if q := questions[0]; q.Stem != "看图" || len(q.Options) != 2 || string(q.Answer) != `["B"]` {
		t.Fatalf("q1 meta unexpected: %+v", q)
	}
	if q := questions[1]; len(q.Blanks) != 1 || len(q.Blanks[0].Accept) != 2 || !q.Blanks[0].IgnoreCase || q.Blanks[0].Trim == nil || *q.Blanks[0].Trim {
		t.Fatalf("q2 meta unexpected: %+v", q.Blanks)
	}
	if q := questions[2]; q.Reference != "print(1)" || q.Stem != "输出 1" {
		t.Fatalf("q3 meta unexpected: %+v", q)
	}
}

func TestPushNowIncludesPaperMetadata(t *testing.T) {
	svc, roomID := newSessionTestService(t)
	trimTrue := true
	paper := model.Paper{
		MultiplePartial: true,
		Questions: []model.Question{
			{
				ID: "q1", Type: "single", Stem: "<p>选择 <b>正确</b> 项</p>", Score: 5,
				Options: []model.Option{{Key: "A", Text: "甲"}, {Key: "B", Text: "乙"}},
				Answer:  json.RawMessage(`["B"]`),
			},
			{
				ID: "q2", Type: "blank", Stem: "<p>填空</p>", Score: 4,
				Blanks:       []model.BlankSpec{{Accept: []string{"x", "X"}, IgnoreCase: true, Trim: &trimTrue}},
				CodeTemplate: "a = {{1}}",
			},
		},
	}
	exam, err := svc.SaveExam(ExamInput{Title: "上报元数据测试", DurationMin: 60, Paper: paper}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	sess, err := svc.CreateExamSession(SessionInput{
		ExamID: exam.ID, RoomID: roomID("303"), Name: "第一场",
		StartAt: fmtTime(now.Add(-time.Minute)), EndAt: fmtTime(now.Add(10 * time.Minute)),
		StudentExamNos: []string{"S001"},
	}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	answers := map[string]json.RawMessage{
		"q1": json.RawMessage(`{"choice":"B"}`),
		"q2": json.RawMessage(`{"blanks":["x"]}`),
	}
	if _, _, err := svc.StudentSubmit("S001", sess.ID, answers, "10.0.0.1", "test"); err != nil {
		t.Fatal(err)
	}

	if err := svc.EndExamSession(sess.ID, "admin", false); err != nil {
		t.Fatal(err)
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
	if n, err := svc.PushNow(); err != nil || n != 1 {
		t.Fatalf("PushNow = %d, %v", n, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(batches) != 1 {
		t.Fatalf("batches = %d", len(batches))
	}
	b := batches[0]
	if !b.MultiplePartial || len(b.Questions) != 2 {
		t.Fatalf("batch metadata unexpected: partial=%v questions=%+v", b.MultiplePartial, b.Questions)
	}
	q1 := b.Questions[0]
	if q1.Stem != "选择 正确 项" || strings.Contains(q1.Stem, "<") || len(q1.Options) != 2 || string(q1.Answer) != `["B"]` {
		t.Fatalf("q1 report unexpected: %+v", q1)
	}
	q2 := b.Questions[1]
	if q2.CodeTemplate != "a = {{1}}" || len(q2.Blanks) != 1 || len(q2.Blanks[0].Accept) != 2 || !q2.Blanks[0].IgnoreCase || q2.Blanks[0].Trim == nil || !*q2.Blanks[0].Trim {
		t.Fatalf("q2 report unexpected: %+v", q2)
	}
}
