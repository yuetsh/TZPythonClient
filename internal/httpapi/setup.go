package httpapi

import (
	"net"
	"net/http"
	"strings"

	"tzpython/internal/auth"
)

// isLocalRequest 判断请求是否来自由本机发起的本机访问：来源 IP 必须是回环或本机网卡地址，
// 且 Host 必须是 localhost、回环或本机网卡地址。仅检查来源 IP 会被 DNS rebinding 绕过
// （攻击者域名解析到 127.0.0.1 时，浏览器发出的 Host 仍是攻击者域名），所以两处都必须校验。
func isLocalRequest(r *http.Request) bool {
	if !isLocalHost(r.Host) {
		return false
	}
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

// isLocalHost 判断请求 Host（可带端口）是否指向本机可访问地址。
// 允许 localhost 与回环/本机网卡 IP，不允许解析到本机的任意外部域名。
func isLocalHost(raw string) bool {
	host := strings.TrimSpace(raw)
	if host == "" {
		return false
	}
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	} else {
		host = strings.Trim(host, "[]")
	}
	host = strings.TrimSuffix(host, ".")
	if strings.EqualFold(host, "localhost") {
		return true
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
		"needs_setup": needs,
		"local":       isLocalRequest(r),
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

// adminRecover 本机找回管理员密码：仅教师机本机可调用，把管理员主账号重置为指定密码并自动登录。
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
	username, token, err := s.svc.RecoverAdmin(in.Password)
	if err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	setCookie(w, adminCookie, token, "/api/admin", 12*3600)
	ok(w, map[string]any{
		"csrf_token": auth.CSRFForToken(token),
		"username":   username,
	})
}
