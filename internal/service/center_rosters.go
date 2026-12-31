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

const maxRosterImportSize = 10 << 20 // 与教师机本地名单导入上限一致

// CenterRoster 是数据中心学生名单库中的一份可拉取名单。
type CenterRoster struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Filename  string `json:"filename"`
	Size      int64  `json:"size"`
	UpdatedAt string `json:"updated_at"`
	CreatedAt string `json:"created_at"`
}

// PullCenterRosters 从数据中心拉取可用的学生名单列表（公开只读接口）。
func (s *Service) PullCenterRosters() ([]CenterRoster, error) {
	resp, err := s.centerRequest(http.MethodGet, "/api/rosters", 10*time.Second)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode == http.StatusNotFound {
		return nil, errors.New("数据中心不支持拉取学生名单，请升级数据中心程序")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("数据中心返回 %d：%s", resp.StatusCode, centerRespMessage(body))
	}
	var wrap struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    struct {
			Rosters []CenterRoster `json:"rosters"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &wrap); err != nil {
		return nil, errors.New("数据中心不支持拉取学生名单，请升级数据中心程序")
	}
	if wrap.Code != 0 {
		msg := wrap.Message
		if msg == "" {
			msg = "未知错误"
		}
		return nil, errors.New("拉取数据中心学生名单列表失败：" + msg)
	}
	out := make([]CenterRoster, 0, len(wrap.Data.Rosters))
	for _, r := range wrap.Data.Rosters {
		r.ID = strings.TrimSpace(r.ID)
		r.Title = strings.TrimSpace(r.Title)
		r.Filename = strings.TrimSpace(r.Filename)
		if r.ID == "" {
			continue
		}
		if r.Title == "" {
			r.Title = r.Filename
		}
		if r.Title == "" {
			r.Title = r.ID
		}
		out = append(out, r)
	}
	return out, nil
}

// DownloadCenterRoster 从数据中心下载指定学生名单的原始文件。
func (s *Service) DownloadCenterRoster(id string) (filename string, data []byte, err error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return "", nil, errors.New("请选择要拉取的学生名单")
	}
	resp, err := s.centerRequest(http.MethodGet, "/api/rosters/"+url.PathEscape(id)+"/download", 30*time.Second)
	if err != nil {
		return "", nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return "", nil, errors.New("数据中心找不到该学生名单，可能已被删除")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return "", nil, fmt.Errorf("数据中心返回 %d：%s", resp.StatusCode, centerRespMessage(body))
	}
	data, err = io.ReadAll(io.LimitReader(resp.Body, maxRosterImportSize+1))
	if err != nil {
		return "", nil, errors.New("下载学生名单失败")
	}
	if len(data) > maxRosterImportSize {
		return "", nil, fmt.Errorf("名单文件不能超过 %d MB", maxRosterImportSize>>20)
	}
	if len(data) == 0 {
		return "", nil, errors.New("数据中心返回的名单文件为空")
	}
	if cd := resp.Header.Get("Content-Disposition"); cd != "" {
		if _, params, perr := mime.ParseMediaType(cd); perr == nil {
			filename = strings.TrimSpace(params["filename"])
		}
	}
	if filename == "" {
		ext := ".csv"
		trimmed := strings.TrimSpace(string(data))
		if strings.HasPrefix(trimmed, "[") {
			ext = ".json"
		}
		filename = "center-roster-" + id + ext
	}
	return filename, data, nil
}
