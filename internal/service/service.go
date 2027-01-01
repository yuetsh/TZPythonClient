package service

import (
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"strings"
	"sync"
	"time"

	"tzpython/internal/auth"
	"tzpython/internal/judge"
)

const (
	settingAI         = "ai_config"
	settingReport     = "report_config"
	settingRoomID     = "room_id"
	settingSchool     = "school"
	settingPythonPath = "python_path"
)

// 时间统一用 UTC RFC3339 字符串存储，便于字符串比较和跨时区显示。
func nowStr() string { return time.Now().UTC().Format(time.RFC3339) }

func fmtTime(t time.Time) string { return t.UTC().Format(time.RFC3339) }

func parseTime(s string) (time.Time, bool) {
	if s == "" {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}, false
	}
	return t, true
}

type Service struct {
	db      *sql.DB
	dataDir string
	version string
	port    int
	logf    func(format string, args ...any)

	mu       sync.Mutex // 保护考试状态与提交相关的读-改-写
	runCh    chan runJob
	aiCh     chan aiJob
	runSem   chan struct{} // 学生试运行并发限制
	stopCh   chan struct{}
	stopOnce sync.Once
	wg       sync.WaitGroup

	pyMu   sync.RWMutex
	pyPath string
	pyErr  error
}

func New(db *sql.DB, dataDir, version string, logf func(string, ...any)) *Service {
	if logf == nil {
		logf = log.Printf
	}
	return &Service{
		db:      db,
		dataDir: dataDir,
		version: version,
		logf:    logf,
		runCh:   make(chan runJob, 512),
		aiCh:    make(chan aiJob, 512),
		runSem:  make(chan struct{}, 8),
		stopCh:  make(chan struct{}),
	}
}

func (s *Service) SetPort(p int) { s.port = p }

func (s *Service) LogError(format string, args ...any) { s.logf(format, args...) }

// RefreshPython 按当前配置重新定位 Python（管理台修改 python_path 或解压内嵌 Python 后调用）。
func (s *Service) RefreshPython() {
	configured := s.getSettingRaw(settingPythonPath)
	p, err := judge.ResolvePython(configured, s.dataDir)
	s.SetPython(p, err)
	if err != nil {
		s.logf("Python 不可用: %v（程序题将无法运行）", err)
	} else {
		s.logf("Python 路径: %s", p)
	}
}

func (s *Service) SetPython(path string, err error) {
	s.pyMu.Lock()
	s.pyPath, s.pyErr = path, err
	s.pyMu.Unlock()
}

func (s *Service) PythonPath() (string, error) {
	s.pyMu.RLock()
	defer s.pyMu.RUnlock()
	return s.pyPath, s.pyErr
}

// Start 启动后台 worker：程序运行队列、AI 阅卷队列、考试超时检查。
func (s *Service) Start() {
	s.wg.Add(5)
	go s.runWorker()
	go s.recoverPendingRuns()
	go s.aiWorker()
	go s.aiWorker()
	go s.tickLoop()
}

// recoverPendingRuns 启动时把上次未跑完的待运行判分任务重新入队（如程序题、代码填空题）。
func (s *Service) recoverPendingRuns() {
	defer s.wg.Done()
	rows, err := s.db.Query(`SELECT s.id, s.revision, sc.question_id FROM submission_scores sc
		JOIN submissions s ON s.id=sc.submission_id
		WHERE sc.status='pending_run' AND s.status='submitted'`)
	if err != nil {
		return
	}
	var jobs []runJob
	for rows.Next() {
		var j runJob
		if rows.Scan(&j.SubmissionID, &j.Revision, &j.QuestionID) == nil {
			jobs = append(jobs, j)
		}
	}
	rows.Close()
	for _, j := range jobs {
		select {
		case s.runCh <- j:
		case <-s.stopCh:
			return
		}
	}
}

func (s *Service) Stop() {
	s.stopOnce.Do(func() { close(s.stopCh) })
	s.wg.Wait()
}

func (s *Service) tickLoop() {
	defer s.wg.Done()
	t1 := time.NewTicker(2 * time.Second)
	t2 := time.NewTicker(30 * time.Second)
	defer t1.Stop()
	defer t2.Stop()
	for {
		select {
		case <-s.stopCh:
			return
		case <-t1.C:
			s.checkSessionTimeouts()
		case <-t2.C:
			_, _ = s.db.Exec(`DELETE FROM sessions WHERE expires_at < ?`, nowStr())
		}
	}
}

func (s *Service) getSettingRaw(key string) string {
	var v string
	if err := s.db.QueryRow(`SELECT value FROM settings WHERE key=?`, key).Scan(&v); err != nil {
		return ""
	}
	return v
}

