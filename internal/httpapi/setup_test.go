package httpapi

import (
	"net"
	"testing"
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
