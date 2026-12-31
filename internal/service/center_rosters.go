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

// 名单类型：学生名单 / 教师名单（各学校任课老师也参加考试，班级为「教师」）。
const (
	RosterKindStudent = "student"
	RosterKindTeacher = "teacher"
	TeacherClassName  = "教师"
)

// NormalizeRosterKind 校验并规范化名单类型，空值默认为学生名单。
func NormalizeRosterKind(kind string) (string, error) {
	kind = strings.ToLower(strings.TrimSpace(kind))
	switch kind {
	case "", RosterKindStudent:
		return RosterKindStudent, nil
	case RosterKindTeacher:
		return RosterKindTeacher, nil
	default:
		return "", errors.New("名单类型无效，仅支持学生名单或教师名单")
	}
}

// CenterRoster 是数据中心名单库中的一份可拉取名单。
type CenterRoster struct {
	ID        string `json:"id"`
	School    string `json:"school,omitempty"`
	Kind      string `json:"kind"`
	Title     string `json:"title"`
	Filename  string `json:"filename"`
	Size      int64  `json:"size"`
	UpdatedAt string `json:"updated_at"`
	CreatedAt string `json:"created_at"`
}

// PullCenterRosters 从数据中心拉取本校可用的名单列表（公开只读接口）。
// kind 为 student 或 teacher；数据中心旧版本返回的名单无 kind 字段，按学生名单处理。
// 教师机必须在「系统设置」中设置本机学校，只能拉取本校名单。
func (s *Service) PullCenterRosters(kind string) ([]CenterRoster, error) {
	kind, err := NormalizeRosterKind(kind)
	if err != nil {
		return nil, err
	}
	school := s.localSchool()
	if school == "" {
		return nil, errors.New("请先在「系统设置」中设置本机学校后再拉取数据中心名单")
	}
	q := url.Values{}
	if kind != RosterKindStudent {
		q.Set("kind", kind)
	}
	q.Set("school", school)
	path := "/api/rosters?" + q.Encode()
	resp, err := s.centerRequest(http.MethodGet, path, 10*time.Second)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode == http.StatusNotFound {
		return nil, errors.New("数据中心不支持拉取名单，请升级数据中心程序")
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
		return nil, errors.New("数据中心不支持拉取名单，请升级数据中心程序")
	}
	if wrap.Code != 0 {
		msg := wrap.Message
		if msg == "" {
			msg = "未知错误"
		}
		return nil, errors.New("拉取数据中心名单列表失败：" + msg)
	}
	out := make([]CenterRoster, 0, len(wrap.Data.Rosters))
	for _, r := range wrap.Data.Rosters {
		r.ID = strings.TrimSpace(r.ID)
		r.School = strings.TrimSpace(r.School)
		r.Kind = strings.ToLower(strings.TrimSpace(r.Kind))
		r.Title = strings.TrimSpace(r.Title)
		r.Filename = strings.TrimSpace(r.Filename)
		if r.ID == "" {
			continue
		}
		// 兼容旧版数据中心（不返回 school）：带了其他学校字段则跳过，只保留本校或未标注的
		if r.School != "" && r.School != school {
			continue
		}
		// 兼容旧版数据中心（不返回 kind，全部按学生名单处理）
		if r.Kind == "" {
			r.Kind = RosterKindStudent
		}
		if r.Kind != kind {
			continue
		}
		if r.Kind != RosterKindStudent && r.Kind != RosterKindTeacher {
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

// DownloadCenterRoster 从数据中心下载指定名单（学生/教师）的原始文件。
func (s *Service) DownloadCenterRoster(id string) (filename string, data []byte, err error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return "", nil, errors.New("请选择要拉取的名单")
	}
	resp, err := s.centerRequest(http.MethodGet, "/api/rosters/"+url.PathEscape(id)+"/download", 30*time.Second)
	if err != nil {
		return "", nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return "", nil, errors.New("数据中心找不到该名单，可能已被删除")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return "", nil, fmt.Errorf("数据中心返回 %d：%s", resp.StatusCode, centerRespMessage(body))
	}
	data, err = io.ReadAll(io.LimitReader(resp.Body, maxRosterImportSize+1))
	if err != nil {
		return "", nil, errors.New("下载名单失败")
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
