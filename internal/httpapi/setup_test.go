package httpapi

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"tzpython"
	"tzpython/internal/service"
	"tzpython/internal/store"
)

func TestIsLocalIP(t *testing.T) {
	if !isLocalIP(net.ParseIP("127.0.0.1")) {
		t.Fatal("127.0.0.1 should be local")
	}
	if !isLocalIP(net.ParseIP("::1")) {
		t.Fatal("::1 should be local")
	}
	if isLocalIP(net.ParseIP("8.8.8.8")) {
		t.Fatal("8.8.8.8 should not be local")
	}
	if isLocalIP(nil) {
		t.Fatal("nil should not be local")
	}
	addrs, err := net.InterfaceAddrs()
	if err == nil {
		for _, a := range addrs {
			var ip net.IP
			switch v := a.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if ip != nil && !ip.IsLoopback() {
				if !isLocalIP(ip) {
					t.Fatalf("interface address %v should be local", ip)
				}
				break
			}
		}
	}
}

func TestIsLocalRequestHostAndRemote(t *testing.T) {
	cases := []struct {
		name, remote, host string
		want               bool
	}{
		{"loopback ip host", "127.0.0.1:1234", "127.0.0.1:8080", true},
		{"loopback localhost", "127.0.0.1:1234", "localhost:8080", true},
		{"uppercase localhost", "127.0.0.1:1234", "LOCALHOST:8080", true},
		{"localhost no port", "127.0.0.1:1234", "localhost", true},
		{"ipv6 loopback host", "127.0.0.1:1234", "[::1]:8080", true},
		{"ipv6 remote", "[::1]:1234", "[::1]:8080", true},
		{"dns rebinding host", "127.0.0.1:1234", "evil.example", false},
		{"lan remote", "192.0.2.10:1234", "192.0.2.10:8080", false},
		{"foreign host with local remote", "127.0.0.1:1234", "8.8.8.8:8080", false},
		{"empty host", "127.0.0.1:1234", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest("POST", "/api/admin/setup", nil)
			req.RemoteAddr = tc.remote
			req.Host = tc.host
			if got := isLocalRequest(req); got != tc.want {
				t.Fatalf("isLocalRequest(remote=%q host=%q) = %v, want %v", tc.remote, tc.host, got, tc.want)
			}
		})
	}
}

func newSetupTestServer(t *testing.T) (*service.Service, http.Handler) {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "exam.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := store.Migrate(db, tzpython.MigrationsFS); err != nil {
		t.Fatal(err)
	}
	svc := service.New(db, dir, "test", nil)
	return svc, New(svc, "test", nil).Handler()
}

func TestAdminSetupRejectsDNSRebindingHost(t *testing.T) {
	svc, handler := newSetupTestServer(t)
	req := httptest.NewRequest("POST", "/api/admin/setup", strings.NewReader(`{"username":"张老师","password":"secret1"}`))
	req.RemoteAddr = "127.0.0.1:1234"
	req.Host = "evil.example:8080"
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("setup foreign host status=%d body=%s", rec.Code, rec.Body.String())
	}
	if needs, err := svc.NeedsSetup(); err != nil || !needs {
		t.Fatalf("admin should not be created by foreign host: needs=%v err=%v", needs, err)
	}
}

func TestAdminSetupAllowsLocalHost(t *testing.T) {
	svc, handler := newSetupTestServer(t)
	req := httptest.NewRequest("POST", "/api/admin/setup", strings.NewReader(`{"username":"张老师","password":"secret1"}`))
	req.RemoteAddr = "127.0.0.1:1234"
	req.Host = "127.0.0.1:8080"
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("setup local host status=%d body=%s", rec.Code, rec.Body.String())
	}
	if needs, err := svc.NeedsSetup(); err != nil || needs {
		t.Fatalf("admin should be created by local host: needs=%v err=%v", needs, err)
	}
}

func TestAdminSetupStatusLocalFlag(t *testing.T) {
	_, handler := newSetupTestServer(t)
	check := func(host string, want bool) {
		t.Helper()
		req := httptest.NewRequest("GET", "/api/admin/setup", nil)
		req.RemoteAddr = "127.0.0.1:1234"
		req.Host = host
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("setup status host=%q code=%d body=%s", host, rec.Code, rec.Body.String())
		}
		var out struct {
			Data struct {
				Local bool `json:"local"`
			} `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		if out.Data.Local != want {
			t.Fatalf("setup status host=%q local=%v, want %v", host, out.Data.Local, want)
		}
	}
	check("evil.example", false)
	check("127.0.0.1:8080", true)
}

func TestAdminRecoverRejectsDNSRebindingHost(t *testing.T) {
	svc, handler := newSetupTestServer(t)
	adminToken, err := svc.SetupAdmin("张老师", "secret1")
	if err != nil {
		t.Fatal(err)
	}
	post := func(host, password string) *httptest.ResponseRecorder {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"password": password})
		req := httptest.NewRequest("POST", "/api/admin/recover", strings.NewReader(string(body)))
		req.RemoteAddr = "127.0.0.1:1234"
		req.Host = host
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	if rec := post("evil.example", "newpass1"); rec.Code != http.StatusForbidden {
		t.Fatalf("recover foreign host status=%d body=%s", rec.Code, rec.Body.String())
	}
	if _, _, ok := svc.GetSession("admin", adminToken); !ok {
		t.Fatal("foreign host recover should not invalidate admin session")
	}
	if _, _, err := svc.AdminLogin("张老师", "secret1", "127.0.0.1"); err != nil {
		t.Fatalf("old password should still work after foreign host recover: %v", err)
	}
	if rec := post("127.0.0.1:8080", "newpass1"); rec.Code != http.StatusOK {
		t.Fatalf("recover local host status=%d body=%s", rec.Code, rec.Body.String())
	}
	if _, _, err := svc.AdminLogin("张老师", "secret1", "127.0.0.1"); err == nil {
		t.Fatal("old password should fail after local host recover")
	}
	if _, _, err := svc.AdminLogin("张老师", "newpass1", "127.0.0.1"); err != nil {
		t.Fatalf("new password should work after local host recover: %v", err)
	}
}
