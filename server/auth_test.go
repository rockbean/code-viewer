package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func resetAuth(t *testing.T) {
	t.Helper()
	t.Cleanup(func() { _ = setupAuth("127.0.0.1:8765", "") })
}

func TestSetupRefusesLANWithoutToken(t *testing.T) {
	resetAuth(t)
	if err := setupAuth("172.18.100.85:9090", ""); err == nil {
		t.Fatal("a LAN address without a token must be refused")
	}
	if err := setupAuth("0.0.0.0:9090", ""); err == nil {
		t.Fatal("all interfaces without a token must be refused")
	}
	if err := setupAuth("127.0.0.1:8765", ""); err != nil {
		t.Fatalf("loopback without a token must be allowed: %v", err)
	}
}

func TestAllowedHostLoopback(t *testing.T) {
	resetAuth(t)
	_ = setupAuth("127.0.0.1:8765", "")
	if !allowedHost("localhost:8765") {
		t.Error("localhost should be allowed")
	}
	if allowedHost("evil.example:8765") {
		t.Error("a foreign host name must be refused")
	}
}

func TestAllowedHostLAN(t *testing.T) {
	resetAuth(t)
	if err := setupAuth("172.18.100.85:9090", "t"); err != nil {
		t.Fatal(err)
	}
	cases := map[string]bool{
		"172.18.100.85:9090": true,
		"127.0.0.1:9090":     true,
		"172.18.100.85:9091": false, // wrong port
		"evil.example:9090":  false,
	}
	for h, want := range cases {
		if got := allowedHost(h); got != want {
			t.Errorf("allowedHost(%q) = %v, want %v", h, got, want)
		}
	}
}

func TestAllowedHostAnyInterface(t *testing.T) {
	resetAuth(t)
	if err := setupAuth("0.0.0.0:9090", "t"); err != nil {
		t.Fatal(err)
	}
	if !allowedHost("172.18.100.85:9090") {
		t.Error("0.0.0.0 should accept any host on its port")
	}
	if allowedHost("172.18.100.85:9091") {
		t.Error("another port must be refused")
	}
}

func TestTokenGuard(t *testing.T) {
	resetAuth(t)
	if err := setupAuth("172.18.100.85:9090", "secret"); err != nil {
		t.Fatal(err)
	}
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	h := guard(ok)

	run := func(path, header, query string) int {
		t.Helper()
		target := "http://172.18.100.85:9090" + path
		if query != "" {
			target += "?token=" + query
		}
		req, err := http.NewRequest(http.MethodGet, target, nil)
		if err != nil {
			t.Fatal(err)
		}
		if header != "" {
			req.Header.Set("Authorization", "Bearer "+header)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}

	if got := run("/api/tree", "", ""); got != http.StatusUnauthorized {
		t.Errorf("no token: got %d, want 401", got)
	}
	if got := run("/api/tree", "wrong", ""); got != http.StatusUnauthorized {
		t.Errorf("wrong token: got %d, want 401", got)
	}
	if got := run("/api/tree", "secret", ""); got != http.StatusOK {
		t.Errorf("header token: got %d, want 200", got)
	}
	if got := run("/api/lsp", "", "secret"); got != http.StatusOK {
		t.Errorf("query token for WebSocket: got %d, want 200", got)
	}
	if got := run("/", "", ""); got != http.StatusOK {
		t.Errorf("page without token: got %d, want 200", got)
	}
}
