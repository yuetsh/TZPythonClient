package service

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"tzpython/internal/auth"
)

type ReportScore struct {
	QuestionID string   `json:"question_id"`
	QType      string   `json:"qtype"`
	MaxScore   float64  `json:"max_score"`
	Score      *float64 `json:"score"`
	Source     string   `json:"source"`
	RunStatus  string   `json:"run_status,omitempty"`
	Stdout     string   `json:"stdout,omitempty"`
	Stderr     string   `json:"stderr,omitempty"`
	Comment    string   `json:"comment,omitempty"`
	Model      string   `json:"model,omitempty"`
}

type ReportRecord struct {
	ClientUUID  string                     `json:"client_uuid"`
	Revision    int                        `json:"revision"`
	ExamNo      string                     `json:"exam_no"`
	School      string                     `json:"school,omitempty"`
	Name        string                     `json:"name"`
	ClassName   string                     `json:"class_name"`
	RoomID      string                     `json:"room_id"`
	ExamID      string                     `json:"exam_id"`
	ExamTitle   string                     `json:"exam_title"`
	SubmittedAt string                     `json:"submitted_at"`
	UpdatedAt   string                     `json:"updated_at"`
	IP          string                     `json:"ip"`
	UA          string                     `json:"ua"`
	Answers     map[string]json.RawMessage `json:"answers"`
	Scores      []ReportScore              `json:"scores"`
	TotalScore  float64                    `json:"total_score"`
}

type ReportBatch struct {
	RoomID      string         `json:"room_id"`
	School      string         `json:"school,omitempty"`
	RoomName    string         `json:"room_name,omitempty"`
	TeacherName string         `json:"teacher_name,omitempty"`
	ExamID      string         `json:"exam_id"`
	BatchID     string         `json:"batch_id"`
	Records     []ReportRecord `json:"records"`
}

func (s *Service) reportRoomID(cfg ReportConfig) string {
	if cfg.RoomID != "" {
		return cfg.RoomID
	}
	if gs := s.GetGeneralSettings(); gs.RoomID != "" {
		return gs.RoomID
	}
	return "room"
}

var pushMu sync.Mutex

// buildReportRecords 生成某场考试的提交记录。
// onlyUnsynced=true 时只取未上报且符合上报时机的记录（用于推送）；false 取全部已提交记录（用于导出）。
func (s *Service) buildReportRecords(examID string, cfg ReportConfig, onlyUnsynced bool) ([]ReportRecord, []int64, error) {
	var title string
	if err := s.db.QueryRow(`SELECT title FROM exams WHERE id=?`, examID).Scan(&title); err != nil {
		return nil, nil, errNotFound
	}
	roomID := s.reportRoomID(cfg)
	sqlStr := `SELECT s.id, s.client_uuid, s.revision, s.exam_no, COALESCE(st.school,''), COALESCE(st.name,''), COALESCE(c.name,''),
		COALESCE(s.submitted_at,''), s.updated_at, s.ip, s.ua, s.answers_json, COALESCE(s.total_score,0)
		FROM submissions s
		LEFT JOIN students st ON st.exam_no = s.exam_no
		LEFT JOIN classes c ON c.id = st.class_id
		WHERE s.exam_id=? AND s.status='submitted'`
	if onlyUnsynced {
		sqlStr += ` AND s.synced=0`
		if cfg.Mode != "on_submit" {
			sqlStr += ` AND s.grading_status='graded'`
		}
	}
	sqlStr += ` ORDER BY s.exam_no`
	rows, err := s.db.Query(sqlStr, examID)
	if err != nil {
		return nil, nil, err
	}
	type rawSub struct {
		id                                          int64
		clientUUID, examNo, school, name, className string
		submittedAt, updatedAt, ip, ua, answers     string
		revision                                    int
		total                                       float64
	}
	var subs []rawSub
	for rows.Next() {
		var r rawSub
		if err := rows.Scan(&r.id, &r.clientUUID, &r.revision, &r.examNo, &r.school, &r.name, &r.className,
			&r.submittedAt, &r.updatedAt, &r.ip, &r.ua, &r.answers, &r.total); err != nil {
			rows.Close()
			return nil, nil, err
		}
		subs = append(subs, r)
	}
	rows.Close()

	records := make([]ReportRecord, 0, len(subs))
	ids := make([]int64, 0, len(subs))
	for _, r := range subs {
		rec := ReportRecord{
			ClientUUID: r.clientUUID, Revision: r.revision, ExamNo: r.examNo, School: r.school, Name: r.name, ClassName: r.className,
			RoomID: roomID, ExamID: examID, ExamTitle: title, SubmittedAt: r.submittedAt, UpdatedAt: r.updatedAt,
			IP: r.ip, UA: r.ua, TotalScore: r.total, Answers: map[string]json.RawMessage{},
		}
		_ = json.Unmarshal([]byte(r.answers), &rec.Answers)
		rec.Scores = s.reportScores(r.id)
		records = append(records, rec)
		ids = append(ids, r.id)
	}
	return records, ids, nil
}

