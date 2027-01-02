package service

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"runtime"
	"strings"
	"time"

	"tzpython/internal/config"
)

// RoomBindingRecord 是保存在本机的机房绑定记录。
type RoomBindingRecord struct {
	School    string `json:"school"`
	RoomName  string `json:"room_name"`
	RoomID    string `json:"room_id"`
	BoundAt   string `json:"bound_at"`
	BoundName string `json:"bound_name"`
}

// RoomBindingState 是返回给管理台的机房绑定状态（绑定后不可更改）。
type RoomBindingState struct {
	Status    string `json:"status"` // unbound / approved
	School    string `json:"school"`
	RoomName  string `json:"room_name"`
	RoomID    string `json:"room_id"`
	ClaimedAt string `json:"claimed_at,omitempty"`
	Message   string `json:"message,omitempty"`
}

type centerBindResult struct {
	Status   string `json:"status"`
	School   string `json:"school"`
	RoomName string `json:"room_name"`
	RoomID   string `json:"room_id"`
	Token    string `json:"token"`
}

// centerCallError 表示数据中心返回了非 2xx 或业务错误。
type centerCallError struct {
	Status  int
	Message string
}

func (e *centerCallError) Error() string { return e.Message }

func (s *Service) centerBaseFromConfig() (string, error) {
	cfg := s.GetReportConfig()
	reportURL := strings.TrimSpace(cfg.URL)
	if reportURL == "" {
		reportURL = DefaultReportURL
	}
	return centerBaseURL(reportURL)
}

