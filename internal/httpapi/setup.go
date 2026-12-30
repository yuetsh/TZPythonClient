package httpapi

import (
	"net"
	"net/http"
	"strings"

	"tzpython/internal/auth"
	"tzpython/internal/service"
)

// isLocalRequest 判断请求是否来自运行本程序的机器本身（回环地址或本机网卡地址）。
// 首次初始化管理员账号只允许本机操作，防止局域网内其他人抢先设置。
func isLocalRequest(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = strings.Trim(r.RemoteAddr, "[]")
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	return isLocalIP(ip)
}

func isLocalIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if ip.IsLoopback() {
		return true
	}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return false
	}
	for _, a := range addrs {
		var aip net.IP
		switch v := a.(type) {
		case *net.IPNet:
			aip = v.IP
		case *net.IPAddr:
			aip = v.IP
		}
		if aip != nil && aip.Equal(ip) {
			return true
		}
	}
	return false
}

// adminSetupStatus 公开接口：前端判断是否处于“首次初始化”状态，以及当前是否在本机。
func (s *Server) adminSetupStatus(w http.ResponseWriter, r *http.Request) {
	needs, err := s.svc.NeedsSetup()
	if err != nil {
		s.internalError(w, err)
		return
	}
	ok(w, map[string]any{
		"needs_setup":      needs,
		"local":            isLocalRequest(r),
		"default_username": service.DefaultAdminUser,
	})
}

// adminSetup 首次初始化管理员账号：仅当没有任何管理员且请求来自本机时允许。
func (s *Server) adminSetup(w http.ResponseWriter, r *http.Request) {
	if !isLocalRequest(r) {
		fail(w, http.StatusForbidden, 40302, "首次初始化只能在运行本程序的教师机上完成，请到教师机打开管理台操作")
		return
	}
	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	token, err := s.svc.SetupAdmin(in.Username, in.Password)
	if err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	setCookie(w, adminCookie, token, "/api/admin", 12*3600)
	ok(w, map[string]any{
		"csrf_token": auth.CSRFForToken(token),
		"username":   strings.TrimSpace(in.Username),
	})
}

// adminRecover 本机找回管理员密码：仅教师机本机可调用，把 admin 重置为指定密码并自动登录。
func (s *Server) adminRecover(w http.ResponseWriter, r *http.Request) {
	if !isLocalRequest(r) {
		fail(w, http.StatusForbidden, 40302, "忘记密码只能在运行本程序的教师机上重置，请到教师机本机打开管理台操作")
		return
	}
	var in struct {
		Password string `json:"password"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	token, err := s.svc.RecoverAdmin(in.Password)
	if err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	setCookie(w, adminCookie, token, "/api/admin", 12*3600)
	ok(w, map[string]any{
		"csrf_token": auth.CSRFForToken(token),
		"username":   service.DefaultAdminUser,
	})
}
