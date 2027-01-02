// Package loadtest 提供可重复执行的机房并发回归测试。
//
// 默认跳过，避免拖慢日常单元测试。执行 50 人和 100 人两轮：
//
//	TZ_LOADTEST=1 go test ./internal/loadtest -v
//
// 只跑指定人数（例如 50）：
//
//	TZ_LOADTEST=1 TZ_LOADTEST_STUDENTS=50 go test ./internal/loadtest -v
package loadtest

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"tzpython"
	"tzpython/internal/httpapi"
	"tzpython/internal/model"
	"tzpython/internal/service"
	"tzpython/internal/store"
)

const (
	loadTestIPHeader  = "X-Loadtest-IP"
	loadQuestionCount = 37
	programQuestionID = "p1"
	simpleProgram     = "print(2)"
)

type loadStudent struct {
	examNo string
	name   string
	ip     string
	client *http.Client

	sessionID string
}

type loadHarness struct {
	svc       *service.Service
	db        *sql.DB
	baseURL   string
	sessionID string
	answers   map[string]any
	students  []*loadStudent
}

// TestMachineRoomConcurrency 模拟整间机房同时登录、取卷、保存、试运行和交卷，
// 并等待正式判题结束，验证每份答卷都完整入库。
func TestMachineRoomConcurrency(t *testing.T) {
	if os.Getenv("TZ_LOADTEST") != "1" {
		t.Skip("设置 TZ_LOADTEST=1 后执行机房并发回归测试")
	}
	if testing.Short() {
		t.Skip("并发回归测试不在 -short 模式执行")
	}
	counts := []int{50, 100}
	if raw := strings.TrimSpace(os.Getenv("TZ_LOADTEST_STUDENTS")); raw != "" {
		counts = nil
		for _, part := range strings.Split(raw, ",") {
			n, err := strconv.Atoi(strings.TrimSpace(part))
			if err != nil || n < 1 || n > 100 {
				t.Fatalf("TZ_LOADTEST_STUDENTS 无效: %q", raw)
			}
			counts = append(counts, n)
		}
	}
	for _, n := range counts {
		n := n
		t.Run(fmt.Sprintf("%d人", n), func(t *testing.T) {
			runMachineRoomConcurrency(t, n)
		})
	}
}

func runMachineRoomConcurrency(t *testing.T, n int) {
	t.Helper()
	h := newHarness(t, n)
	runPhase(t, "登录", n, func(i int) error {
		return h.postJSON(i, "POST", "/api/student/login", map[string]any{
			"name":    h.students[i].name,
			"exam_no": h.students[i].examNo,
		}, nil)
	})
	runPhase(t, "获取试卷", n, func(i int) error {
		var out struct {
			SessionID string `json:"session_id"`
			Status    string `json:"status"`
		}
		if err := h.postJSON(i, "GET", "/api/student/exam", nil, &out); err != nil {
			return err
		}
		if out.Status != "running" {
			return fmt.Errorf("场次状态为 %q", out.Status)
		}
		if out.SessionID == "" {
			return fmt.Errorf("缺少场次编号")
		}
		h.students[i].sessionID = out.SessionID
		return nil
	})
	runPhase(t, "保存答案", n, func(i int) error {
		return h.postJSON(i, "PUT", "/api/student/answers", map[string]any{
			"session_id": h.students[i].sessionID,
			"draft_seq":  1,
			"answers":    h.answers,
		}, nil)
	})
	runPhase(t, "Python 试运行", n, func(i int) error {
		var out struct {
			Status string `json:"status"`
			Stdout string `json:"stdout"`
		}
		if err := h.postJSON(i, "POST", "/api/student/run-code", map[string]any{
			"session_id":  h.students[i].sessionID,
			"question_id": programQuestionID,
			"code":        simpleProgram,
			"input":       "",
		}, &out); err != nil {
			return err
		}
		if out.Status != "success" || strings.TrimSpace(out.Stdout) != "2" {
			return fmt.Errorf("运行结果异常: status=%q stdout=%q", out.Status, out.Stdout)
		}
		return nil
	})
	runPhase(t, "交卷", n, func(i int) error {
		var out struct {
			Revision int `json:"revision"`
		}
		if err := h.postJSON(i, "POST", "/api/student/submit", map[string]any{
			"session_id": h.students[i].sessionID,
			"answers":    h.answers,
		}, &out); err != nil {
			return err
		}
		if out.Revision < 1 {
			return fmt.Errorf("提交版本号异常: %d", out.Revision)
		}
		return nil
	})

	waitGrading(t, h.db, h.sessionID, n)
	verifyResults(t, h, n)
	if rt := h.svc.Info("loadtest").PythonRuntime; rt.Capacity < 2 || rt.Capacity > 8 {
		t.Fatalf("Python 并发上限异常: %+v", rt)
	}
}