// centerPostJSON 向数据中心发送 POST JSON 请求（不带机房令牌，用于机房绑定与解除绑定）。
func (s *Service) centerPostJSON(path string, payload any, dst any, timeout time.Duration) error {
	base, err := s.centerBaseFromConfig()
	if err != nil {
		return err
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPost, base+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	// 标明客户端版本与系统，便于数据中心管理员识别来源
	req.Header.Set("User-Agent", fmt.Sprintf("tzpythonclient/%s (%s/%s)", config.Version, runtime.GOOS, runtime.GOARCH))
	resp, err := (&http.Client{Timeout: timeout}).Do(req)
	if err != nil {
		return fmt.Errorf("无法连接数据中心：%v", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("读取数据中心响应失败：%v", err)
	}
	var wrap struct {
		Code    int             `json:"code"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	if jerr := json.Unmarshal(raw, &wrap); jerr != nil {
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return &centerCallError{Status: resp.StatusCode, Message: fmt.Sprintf("数据中心返回 %d：%s", resp.StatusCode, centerRespMessage(raw))}
		}
		return errors.New("数据中心返回格式无法解析")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || wrap.Code != 0 {
		msg := strings.TrimSpace(wrap.Message)
		if msg == "" {
			msg = fmt.Sprintf("数据中心返回 %d", resp.StatusCode)
		}
		return &centerCallError{Status: resp.StatusCode, Message: msg}
	}
	if dst != nil && len(wrap.Data) > 0 {
		if err := json.Unmarshal(wrap.Data, dst); err != nil {
			return errors.New("数据中心返回数据格式无法解析")
		}
	}
	return nil
}

// StartRoomBinding 向数据中心提交机房绑定：机房空闲时直接绑定并取得机房令牌。
// 绑定是一次性的：本机已绑定后不能再重新绑定；actor 为当前登录的管理员姓名，作为申请人上报数据中心。
func (s *Service) StartRoomBinding(school, roomName, roomID, actor string) (RoomBindingState, error) {
	school = strings.TrimSpace(school)
	roomName = strings.TrimSpace(roomName)
	roomID = strings.TrimSpace(roomID)
	if school == "" || roomName == "" {
		return RoomBindingState{}, errors.New("请选择学校和机房")
	}
	if cfg := s.GetReportConfig(); strings.TrimSpace(cfg.Token) != "" || strings.TrimSpace(cfg.RoomID) != "" {
		return RoomBindingState{}, errors.New("本机已完成机房绑定，不能重新绑定；如绑定错误请在系统设置中删除所有数据后重新开始")
	}
	clientName, _ := os.Hostname()
	payload := map[string]string{
		"school": school, "room_name": roomName, "room_id": roomID, "client_name": clientName, "remark": strings.TrimSpace(actor),
	}
	var res centerBindResult
	if err := s.centerPostJSON("/api/rooms/bind", payload, &res, 15*time.Second); err != nil {
		return RoomBindingState{}, err
	}
	if strings.TrimSpace(res.Token) == "" {
		return RoomBindingState{}, errors.New("数据中心未返回机房令牌，请稍后重试")
	}
	cfg := s.GetReportConfig()
	cfg.Token = res.Token
	cfg.RoomID = res.RoomID
	cfg.School = res.School
	cfg.RoomName = res.RoomName
	if err := s.SaveReportConfig(cfg, actor); err != nil {
		return RoomBindingState{}, err
	}
	rec := RoomBindingRecord{
		School: res.School, RoomName: res.RoomName, RoomID: res.RoomID,
		BoundAt: nowStr(), BoundName: strings.TrimSpace(actor),
	}
	if err := s.setJSON(settingBinding, rec); err != nil {
		return RoomBindingState{}, err
	}
	_ = s.syncGeneralSettingsFromBinding(res.School, res.RoomName)
	s.Audit(actor, "room_bind", res.School+"/"+res.RoomName)
	return RoomBindingState{
		Status: "approved", School: res.School, RoomName: res.RoomName, RoomID: res.RoomID, ClaimedAt: rec.BoundAt,
	}, nil
}

// ReleaseRoomBinding 在退出登录或删除所有数据前，凭本机机房令牌向数据中心解除绑定，
// 并清空本机令牌/绑定记录，避免数据中心残留已绑定状态。
// 数据中心不可达时返回错误且保留本机凭据。
func (s *Service) ReleaseRoomBinding(actor string) error {
	cfg := s.GetReportConfig()
	token := strings.TrimSpace(cfg.Token)
	roomID := strings.TrimSpace(cfg.RoomID)
	if token != "" && roomID != "" {
		payload := map[string]string{"room_id": roomID, "token": token}
		if err := s.centerPostJSON("/api/rooms/unbind", payload, nil, 15*time.Second); err != nil {
			// 中心侧已不存在该机房或凭据已失效时视为已解除；网络错误等保留本机凭据
			var ce *centerCallError
			if !errors.As(err, &ce) || (ce.Status != http.StatusNotFound && ce.Status != http.StatusUnauthorized && ce.Status != http.StatusBadRequest) {
				return err
			}
		}
		cfg.Token = ""
		cfg.RoomID = ""
		if err := s.setJSON(settingReport, cfg); err != nil {
			return err
		}
		s.Audit(actor, "room_bind_release", cfg.School+"/"+cfg.RoomName)
	}
	_, _ = s.db.Exec(`DELETE FROM settings WHERE key=?`, settingBinding)
	return nil
}

// syncGeneralSettingsFromBinding 在机房绑定生效后，把本机学校/机房同步为数据中心确认的绑定机房。
func (s *Service) syncGeneralSettingsFromBinding(school, roomName string) error {
	school = strings.TrimSpace(school)
	roomName = strings.TrimSpace(roomName)
	if school == "" || roomName == "" {
		return nil
	}
	gs := s.GetGeneralSettings()
	roomID, err := s.ResolveRoom(roomName, school)
	if err != nil {
		return err
	}
	if gs.School == school && gs.RoomID == roomID {
		return nil
	}
	return s.UpdateGeneralSettings(roomID, school, gs.PythonPath)
}

// RoomBindingStatus 返回本机当前机房绑定状态（仅读取本机记录，不访问数据中心）。
func (s *Service) RoomBindingStatus(actor string) (RoomBindingState, error) {
	cfg := s.GetReportConfig()
	if strings.TrimSpace(cfg.Token) != "" && strings.TrimSpace(cfg.RoomID) != "" {
		var rec RoomBindingRecord
		_ = s.getJSON(settingBinding, &rec)
		return RoomBindingState{
			Status: "approved", School: cfg.School, RoomName: cfg.RoomName, RoomID: cfg.RoomID,
			ClaimedAt: rec.BoundAt,
		}, nil
	}
	fill := cfg
	s.FillReportDefaults(&fill)
	return RoomBindingState{Status: "unbound", School: fill.School, RoomName: fill.RoomName}, nil
}
