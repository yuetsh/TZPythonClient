package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// CenterPaper 是数据中心试卷库中的一份可拉取试卷。
type CenterPaper struct {
	Version         string `json:"version,omitempty"`
	AnswersReleased bool   `json:"answers_released"`
	FullCreditCount int    `json:"full_credit_count,omitempty"`
	VoidCount       int    `json:"void_count,omitempty"`
	ID              string `json:"id"`
	Title           string `json:"title"`
	Filename        string `json:"filename"`
	Size            int64  `json:"size"`
	UpdatedAt       string `json:"updated_at"`
	CreatedAt       string `json:"created_at"`
}

func (s *Service) centerRequest(method, path string, timeout time.Duration) (*http.Response, error) {
	return s.centerRequestBody(method, path, nil, timeout)
}

func (s *Service) centerRequestBody(method, path string, body io.Reader, timeout time.Duration) (*http.Response, error) {
	s.tryCompleteRoomBinding("system")
	cfg := s.GetReportConfig()
	reportURL := strings.TrimSpace(cfg.URL)
	if reportURL == "" {
		reportURL = DefaultReportURL
	}
	base, err := centerBaseURL(reportURL)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequest(method, base+path, body)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if tok := strings.TrimSpace(cfg.Token); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	client := &http.Client{Timeout: timeout}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("无法连接数据中心：%v", err)
	}
	return resp, nil
}

func centerRespMessage(body []byte) string {
	var wrap struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(body, &wrap) == nil && strings.TrimSpace(wrap.Message) != "" {
		return strings.TrimSpace(wrap.Message)
	}
	return strings.TrimSpace(string(body))
}

// PullCenterPapers 从数据中心拉取可用的试卷列表（公开只读接口）。
func (s *Service) PullCenterPapers() ([]CenterPaper, error) {
	resp, err := s.centerRequest(http.MethodGet, "/api/papers", 10*time.Second)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode == http.StatusNotFound {
		return nil, errors.New("数据中心不支持拉取试卷，请升级数据中心程序")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("数据中心返回 %d：%s", resp.StatusCode, centerRespMessage(body))
	}
	var wrap struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    struct {
			Papers []CenterPaper `json:"papers"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &wrap); err != nil {
		return nil, errors.New("数据中心不支持拉取试卷，请升级数据中心程序")
	}
	if wrap.Code != 0 {
		msg := wrap.Message
		if msg == "" {
			msg = "未知错误"
		}
		return nil, errors.New("拉取数据中心试卷列表失败：" + msg)
	}
	out := make([]CenterPaper, 0, len(wrap.Data.Papers))
	for _, p := range wrap.Data.Papers {
		p.ID = strings.TrimSpace(p.ID)
		p.Title = strings.TrimSpace(p.Title)
		p.Filename = strings.TrimSpace(p.Filename)
		if p.ID == "" {
			continue
		}
		if p.Title == "" {
			p.Title = p.Filename
		}
		if p.Title == "" {
			p.Title = p.ID
		}
		out = append(out, p)
	}
	return out, nil
}

// ImportCenterPaper 从数据中心下载指定试卷并导入为本机试卷；
// 若本机已拉取过同一份试卷，则在允许时用中心最新内容原地更新（不可重复创建）。
func (s *Service) ImportCenterPaper(id, actor string) (*Exam, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, errors.New("请选择要拉取的试卷")
	}
	resp, err := s.centerRequest(http.MethodGet, "/api/papers/"+url.PathEscape(id)+"/download", 60*time.Second)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, errors.New("数据中心找不到该试卷，可能已被删除")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("数据中心返回 %d：%s", resp.StatusCode, centerRespMessage(body))
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxPaperImportSize+1))
	if err != nil {
		return nil, errors.New("下载试卷失败")
	}
	if len(data) > maxPaperImportSize {
		return nil, fmt.Errorf("试卷文件不能超过 %d MB", maxPaperImportSize>>20)
	}
	if len(data) == 0 {
		return nil, errors.New("数据中心返回的试卷文件为空")
	}
	filename := ""
	if cd := resp.Header.Get("Content-Disposition"); cd != "" {
		if _, params, err := mime.ParseMediaType(cd); err == nil {
			filename = strings.TrimSpace(params["filename"])
		}
	}
	if filename == "" {
		ext := ".json"
		if isZipMagic(data) {
			ext = ".zip"
		}
		filename = "center-paper-" + id + ext
	}
	updatedAt := resp.Header.Get("X-Paper-Updated-At")
	version := resp.Header.Get("X-Paper-Version")
	return s.importExamFileWithSourceVersion(filename, data, actor, ExamSourceCenter, id, updatedAt, version)
}
