package service

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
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
}

type ReportRecord struct {
	ClientUUID   string                     `json:"client_uuid"`
	Revision     int                        `json:"revision"`
	ScoreVersion int                        `json:"score_version,omitempty"`
	ExamNo       string                     `json:"exam_no"`
	School       string                     `json:"school,omitempty"`
	Name         string                     `json:"name"`
	ClassName    string                     `json:"class_name"`
	RoomID       string                     `json:"room_id"`
	SessionID    string                     `json:"session_id,omitempty"`
	SessionName  string                     `json:"session_name,omitempty"`
	ExamID       string                     `json:"exam_id"`
	ExamTitle    string                     `json:"exam_title"`
	SubmittedAt  string                     `json:"submitted_at"`
	UpdatedAt    string                     `json:"updated_at"`
	IP           string                     `json:"ip"`
	UA           string                     `json:"ua"`
	Answers      map[string]json.RawMessage `json:"answers"`
	Scores       []ReportScore              `json:"scores"`
	TotalScore   *float64                   `json:"total_score"`
}

type ReportOption struct {
	Key  string `json:"key"`
	Text string `json:"text"`
}

type ReportBlank struct {
	Accept     []string `json:"accept"`
	IgnoreCase bool     `json:"ignore_case,omitempty"`
	Trim       *bool    `json:"trim,omitempty"`
}

// ReportQuestion 是随成绩一起上报的题目快照（仅用于数据中心展示答题详情，不参与判分）。
type ReportQuestion struct {
	ID           string          `json:"id"`
	Type         string          `json:"type"`
	Stem         string          `json:"stem,omitempty"`
	Score        float64         `json:"score"`
	Options      []ReportOption  `json:"options,omitempty"`
	Answer       json.RawMessage `json:"answer,omitempty"`
	Blanks       []ReportBlank   `json:"blanks,omitempty"`
	CodeTemplate string          `json:"code_template,omitempty"`
	Reference    string          `json:"reference,omitempty"`
}

type ReportBatch struct {
	RoomID          string           `json:"room_id"`
	School          string           `json:"school,omitempty"`
	RoomName        string           `json:"room_name,omitempty"`
	SessionID       string           `json:"session_id,omitempty"`
	SessionName     string           `json:"session_name,omitempty"`
	ExamID          string           `json:"exam_id"`
	BatchID         string           `json:"batch_id"`
	MultiplePartial bool             `json:"multiple_partial,omitempty"`
	Questions       []ReportQuestion `json:"questions,omitempty"`
	Records         []ReportRecord   `json:"records"`
}

var (
	reportImgTagRe  = regexp.MustCompile(`(?i)<img\b[^>]*>`)
	reportLineTagRe = regexp.MustCompile(`(?i)<\s*(?:br|/p|/pre|/div|/li|/tr|/h[1-4])\b[^>]*>`)
)

// reportPlainStem 把富文本题干转为纯文本摘要，图片替换为占位符，供数据中心只读展示。
func reportPlainStem(stem string) string {
	s := reportImgTagRe.ReplaceAllString(stem, "[图片]")
	s = reportLineTagRe.ReplaceAllString(s, "\n")
	// 严格清洗后再解码实体。前端用文本节点显示，保留 Python 代码的缩进和空行。
	s = strings.Trim(html.UnescapeString(StripHTML(s)), "\r\n")
	if r := []rune(s); len(r) > 2000 {
		s = string(r[:2000]) + "…"
	}
	return s
}

func reportTruncate(s string, max int) string {
	if max <= 0 {
		return ""
	}
	if r := []rune(s); len(r) > max {
		return string(r[:max]) + "…"
	}
	return s
}

