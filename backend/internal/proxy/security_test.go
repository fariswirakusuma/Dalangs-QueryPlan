package proxy

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestAllowedOriginGetsCORSHeaders(t *testing.T) {
	app := New(testConfig())
	resp, _ := call(t, app, http.MethodGet, "/healthz", "", map[string]string{"Origin": testOrigin})
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != testOrigin {
		t.Fatalf("allow-origin: %q", got)
	}
	if !strings.Contains(strings.ToLower(resp.Header.Get("Vary")), "origin") {
		t.Fatalf("Vary must include Origin, got %q", resp.Header.Get("Vary"))
	}
}

func TestForeignOriginFailsClosed(t *testing.T) {
	calls := atomic.Int32{}
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: nope\n\n")
	}))
	defer provider.Close()

	cfg := testConfig()
	cfg.UpstreamURL = provider.URL
	app := New(cfg)

	resp, body := call(t, app, http.MethodPost, "/api/chat",
		`{"messages":[{"role":"user","content":"hi"}]}`,
		map[string]string{"Origin": "https://evil.example"})

	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("foreign origin must be refused, got %d: %s", resp.StatusCode, body)
	}
	if !strings.Contains(body, "origin_not_allowed") {
		t.Fatalf("body: %s", body)
	}
	if resp.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("a refused origin must not receive an allow-origin header")
	}
	if calls.Load() != 0 {
		t.Fatal("the proxy reached the upstream for a refused origin")
	}
}

func TestPreflightFromForeignOriginFailsClosed(t *testing.T) {
	app := New(testConfig())
	resp, body := call(t, app, http.MethodOptions, "/api/chat", "",
		map[string]string{"Origin": "https://evil.example", "Access-Control-Request-Method": "POST"})
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status: %d (%s)", resp.StatusCode, body)
	}
}

func TestPreflightFromAllowedOriginSucceeds(t *testing.T) {
	app := New(testConfig())
	resp, _ := call(t, app, http.MethodOptions, "/api/chat", "",
		map[string]string{"Origin": testOrigin, "Access-Control-Request-Method": "POST"})
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("status: %d", resp.StatusCode)
	}
	if got := resp.Header.Get("Access-Control-Allow-Methods"); !strings.Contains(got, "POST") {
		t.Fatalf("allow-methods: %q", got)
	}
}

// --- /api/chat ------------------------------------------------------------