func (s *Service) reportScores(subID int64) []ReportScore {
	scores := s.loadScores(subID)
	runs := map[string]RunRow{}
	for _, r := range s.loadRuns(subID) {
		runs[r.QuestionID] = r
	}
	out := make([]ReportScore, 0, len(scores))
	for _, sc := range scores {
		rs := ReportScore{
			QuestionID: sc.QuestionID, QType: sc.QType, MaxScore: sc.MaxScore, Score: sc.Score,
			Source: sc.Source, Comment: sc.Comment, Model: sc.Model,
		}
		if run, ok := runs[sc.QuestionID]; ok {
			rs.RunStatus = run.RunStatus
			rs.Stdout = run.Stdout
			rs.Stderr = run.Stderr
		}
		out = append(out, rs)
	}
	return out
}

// PushNow 把符合条件且未上报的提交推送到外部中心。返回推送条数。
func (s *Service) PushNow(manual bool) (int, error) {
	if !pushMu.TryLock() {
		return 0, errors.New("正在上报中，请稍候")
	}
	defer pushMu.Unlock()

	cfg := s.GetReportConfig()
	if strings.TrimSpace(cfg.URL) == "" {
		return 0, errors.New("未配置上报地址")
	}
	s.FillReportDefaults(&cfg, "")
	var examID string
	q := `SELECT exam_id FROM submissions WHERE status='submitted' AND synced=0`
	if cfg.Mode != "on_submit" {
		q += ` AND grading_status='graded'`
	}
	q += ` GROUP BY exam_id ORDER BY MAX(id) DESC LIMIT 1`
	if err := s.db.QueryRow(q).Scan(&examID); err != nil {
		return 0, nil // 没有需要上报的数据
	}
	records, ids, err := s.buildReportRecords(examID, cfg, true)
	if err != nil {
		return 0, err
	}
	if len(ids) == 0 {
		return 0, nil
	}
	batch := ReportBatch{
		RoomID: s.reportRoomID(cfg), School: cfg.School, RoomName: cfg.RoomName, TeacherName: cfg.TeacherName,
		ExamID: examID, BatchID: auth.NewUUID(), Records: records,
	}
	body, err := json.Marshal(batch)
	if err != nil {
		return 0, err
	}
	req, err := http.NewRequest(http.MethodPost, cfg.URL, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	if cfg.Token != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.Token)
		mac := hmac.New(sha256.New, []byte(cfg.Token))
		mac.Write(body)
		req.Header.Set("X-Signature", hex.EncodeToString(mac.Sum(nil)))
	}
	req.Header.Set("X-Room-Id", batch.RoomID)

	client := &http.Client{Timeout: 30 * time.Second}
	var failMsg string
	resp, derr := client.Do(req)
	if derr != nil {
		failMsg = derr.Error()
	} else {
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			failMsg = fmt.Sprintf("中心返回 %d: %s", resp.StatusCode, strings.TrimSpace(string(respBody)))
		}
	}
	now := nowStr()
	if failMsg != "" {
		if len(failMsg) > 500 {
			failMsg = failMsg[:500]
		}
		for _, id := range ids {
			_, _ = s.db.Exec(`UPDATE submissions SET sync_error=? WHERE id=?`, failMsg, id)
		}
		_, _ = s.db.Exec(`INSERT INTO report_logs(kind, payload_id, count, status, error, created_at) VALUES('submissions',?,?,'failed',?,?)`,
			batch.BatchID, len(ids), failMsg, now)
		return 0, errors.New("上报失败：" + failMsg)
	}
	for _, id := range ids {
		_, _ = s.db.Exec(`UPDATE submissions SET synced=1, sync_error='' WHERE id=?`, id)
	}
	_, _ = s.db.Exec(`INSERT INTO report_logs(kind, payload_id, count, status, error, created_at) VALUES('submissions',?,?,'ok','',?)`,
		batch.BatchID, len(ids), now)
	return len(ids), nil
}

