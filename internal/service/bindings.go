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

// RoomBindingRecord 是保存在本机的机房绑定申请记录。
type RoomBindingRecord struct {
	ClaimID    string `json:"claim_id"`
	PollToken  string `json:"poll_token"`
	School     string `json:"school"`
	RoomName   string `json:"room_name"`
	RoomID     string `json:"room_id"`
	CreatedAt  string `json:"created_at"`
	LastStatus string `json:"last_status"`
}

// RoomBindingState 是返回给管理台的机房绑定状态。
type RoomBindingState struct {
	Status    string `json:"status"` // unbound / pending / approved / rejected / revoked
	School    string `json:"school"`
	RoomName  string `json:"room_name"`
	RoomID    string `json:"room_id"`
	ClaimedAt string `json:"claimed_at,omitempty"`
	Message   string `json:"message,omitempty"`
}

type centerBindTicket struct {
	ClaimID   string `json:"claim_id"`
	PollToken string `json:"poll_token"`
	Status    string `json:"status"`
}

type centerBindStatus struct {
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

// centerPostJSON 向数据中心发送 POST JSON 请求（不带机房令牌，用于机房绑定申请与状态查询）。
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
	// 标明客户端版本与系统，便于数据中心管理员在待确认申请中识别来源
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

// StartRoomBinding 向数据中心发起机房绑定申请；管理员确认后自动取得机房令牌。
// remark 为可选的申请人/备注，展示在数据中心待确认列表中帮助管理员识别来源。
func (s *Service) StartRoomBinding(school, roomName, roomID, remark, actor string) (RoomBindingState, error) {
	school = strings.TrimSpace(school)
	roomName = strings.TrimSpace(roomName)
	roomID = strings.TrimSpace(roomID)
	remark = strings.TrimSpace(remark)
	if school == "" || roomName == "" {
		return RoomBindingState{}, errors.New("请选择学校和机房")
	}
	clientName, _ := os.Hostname()
	payload := map[string]string{
		"school": school, "room_name": roomName, "room_id": roomID, "client_name": clientName, "remark": remark,
	}
	// 换绑时带上本机旧绑定凭据：新绑定生效后数据中心据此自动释放旧机房绑定
	if cfg := s.GetReportConfig(); strings.TrimSpace(cfg.Token) != "" && strings.TrimSpace(cfg.RoomID) != "" {
		payload["previous_room_id"] = strings.TrimSpace(cfg.RoomID)
		payload["previous_token"] = strings.TrimSpace(cfg.Token)
	}
	var prevRec RoomBindingRecord
	if s.getJSON(settingBinding, &prevRec) && prevRec.LastStatus == "pending" && prevRec.ClaimID != "" {
		payload["previous_claim_id"] = prevRec.ClaimID
		payload["previous_poll_token"] = prevRec.PollToken
	}
	var ticket centerBindTicket
	if err := s.centerPostJSON("/api/rooms/bind", payload, &ticket, 15*time.Second); err != nil {
		return RoomBindingState{}, err
	}
	rec := RoomBindingRecord{
		ClaimID: ticket.ClaimID, PollToken: ticket.PollToken,
		School: school, RoomName: roomName, RoomID: roomID,
		CreatedAt: nowStr(), LastStatus: "pending",
	}
	if err := s.setJSON(settingBinding, rec); err != nil {
		return RoomBindingState{}, err
	}
	s.Audit(actor, "room_bind_start", school+"/"+roomName)
	if ticket.Status == "approved" {
		// 数据中心已自动通过（机房无冲突）：立即查询状态取得机房令牌
		if st, err := s.RoomBindingStatus(actor); err == nil {
			return st, nil
		}
	}
	return RoomBindingState{
		Status: "pending", School: school, RoomName: roomName, RoomID: roomID, ClaimedAt: rec.CreatedAt,
	}, nil
}


// ReleaseRoomBinding 在退出登录或删除所有数据前，凭本机当前绑定凭据向数据中心解除机房绑定，
// 并清空本机的绑定令牌/申请记录，避免数据中心残留已绑定状态。
// 数据中心不可达时返回错误且保留本机凭据，便于后续重试或重新登录后继续使用。
func (s *Service) ReleaseRoomBinding(actor string) error {
	cfg := s.GetReportConfig()
	var rec RoomBindingRecord
	hasRec := s.getJSON(settingBinding, &rec)
	payload := map[string]string{}
	action := ""
	if strings.TrimSpace(cfg.Token) != "" && strings.TrimSpace(cfg.RoomID) != "" {
		payload["room_id"] = strings.TrimSpace(cfg.RoomID)
		payload["token"] = strings.TrimSpace(cfg.Token)
		action = cfg.RoomID
	} else if hasRec && rec.LastStatus == "pending" && rec.ClaimID != "" {
		payload["claim_id"] = rec.ClaimID
		payload["poll_token"] = rec.PollToken
		action = rec.School + "/" + rec.RoomName
	} else {
		return nil
	}
	if err := s.centerPostJSON("/api/rooms/unbind", payload, nil, 15*time.Second); err != nil {
		// 中心侧已不存在该机房或凭据已失效时视为已解除；网络错误等保留本机凭据
		var ce *centerCallError
		if !errors.As(err, &ce) || (ce.Status != http.StatusNotFound && ce.Status != http.StatusUnauthorized && ce.Status != http.StatusBadRequest) {
			return err
		}
	}
	if strings.TrimSpace(cfg.Token) != "" || strings.TrimSpace(cfg.RoomID) != "" {
		cfg.Token = ""
		cfg.RoomID = ""
		if err := s.setJSON(settingReport, cfg); err != nil {
			return err
		}
	}
	if hasRec {
		_, _ = s.db.Exec(`DELETE FROM settings WHERE key=?`, settingBinding)
	}
	s.Audit(actor, "room_bind_release", action)
	return nil
}

// ClearLocalRoomBinding 清空本机绑定令牌与申请记录（不调用数据中心），
// 用于上报地址切换到另一个数据中心后清理原数据中心凭据。
func (s *Service) ClearLocalRoomBinding(actor string) error {
	cfg := s.GetReportConfig()
	changed := false
	if strings.TrimSpace(cfg.Token) != "" || strings.TrimSpace(cfg.RoomID) != "" {
		cfg.Token = ""
		cfg.RoomID = ""
		if err := s.setJSON(settingReport, cfg); err != nil {
			return err
		}
		changed = true
	}
	if _, err := s.db.Exec(`DELETE FROM settings WHERE key=?`, settingBinding); err != nil {
		return err
	}
	if changed {
		s.Audit(actor, "room_bind_clear", cfg.School+"/"+cfg.RoomName)
	}
	return nil
}

// syncGeneralSettingsFromBinding 在机房绑定生效后，把本机学校/机房同步为数据中心确认的绑定机房，
// 避免在「数据中心上报」页更换机房后，本机设置（顶栏显示、班级/机房按学校过滤等）仍停留在旧机房。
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

// tryCompleteRoomBinding 在访问数据中心前尝试完成待确认的机房绑定（仅在本地有 pending 记录时联网查询），
// 使管理员确认后无需打开管理台页面也能在上报/拉取/取答案时自动拿到机房令牌。
func (s *Service) tryCompleteRoomBinding(actor string) {
	var rec RoomBindingRecord
	if !s.getJSON(settingBinding, &rec) {
		return
	}
	if rec.LastStatus != "pending" {
		return
	}
	_, _ = s.RoomBindingStatus(actor)
}

// RoomBindingStatus 查询/推进本机机房绑定状态：有待确认申请时向数据中心轮询，
// 管理员确认后把机房令牌自动写入上报配置。
func (s *Service) RoomBindingStatus(actor string) (RoomBindingState, error) {
	cfg := s.GetReportConfig()
	var rec RoomBindingRecord
	if !s.getJSON(settingBinding, &rec) {
		if strings.TrimSpace(cfg.Token) != "" {
			_ = s.syncGeneralSettingsFromBinding(cfg.School, cfg.RoomName)
			return RoomBindingState{Status: "approved", School: cfg.School, RoomName: cfg.RoomName, RoomID: cfg.RoomID}, nil
		}
		fill := cfg
		s.FillReportDefaults(&fill)
		return RoomBindingState{Status: "unbound", School: fill.School, RoomName: fill.RoomName}, nil
	}

	var st centerBindStatus
	err := s.centerPostJSON("/api/rooms/bind/status", map[string]string{
		"claim_id": rec.ClaimID, "poll_token": rec.PollToken,
	}, &st, 15*time.Second)
	if err != nil {
		var ce *centerCallError
		if errors.As(err, &ce) && (ce.Status == http.StatusNotFound || ce.Status == http.StatusUnauthorized) {
			_, _ = s.db.Exec(`DELETE FROM settings WHERE key=?`, settingBinding)
			if strings.TrimSpace(cfg.Token) != "" {
				_ = s.syncGeneralSettingsFromBinding(cfg.School, cfg.RoomName)
				return RoomBindingState{
					Status: "approved", School: cfg.School, RoomName: cfg.RoomName, RoomID: cfg.RoomID,
					Message: "绑定申请已失效，当前仍使用原绑定机房",
				}, nil
			}
			fill := cfg
			s.FillReportDefaults(&fill)
			return RoomBindingState{Status: "unbound", School: fill.School, RoomName: fill.RoomName, Message: "绑定申请已失效，请重新绑定"}, nil
		}
		base := RoomBindingState{
			School: rec.School, RoomName: rec.RoomName, RoomID: rec.RoomID, ClaimedAt: rec.CreatedAt,
			Message: err.Error(),
		}
		switch {
		case rec.LastStatus == "approved" && strings.TrimSpace(cfg.Token) != "":
			base.Status = "approved"
			base.School, base.RoomName, base.RoomID = cfg.School, cfg.RoomName, cfg.RoomID
			_ = s.syncGeneralSettingsFromBinding(cfg.School, cfg.RoomName)
		case rec.LastStatus == "rejected" || rec.LastStatus == "revoked":
			base.Status = rec.LastStatus
		default:
			base.Status = "pending"
		}
		return base, nil
	}

	switch st.Status {
	case "pending":
		rec.LastStatus = "pending"
		_ = s.setJSON(settingBinding, rec)
		return RoomBindingState{Status: "pending", School: rec.School, RoomName: rec.RoomName, RoomID: rec.RoomID, ClaimedAt: rec.CreatedAt}, nil
	case "approved":
		changed := cfg.Token != st.Token || cfg.RoomID != st.RoomID || cfg.School != st.School || cfg.RoomName != st.RoomName
		cfg.Token = st.Token
		cfg.RoomID = st.RoomID
		cfg.School = st.School
		cfg.RoomName = st.RoomName
		cfg.Mode = "after_grading"
		if changed {
			if err := s.setJSON(settingReport, cfg); err != nil {
				return RoomBindingState{}, err
			}
		}
		rec.LastStatus = "approved"
		rec.School, rec.RoomName, rec.RoomID = st.School, st.RoomName, st.RoomID
		if err := s.setJSON(settingBinding, rec); err != nil {
			return RoomBindingState{}, err
		}
		if changed {
			s.Audit(actor, "room_bind_approved", st.School+"/"+st.RoomName)
		}
		_ = s.syncGeneralSettingsFromBinding(st.School, st.RoomName)
		return RoomBindingState{Status: "approved", School: st.School, RoomName: st.RoomName, RoomID: st.RoomID, ClaimedAt: rec.CreatedAt}, nil
	case "rejected":
		rec.LastStatus = "rejected"
		_ = s.setJSON(settingBinding, rec)
		return RoomBindingState{
			Status: "rejected", School: rec.School, RoomName: rec.RoomName, RoomID: rec.RoomID, ClaimedAt: rec.CreatedAt,
			Message: "数据中心管理员拒绝了绑定申请，请核对学校与机房后重新绑定",
		}, nil
	case "revoked":
		rec.LastStatus = "revoked"
		_ = s.setJSON(settingBinding, rec)
		if strings.TrimSpace(cfg.Token) != "" {
			cfg.Token = ""
			cfg.RoomID = ""
			_ = s.setJSON(settingReport, cfg)
		}
		return RoomBindingState{
			Status: "revoked", School: rec.School, RoomName: rec.RoomName, RoomID: rec.RoomID, ClaimedAt: rec.CreatedAt,
			Message: "机房绑定已被数据中心解除，请重新绑定",
		}, nil
	default:
		return RoomBindingState{}, fmt.Errorf("数据中心返回未知绑定状态：%s", st.Status)
	}
}
