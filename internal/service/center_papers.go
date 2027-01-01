package service

import (
	"database/sql"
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
	ID        string `json:"id"`
	Title     string `json:"title"`
	Filename  string `json:"filename"`
	Size      int64  `json:"size"`
	UpdatedAt string `json:"updated_at"`
	CreatedAt string `json:"created_at"`
}

func (s *Service) centerRequest(method, path string, timeout time.Duration) (*http.Response, error) {
	cfg := s.GetReportConfig()
	reportURL := strings.TrimSpace(cfg.URL)
	if reportURL == "" {
		reportURL = DefaultReportURL
	}
	base, err := centerBaseURL(reportURL)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequest(method, base+path, nil)
	if err != nil {
		return nil, err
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

// ImportCenterPaper 从数据中心下载指定试卷并导入为本机试卷（同一份试卷不能重复拉取）。
func (s *Service) ImportCenterPaper(id, actor string) (*Exam, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, errors.New("请选择要拉取的试卷")
	}
	if title, err := s.findExamByCenterPaperID(id); err != nil {
		return nil, err
	} else if title != "" {
		return nil, duplicateCenterPaperError(title)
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
	return s.importExamFileWithSource(filename, data, actor, ExamSourceCenter, id)
}

func duplicateCenterPaperError(title string) error {
	if title == "" {
		return errors.New("该试卷已从数据中心拉取过，不能重复拉取；如需重新拉取请先删除本机对应试卷")
	}
	return fmt.Errorf("该试卷已从数据中心拉取过（本机试卷「%s」），不能重复拉取；如需重新拉取请先删除该试卷", title)
}

// findExamByCenterPaperID 返回本机已拉取的同一份数据中心试卷标题；未拉取过时返回空字符串。
func (s *Service) findExamByCenterPaperID(centerPaperID string) (string, error) {
	var title string
	err := s.db.QueryRow(`SELECT title FROM exams WHERE center_paper_id=? AND center_paper_id<>'' LIMIT 1`, centerPaperID).Scan(&title)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", nil
		}
		return "", err
	}
	return title, nil
}