func (s *Service) autoReport() {
	cfg := s.GetReportConfig()
	if !cfg.Enabled || strings.TrimSpace(cfg.URL) == "" {
		return
	}
	if _, err := s.PushNow(false); err != nil {
		s.logf("自动上报失败: %v", err)
	}
}

// DefaultReportURL 是数据中心默认上报地址。
const DefaultReportURL = "https://tzpython.xuyue.cc/api/report"

// DirectoryRoom 是数据中心公开的学校/机房目录项。
type DirectoryRoom struct {
	School   string `json:"school"`
	RoomName string `json:"room_name"`
}

// ReportDirectory 是数据中心公开的学校/机房目录。
type ReportDirectory struct {
	Schools []string        `json:"schools"`
	Rooms   []DirectoryRoom `json:"rooms"`
}

// centerBaseURL 由上报地址推导数据中心根地址，例如
// https://tzpython.xuyue.cc/api/report -> https://tzpython.xuyue.cc。
func centerBaseURL(reportURL string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(reportURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", errors.New("上报地址无效，请在配置中填写 http:// 或 https:// 开头的完整地址")
	}
	path := strings.TrimRight(u.Path, "/")
	path = strings.TrimSuffix(path, "/report")
	path = strings.TrimSuffix(path, "/v1")
	path = strings.TrimSuffix(path, "/api")
	u.Path = path
	u.RawQuery = ""
	u.Fragment = ""
	return strings.TrimRight(u.String(), "/"), nil
}

// PullReportDirectory 从数据中心拉取已登记的学校与机房信息（公开只读接口）。
func (s *Service) PullReportDirectory() (ReportDirectory, error) {
	cfg := s.GetReportConfig()
	reportURL := strings.TrimSpace(cfg.URL)
	if reportURL == "" {
		reportURL = DefaultReportURL
	}
	base, err := centerBaseURL(reportURL)
	if err != nil {
		return ReportDirectory{}, err
	}
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Get(base + "/api/directory")
	if err != nil {
		return ReportDirectory{}, fmt.Errorf("无法连接数据中心：%v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode == http.StatusNotFound {
		return ReportDirectory{}, errors.New("数据中心不支持拉取学校机房信息，请升级数据中心程序")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return ReportDirectory{}, fmt.Errorf("数据中心返回 %d：%s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var wrap struct {
		Code    int             `json:"code"`
		Message string          `json:"message"`
		Data    ReportDirectory `json:"data"`
	}
	if err := json.Unmarshal(body, &wrap); err != nil {
		return ReportDirectory{}, errors.New("数据中心不支持拉取学校机房信息，请升级数据中心程序")
	}
	if wrap.Code != 0 {
		msg := wrap.Message
		if msg == "" {
			msg = "未知错误"
		}
		return ReportDirectory{}, errors.New("拉取数据中心学校机房信息失败：" + msg)
	}
	out := ReportDirectory{Schools: []string{}, Rooms: []DirectoryRoom{}}
	seenSchool := map[string]bool{}
	seenRoom := map[string]bool{}
	for _, r := range wrap.Data.Rooms {
		school := strings.TrimSpace(r.School)
		roomName := strings.TrimSpace(r.RoomName)
		if school == "" || roomName == "" {
			continue
		}
		key := school + "\x00" + roomName
		if seenRoom[key] {
			continue
		}
		seenRoom[key] = true
		out.Rooms = append(out.Rooms, DirectoryRoom{School: school, RoomName: roomName})
		if !seenSchool[school] {
			seenSchool[school] = true
			out.Schools = append(out.Schools, school)
		}
	}
	// 兼容只返回 schools 列表的数据中心
	if len(out.Rooms) == 0 {
		for _, sc := range wrap.Data.Schools {
			sc = strings.TrimSpace(sc)
			if sc != "" && !seenSchool[sc] {
				seenSchool[sc] = true
				out.Schools = append(out.Schools, sc)
			}
		}
	}
	sort.Strings(out.Schools)
	sort.Slice(out.Rooms, func(i, j int) bool {
		if out.Rooms[i].School != out.Rooms[j].School {
			return out.Rooms[i].School < out.Rooms[j].School
		}
		return out.Rooms[i].RoomName < out.Rooms[j].RoomName
	})
	return out, nil
}