func (s *Service) setSettingRaw(key, val string) error {
	_, err := s.db.Exec(`INSERT INTO settings(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, val)
	return err
}

func (s *Service) getJSON(key string, dst any) bool {
	raw := s.getSettingRaw(key)
	if raw == "" {
		return false
	}
	return json.Unmarshal([]byte(raw), dst) == nil
}

func (s *Service) setJSON(key string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return s.setSettingRaw(key, string(b))
}

func (s *Service) Audit(actor, action, detail string) {
	_, _ = s.db.Exec(`INSERT INTO audit_logs(actor, action, detail, created_at) VALUES(?,?,?,?)`, actor, action, detail, nowStr())
}

func round2(v float64) float64 {
	return float64(int64(v*100+0.5)) / 100
}

var errNotFound = errors.New("记录不存在")

// ---------- 通用设置 ----------

type GeneralSettings struct {
	School     string `json:"school"`
	RoomID     string `json:"room_id"`
	PythonPath string `json:"python_path"`
}

func (s *Service) GetGeneralSettings() GeneralSettings {
	var g GeneralSettings
	g.School = s.getSettingRaw(settingSchool)
	g.RoomID = s.getSettingRaw(settingRoomID)
	g.PythonPath = s.getSettingRaw(settingPythonPath)
	return g
}

func (s *Service) UpdateGeneralSettings(roomID, school, pythonPath string) error {
	if err := s.setSettingRaw(settingRoomID, strings.TrimSpace(roomID)); err != nil {
		return err
	}
	if err := s.setSettingRaw(settingSchool, strings.TrimSpace(school)); err != nil {
		return err
	}
	return s.setSettingRaw(settingPythonPath, strings.TrimSpace(pythonPath))
}

// ---------- 会话 ----------

// studentOnlineWindow 学生在线判定窗口：超过该时间未收到学生端任何请求（心跳）即视为离线。
// 学生页每 5 秒在内网轮询一次状态；浏览器后台标签定时器最慢约每分钟触发一次，故留足余量。
const studentOnlineWindow = 90 * time.Second

func (s *Service) CreateSession(kind, subject, examID string, ttl time.Duration) (string, error) {
	token := auth.RandomToken(32)
	now := time.Now().UTC()
	tx, err := s.db.Begin()
	if err != nil {
		return "", err
	}
	if _, err := tx.Exec(`DELETE FROM sessions WHERE kind=? AND subject=?`, kind, subject); err != nil {
		tx.Rollback()
		return "", err
	}
	if _, err := tx.Exec(`INSERT INTO sessions(token, kind, subject, exam_id, expires_at, last_seen_at, created_at) VALUES(?,?,?,?,?,?,?)`,
		token, kind, subject, examID, fmtTime(now.Add(ttl)), fmtTime(now), fmtTime(now)); err != nil {
		tx.Rollback()
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return token, nil
}

// TouchSession 刷新会话最近活跃时间（学生端每次已登录请求都会触发，作为内网心跳）。
func (s *Service) TouchSession(kind, token string) {
	if token == "" {
		return
	}
	now := time.Now().UTC()
	// 2 秒内已刷新过则跳过，减少高频轮询的写库次数
	_, _ = s.db.Exec(`UPDATE sessions SET last_seen_at=? WHERE token=? AND kind=? AND last_seen_at < ?`,
		fmtTime(now), token, kind, fmtTime(now.Add(-2*time.Second)))
}

func (s *Service) GetSession(kind, token string) (subject, examID string, ok bool) {
	if token == "" {
		return "", "", false
	}
	var expires string
	err := s.db.QueryRow(`SELECT subject, exam_id, expires_at FROM sessions WHERE token=? AND kind=?`, token, kind).Scan(&subject, &examID, &expires)
	if err != nil {
		return "", "", false
	}
	t, valid := parseTime(expires)
	if !valid || time.Now().UTC().After(t) {
		_, _ = s.db.Exec(`DELETE FROM sessions WHERE token=?`, token)
		return "", "", false
	}
	return subject, examID, true
}

func (s *Service) DeleteSession(kind, token string) {
	if token != "" {
		_, _ = s.db.Exec(`DELETE FROM sessions WHERE token=? AND kind=?`, token, kind)
	}
}

// ---------- 登录限速 ----------

const (
	rateWindow   = 5 * time.Minute
	rateMaxFails = 5
	rateLockTime = 5 * time.Minute
)

func (s *Service) isLocked(key string) bool {
	var lockedUntil string
	if err := s.db.QueryRow(`SELECT locked_until FROM login_attempts WHERE key=?`, key).Scan(&lockedUntil); err != nil {
		return false
	}
	t, ok := parseTime(lockedUntil)
	return ok && time.Now().UTC().Before(t)
}

func (s *Service) recordFail(key string) {
	now := time.Now().UTC()
	var count int
	var windowStart, lockedUntil string
	err := s.db.QueryRow(`SELECT fail_count, window_start, locked_until FROM login_attempts WHERE key=?`, key).Scan(&count, &windowStart, &lockedUntil)
	if err != nil {
		_, _ = s.db.Exec(`INSERT INTO login_attempts(key, fail_count, window_start, locked_until) VALUES(?,?,?,'')`, key, 1, fmtTime(now))
		return
	}
	if t, ok := parseTime(lockedUntil); ok && now.Before(t) {
		return
	}
	if ws, ok := parseTime(windowStart); !ok || now.Sub(ws) > rateWindow {
		count = 0
		windowStart = fmtTime(now)
	}
	count++
	newLocked := ""
	if count >= rateMaxFails {
		newLocked = fmtTime(now.Add(rateLockTime))
		count = 0
		windowStart = fmtTime(now)
	}
	_, _ = s.db.Exec(`UPDATE login_attempts SET fail_count=?, window_start=?, locked_until=? WHERE key=?`, count, windowStart, newLocked, key)
}

func (s *Service) clearFails(key string) {
	_, _ = s.db.Exec(`DELETE FROM login_attempts WHERE key=?`, key)
}