func newHarness(t *testing.T, n int) *loadHarness {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(dir + "/loadtest.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := store.Migrate(db, tzpython.MigrationsFS); err != nil {
		t.Fatal(err)
	}
	svc := service.New(db, dir, "loadtest", nil)
	rows := make([]service.ImportRow, n)
	examNos := make([]string, n)
	for i := 0; i < n; i++ {
		examNo := fmt.Sprintf("L%03d", i+1)
		rows[i] = service.ImportRow{ExamNo: examNo, Name: fmt.Sprintf("考生%03d", i+1), ClassName: "压测班"}
		examNos[i] = examNo
	}
	imported, errs, err := svc.ImportStudents(rows, false)
	if err != nil || imported != n || len(errs) > 0 {
		t.Fatalf("导入学生失败: imported=%d errs=%v err=%v", imported, errs, err)
	}
	paper, answers := buildLoadPaper()
	exam, err := svc.SaveExam(service.ExamInput{Title: "机房并发回归", DurationMin: 60, Paper: paper}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	sess, err := svc.CreateExamSession(service.SessionInput{
		ExamID: exam.ID, Name: fmt.Sprintf("%d人并发场", n),
		StartAt:        now.Add(-time.Minute).Format(time.RFC3339),
		EndAt:          now.Add(time.Hour).Format(time.RFC3339),
		StudentExamNos: examNos,
	}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	svc.Start()
	t.Cleanup(svc.Stop)
	waitPython(t, svc)

	handler := httpapi.New(svc, "loadtest", nil).Handler()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 仅测试夹具：真实机房每个学生有独立来源 IP，本机压测用独立回环地址模拟。
		// 生产路由不读取该请求头。
		if ip := strings.TrimSpace(r.Header.Get(loadTestIPHeader)); ip != "" {
			r.RemoteAddr = net.JoinHostPort(ip, "1234")
		}
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)

	students := make([]*loadStudent, n)
	for i := range students {
		jar, err := cookiejar.New(nil)
		if err != nil {
			t.Fatal(err)
		}
		students[i] = &loadStudent{
			examNo: rows[i].ExamNo,
			name:   rows[i].Name,
			ip:     fmt.Sprintf("10.0.1.%d", i+1),
			client: &http.Client{Jar: jar, Timeout: 2 * time.Minute},
		}
	}
	return &loadHarness{
		svc: svc, db: db, baseURL: srv.URL, sessionID: sess.ID, answers: answers, students: students,
	}
}

func buildLoadPaper() (model.Paper, map[string]any) {
	questions := make([]model.Question, 0, loadQuestionCount)
	answers := make(map[string]any, loadQuestionCount)
	questions = append(questions, model.Question{
		ID: programQuestionID, Type: "program", Stem: "<p>输出 2</p>", Score: 30,
		Language: "python", StarterCode: "print(2)",
		TestCases: []model.TestCase{
			{Input: "", Output: "2\n"},
			{Input: "1\n", Output: "2\n"},
			{Input: "2\n", Output: "2\n"},
		},
		TimeLimitMS: 2000, Reference: simpleProgram,
	})
	answers[programQuestionID] = map[string]any{"code": simpleProgram}
	for i := 1; i < loadQuestionCount; i++ {
		id := fmt.Sprintf("j%02d", i)
		questions = append(questions, model.Question{
			ID: id, Type: "judge", Stem: "<p>1+1=2</p>", Score: 1, Answer: json.RawMessage("true"),
		})
		answers[id] = map[string]any{"bool": true}
	}
	return model.Paper{Questions: questions}, answers
}

func waitPython(t *testing.T, svc *service.Service) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Minute)
	for {
		p, err := svc.PythonPath()
		if err != nil {
			t.Fatalf("Python 初始化失败: %v", err)
		}
		if p != "" {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("等待 Python 初始化超时")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func (h *loadHarness) postJSON(i int, method, path string, body any, dst any) error {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, h.baseURL+path, reader)
	if err != nil {
		return err
	}
	req.Header.Set(loadTestIPHeader, h.students[i].ip)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := h.students[i].client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var envelope struct {
		Code    int             `json:"code"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 10<<20)).Decode(&envelope); err != nil {
		return fmt.Errorf("%s %s: 响应解析失败: %w", method, path, err)
	}
	if resp.StatusCode != http.StatusOK || envelope.Code != 0 {
		return fmt.Errorf("%s %s: HTTP %d code %d: %s", method, path, resp.StatusCode, envelope.Code, envelope.Message)
	}
	if dst != nil && len(envelope.Data) > 0 {
		if err := json.Unmarshal(envelope.Data, dst); err != nil {
			return fmt.Errorf("%s %s: 数据解析失败: %w", method, path, err)
		}
	}
	return nil
}

func runPhase(t *testing.T, name string, n int, fn func(i int) error) {
	t.Helper()
	start := make(chan struct{})
	errs := make([]error, n)
	durations := make([]time.Duration, n)
	var wg sync.WaitGroup
	wg.Add(n)
	for i := 0; i < n; i++ {
		i := i
		go func() {
			defer wg.Done()
			<-start
			started := time.Now()
			errs[i] = fn(i)
			durations[i] = time.Since(started)
		}()
	}
	close(start)
	wg.Wait()
	failed := 0
	var samples []string
	for i, err := range errs {
		if err == nil {
			continue
		}
		failed++
		if len(samples) < 5 {
			samples = append(samples, fmt.Sprintf("#%d: %v", i+1, err))
		}
	}
	if failed > 0 {
		t.Fatalf("%s失败 %d/%d: %s", name, failed, n, strings.Join(samples, "; "))
	}
	sort.Slice(durations, func(i, j int) bool { return durations[i] < durations[j] })
	p50 := durations[n/2]
	p95 := durations[(n*95+99)/100-1]
	t.Logf("%d 人%s: 成功 %d/%d，中位 %s，P95 %s，最慢 %s",
		n, name, n-failed, n, p50.Round(time.Millisecond), p95.Round(time.Millisecond), durations[n-1].Round(time.Millisecond))
}

func waitGrading(t *testing.T, db *sql.DB, sessionID string, n int) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Minute)
	for {
		var pending, failed, waiting int
		row := db.QueryRow(`SELECT
			COALESCE(SUM(CASE WHEN sc.status='pending_run' THEN 1 ELSE 0 END),0),
			COALESCE(SUM(CASE WHEN sc.status='judge_error' THEN 1 ELSE 0 END),0),
			COALESCE(SUM(CASE WHEN sc.status='waiting_answers' THEN 1 ELSE 0 END),0)
			FROM submission_scores sc JOIN submissions s ON s.id=sc.submission_id
			WHERE s.session_id=? AND s.status='submitted'`, sessionID)
		if err := row.Scan(&pending, &failed, &waiting); err != nil {
			t.Fatal(err)
		}
		if failed > 0 || waiting > 0 {
			t.Fatalf("判题失败: judge_error=%d waiting_answers=%d", failed, waiting)
		}
		if pending == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("等待正式判题超时，仍有 %d 个程序题待判（%d 人）", pending, n)
		}
		time.Sleep(300 * time.Millisecond)
	}
}

func verifyResults(t *testing.T, h *loadHarness, n int) {
	t.Helper()
	db := h.db
	var submissions int
	if err := db.QueryRow(`SELECT COUNT(*) FROM submissions WHERE session_id=? AND status='submitted'`, h.sessionID).Scan(&submissions); err != nil {
		t.Fatal(err)
	}
	if submissions != n {
		t.Fatalf("已提交答卷 = %d，期望 %d", submissions, n)
	}
	rows, err := db.Query(`SELECT answers_json FROM submissions WHERE session_id=? AND status='submitted'`, h.sessionID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			t.Fatal(err)
		}
		var answers map[string]json.RawMessage
		if err := json.Unmarshal([]byte(raw), &answers); err != nil || len(answers) != loadQuestionCount {
			t.Fatalf("答卷答案数量异常: len=%d err=%v", len(answers), err)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	var scores, fullProgram int
	if err := db.QueryRow(`SELECT COUNT(*) FROM submission_scores sc JOIN submissions s ON s.id=sc.submission_id
		WHERE s.session_id=? AND s.status='submitted'`, h.sessionID).Scan(&scores); err != nil {
		t.Fatal(err)
	}
	if scores != n*loadQuestionCount {
		t.Fatalf("判分记录 = %d，期望 %d", scores, n*loadQuestionCount)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM submission_scores sc JOIN submissions s ON s.id=sc.submission_id
		WHERE s.session_id=? AND sc.qtype='program' AND sc.status='graded' AND sc.score>=29.999`, h.sessionID).Scan(&fullProgram); err != nil {
		t.Fatal(err)
	}
	if fullProgram != n {
		t.Fatalf("程序题满分答卷 = %d，期望 %d", fullProgram, n)
	}
	t.Logf("%d 人回归校验通过：提交 %d 份，答案 %d 条，判分记录 %d 条，程序题均满分",
		n, submissions, submissions*loadQuestionCount, scores)
}