// reportPaperMeta 从锁内读取的同一版试卷构造快照。
func reportPaperMeta(exam *Exam) (bool, []ReportQuestion) {
	paper := exam.Paper
	out := make([]ReportQuestion, 0, len(paper.Questions))
	for _, q := range paper.Questions {
		rq := ReportQuestion{
			ID:    q.ID,
			Type:  q.Type,
			Stem:  reportPlainStem(q.Stem),
			Score: q.Score,
		}
		for _, opt := range q.Options {
			rq.Options = append(rq.Options, ReportOption{Key: opt.Key, Text: opt.Text})
		}
		if len(q.Answer) > 0 {
			rq.Answer = append(json.RawMessage(nil), q.Answer...)
		}
		for _, b := range q.Blanks {
			rq.Blanks = append(rq.Blanks, ReportBlank{
				Accept:     append([]string(nil), b.Accept...),
				IgnoreCase: b.IgnoreCase,
				Trim:       b.Trim,
			})
		}
		rq.CodeTemplate = q.CodeTemplate
		rq.Reference = reportTruncate(q.Reference, 2000)
		out = append(out, rq)
	}
	return paper.MultiplePartial, out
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

const (
	// 数据中心单批最多 5000 条、请求体最多 32 MB；留出余量后按此拆分。
	defaultReportBatchRecords = 5000
	defaultReportBatchBytes   = 30 << 20
)

// buildReportRecords 生成某场考试（可选指定考试场次）的提交记录。
// onlyUnsynced=true 时只取指定场次中未上报且符合上报时机的记录（用于推送）；false 取全部已提交记录（用于导出）。
func (s *Service) buildReportRecords(examID, sessionID string, cfg ReportConfig, onlyUnsynced bool) ([]ReportRecord, []int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reportRecordsLocked(examID, sessionID, cfg, onlyUnsynced)
}

func (s *Service) reportRecordsLocked(examID, sessionID string, cfg ReportConfig, onlyUnsynced bool) ([]ReportRecord, []int64, error) {
	var title string
	if err := s.db.QueryRow(`SELECT title FROM exams WHERE id=?`, examID).Scan(&title); err != nil {
		return nil, nil, err
	}
	roomID := s.reportRoomID(cfg)
	sqlStr := `SELECT s.id, s.client_uuid, s.revision, s.score_version, s.exam_no, COALESCE(st.school,''), COALESCE(st.name,''), COALESCE(c.name,''),
		COALESCE(s.submitted_at,''), s.updated_at, s.ip, s.ua, s.answers_json, s.total_score,
		COALESCE(s.session_id,''), COALESCE(es.name,'')
		FROM submissions s
		LEFT JOIN exam_sessions es ON es.id = s.session_id
		LEFT JOIN students st ON st.exam_no = s.exam_no
		LEFT JOIN classes c ON c.id = st.class_id
		WHERE s.exam_id=? AND s.status='submitted'`
	args := []any{examID}
	if onlyUnsynced {
		sqlStr += ` AND s.synced=0 AND COALESCE(s.session_id,'')=?`
		args = append(args, sessionID)
		sqlStr += ` AND s.grading_status='graded' AND EXISTS(SELECT 1 FROM exams WHERE id=s.exam_id AND (source<>'center' OR answers_ready=1))`
	} else if sessionID != "" {
		sqlStr += ` AND s.session_id=?`
		args = append(args, sessionID)
	}
	sqlStr += ` ORDER BY s.exam_no`
	rows, err := s.db.Query(sqlStr, args...)
	if err != nil {
		return nil, nil, err
	}
	type rawSub struct {
		id                                          int64
		clientUUID, examNo, school, name, className string
		submittedAt, updatedAt, ip, ua, answers     string
		sessionID, sessionName                      string
		revision, scoreVersion                      int
		total                                       *float64
	}
	var subs []rawSub
	for rows.Next() {
		var r rawSub
		if err := rows.Scan(&r.id, &r.clientUUID, &r.revision, &r.scoreVersion, &r.examNo, &r.school, &r.name, &r.className,
			&r.submittedAt, &r.updatedAt, &r.ip, &r.ua, &r.answers, &r.total, &r.sessionID, &r.sessionName); err != nil {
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
			ClientUUID: r.clientUUID, Revision: r.revision, ScoreVersion: r.scoreVersion, ExamNo: r.examNo, School: r.school, Name: r.name, ClassName: r.className,
			RoomID: roomID, SessionID: r.sessionID, SessionName: r.sessionName, ExamID: examID, ExamTitle: title,
			SubmittedAt: r.submittedAt, UpdatedAt: r.updatedAt,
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
			Source: sc.Source, Comment: sc.Comment,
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

// 构造批次时与试卷同步、重判共用锁，网络请求期间不占锁。
func (s *Service) buildReportBatch(examID, sessionID, sessionName string, cfg ReportConfig) (ReportBatch, []int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	exam, err := s.loadExam(examID)
	if err != nil {
		return ReportBatch{}, nil, err
	}
	var open int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM exam_sessions WHERE exam_id=? AND status<>'ended' AND (id=? OR start_at<=?)`, examID, sessionID, nowStr()).Scan(&open); err != nil {
		return ReportBatch{}, nil, err
	}
	if open > 0 {
		return ReportBatch{}, nil, errors.New("考试尚未结束或正在收卷，请收卷完成后再上报")
	}
	records, ids, err := s.reportRecordsLocked(examID, sessionID, cfg, true)
	if err != nil {
		return ReportBatch{}, nil, err
	}
	partial, questions := reportPaperMeta(exam)
	return ReportBatch{RoomID: s.reportRoomID(cfg), School: cfg.School, RoomName: cfg.RoomName,
		SessionID: sessionID, SessionName: sessionName, ExamID: examID, BatchID: auth.NewUUID(), Records: records,
		MultiplePartial: partial, Questions: questions}, ids, nil
}

// 仅在中心确认整批已落库或重复内容完全相同时标记同步。
// 冲突或回执丢失时整批保留，已写入的记录重试时按幂等重复处理。
func verifyReceipt(body []byte, batch ReportBatch) error {
	var r struct {
		Code *int `json:"code"`
		Data struct {
			BatchID                              string `json:"batch_id"`
			Received, Inserted, Updated, Ignored int
			Duplicates                           *int `json:"duplicates"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &r); err != nil || r.Code == nil || *r.Code != 0 || r.Data.BatchID != batch.BatchID || r.Data.Received != len(batch.Records) {
		return errors.New("中心回执无效或批次不匹配，未标记同步")
	}
	d := r.Data
	if d.Duplicates == nil {
		return errors.New("中心不支持成绩版本回执，请先升级数据中心")
	}
	if d.Inserted < 0 || d.Updated < 0 || d.Ignored < 0 || d.Inserted+d.Updated+d.Ignored != d.Received || d.Ignored != *d.Duplicates {
		return errors.New("中心未确认全部成绩，请核对中心与本机的成绩版本后重试")
	}
	return nil
}

type reportChunk struct {
	records []ReportRecord
	ids     []int64
}

// splitReportBatch 按条数和序列化后的请求体大小拆分批次；返回每批的记录和对应提交 ID。
func splitReportBatch(batch ReportBatch, ids []int64, maxRecords, maxBytes int) ([]reportChunk, error) {
	if len(batch.Records) != len(ids) {
		return nil, errors.New("上报记录与提交 ID 数量不一致")
	}
	if len(batch.Records) == 0 {
		return nil, nil
	}
	if maxRecords <= 0 {
		maxRecords = defaultReportBatchRecords
	}
	if maxBytes <= 0 {
		maxBytes = defaultReportBatchBytes
	}
	base := batch
	base.Records = []ReportRecord{}
	baseJSON, err := json.Marshal(base)
	if err != nil {
		return nil, err
	}
	overhead := len(baseJSON)
	if overhead > maxBytes {
		return nil, fmt.Errorf("上报批次元数据超过单批大小上限（%d 字节）", overhead)
	}

	var chunks []reportChunk
	var records []ReportRecord
	var chunkIDs []int64
	bytesUsed := overhead
	flush := func() {
		if len(records) == 0 {
			return
		}
		chunks = append(chunks, reportChunk{records: records, ids: chunkIDs})
		records = nil
		chunkIDs = nil
		bytesUsed = overhead
	}
	for i, rec := range batch.Records {
		recJSON, err := json.Marshal(rec)
		if err != nil {
			return nil, err
		}
		add := len(recJSON)
		if len(records) > 0 {
			add++ // 逗号
		}
		if len(records) >= maxRecords || bytesUsed+add > maxBytes {
			if len(records) == 0 {
				return nil, fmt.Errorf("第 %d 条上报记录超过单批大小上限", i+1)
			}
			flush()
			add = len(recJSON)
			if overhead+add > maxBytes {
				return nil, fmt.Errorf("第 %d 条上报记录超过单批大小上限", i+1)
			}
		}
		records = append(records, rec)
		chunkIDs = append(chunkIDs, ids[i])
		bytesUsed += add
	}
	flush()
	return chunks, nil
}

// PushNow 把符合条件且未上报的提交推送到外部中心。返回推送条数。
func (s *Service) PushNow() (int, error) {
	if !pushMu.TryLock() {
		return 0, errors.New("正在上报中，请稍候")
	}
	defer pushMu.Unlock()

	cfg := s.GetReportConfig()
	if strings.TrimSpace(cfg.URL) == "" {
		cfg.URL = DefaultReportURL
	}
	if strings.TrimSpace(cfg.Token) == "" {
		return 0, errors.New("请先在「数据中心上报」页完成机房绑定")
	}
	s.FillReportDefaults(&cfg)
	var closing int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM exam_sessions WHERE status<>'ended' AND end_at<=?`, nowStr()).Scan(&closing); err != nil {
		return 0, err
	}
	if closing > 0 {
		return 0, errors.New("仍有场次正在收卷，请稍后再上报")
	}
	var ungraded int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM submissions s JOIN exams e ON e.id=s.exam_id
		WHERE s.status='submitted' AND s.synced=0 AND s.grading_status<>'graded'
		AND (e.source<>'center' OR e.answers_ready=1)`).Scan(&ungraded); err != nil {
		return 0, err
	}
	if ungraded > 0 {
		return 0, fmt.Errorf("还有 %d 份试卷未完成判分，请在「提交与成绩」中检查判题状态", ungraded)
	}
	total := 0
	for {
		examID, sessionID, sessionName := "", "", ""
		q := `SELECT s.exam_id, COALESCE(s.session_id,'') FROM submissions s JOIN exams e ON e.id=s.exam_id WHERE s.status='submitted' AND s.synced=0 AND s.grading_status='graded' AND (e.source<>'center' OR e.answers_ready=1)`
		q += ` GROUP BY s.exam_id, COALESCE(s.session_id,'') ORDER BY MAX(s.id) DESC LIMIT 1`
		if err := s.db.QueryRow(q).Scan(&examID, &sessionID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				break
			}
			return total, err
		}
		if sessionID != "" {
			_ = s.db.QueryRow(`SELECT COALESCE(name,'') FROM exam_sessions WHERE id=?`, sessionID).Scan(&sessionName)
		}
		batch, ids, err := s.buildReportBatch(examID, sessionID, sessionName, cfg)
		if err != nil {
			return total, err
		}
		if len(ids) == 0 {
			break
		}
		chunks, err := splitReportBatch(batch, ids, s.reportBatchMaxRecords, s.reportBatchMaxBytes)
		if err != nil {
			return total, err
		}
		for _, chunk := range chunks {
			chunkBatch := batch
			chunkBatch.BatchID = auth.NewUUID()
			chunkBatch.Records = chunk.records
			pushed, err := s.pushReportBatch(chunkBatch, chunk.ids, cfg)
			if err != nil {
				return total, err
			}
			total += pushed
		}
	}
	return total, nil
}

func (s *Service) pushReportBatch(batch ReportBatch, ids []int64, cfg ReportConfig) (int, error) {
	records := batch.Records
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
		} else if err := verifyReceipt(respBody, batch); err != nil {
			failMsg = err.Error()
		}
	}
	now := nowStr()
	if failMsg != "" {
		if len(failMsg) > 500 {
			failMsg = failMsg[:500]
		}
		for i, id := range ids {
			_, _ = s.db.Exec(`UPDATE submissions SET sync_error=? WHERE id=? AND revision=? AND score_version=? AND client_uuid=?`,
				failMsg, id, records[i].Revision, records[i].ScoreVersion, records[i].ClientUUID)
		}
		_, _ = s.db.Exec(`INSERT INTO report_logs(kind, payload_id, count, status, error, created_at) VALUES('submissions',?,?,'failed',?,?)`,
			batch.BatchID, len(ids), failMsg, now)
		return 0, errors.New("上报失败：" + failMsg)
	}
	for i, id := range ids {
		res, err := s.db.Exec(`UPDATE submissions SET synced=1, synced_version=score_version, sync_error='' WHERE id=? AND revision=? AND score_version=? AND client_uuid=?`,
			id, records[i].Revision, records[i].ScoreVersion, records[i].ClientUUID)
		if err != nil {
			return 0, err
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			return 0, errors.New("上报期间成绩已更新，请在判分完成后重新上报")
		}
	}
	_, _ = s.db.Exec(`INSERT INTO report_logs(kind, payload_id, count, status, error, created_at) VALUES('submissions',?,?,'ok','',?)`,
		batch.BatchID, len(ids), now)
	return len(ids), nil
}

// DefaultReportURL 是数据中心默认上报地址。
const DefaultReportURL = "https://tzpython.xuyue.cc/api/report"

// centerBaseURL 由上报地址推导数据中心根地址，例如
// https://tzpython.xuyue.cc/api/report -> https://tzpython.xuyue.cc。
func centerBaseURL(reportURL string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(reportURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", errors.New("上报地址无效，请在配置中填写 http:// 或 https:// 开头的完整地址")
	}
	path := strings.TrimRight(u.Path, "/")
	path = strings.TrimSuffix(path, "/report")
	path = strings.TrimSuffix(path, "/api")
	u.Path = path
	u.RawQuery = ""
	u.Fragment = ""
	return strings.TrimRight(u.String(), "/"), nil
}
