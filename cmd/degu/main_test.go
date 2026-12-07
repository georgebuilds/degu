package main

import (
	"net/http"
	"testing"
	"time"
)

func TestNewHTTPServerTimeoutsAllowLargeUploads(t *testing.T) {
	srv := newHTTPServer(http.NewServeMux())
	if srv.ReadHeaderTimeout != 15*time.Second {
		t.Errorf("ReadHeaderTimeout: got %v, want 15s", srv.ReadHeaderTimeout)
	}
	if srv.ReadTimeout != 0 {
		t.Errorf("ReadTimeout: got %v, want 0 (must not abort large /api/save/ uploads)", srv.ReadTimeout)
	}
	if srv.WriteTimeout != 5*time.Minute {
		t.Errorf("WriteTimeout: got %v, want 5m", srv.WriteTimeout)
	}
	if srv.IdleTimeout != 120*time.Second {
		t.Errorf("IdleTimeout: got %v, want 120s", srv.IdleTimeout)
	}
}

func TestListenSupportsIPv6Loopback(t *testing.T) {
	l, addr, err := listen("::1", 0)
	if err != nil {
		// Some IPv4-only CI/container environments lack IPv6 loopback.
		t.Skipf("IPv6 loopback unavailable: %v", err)
	}
	defer l.Close()
	if addr != "[::1]:0" {
		t.Errorf("listen(::1, 0) addr = %q, want [::1]:0", addr)
	}
}
