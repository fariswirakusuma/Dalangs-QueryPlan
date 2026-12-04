package proxy

import (
	"bufio"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// slowProvider writes one frame, signals that it is running, then blocks until
// the proxy cancels the request (or the test gives up). The timeout keeps a
// failing assertion from hanging httptest.Server.Close.
func slowProvider(t *testing.T) (*httptest.Server, <-chan struct{}, <-chan struct{}) {
	t.Helper()
	started := make(chan struct{})
	cancelled := make(chan struct{})
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		flusher, _ := w.(http.Flusher)
		_, _ = io.WriteString(w, `data: {"choices":[{"delta":{"content":"first"}}]}`+"\n\n")
		if flusher != nil {
			flusher.Flush()
		}
		close(started)
		select {
		case <-r.Context().Done():
			close(cancelled)
		case <-time.After(5 * time.Second):
		}
	}))
	t.Cleanup(provider.Close)
	return provider, started, cancelled
}

// A heartbeat keeps an idle stream visibly alive and is not a token frame: the
// data frames and the [DONE] terminator still arrive intact.
func TestStreamSendsHeartbeatWhileIdle(t *testing.T) {
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		flusher, _ := w.(http.Flusher)
		_, _ = io.WriteString(w, `data: {"choices":[{"delta":{"content":"hi"}}]}`+"\n\n")
		if flusher != nil {
			flusher.Flush()
		}
		time.Sleep(120 * time.Millisecond) // more than one heartbeat interval
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
		if flusher != nil {
			flusher.Flush()
		}
	}))
	defer provider.Close()

	cfg := testConfig()
	cfg.UpstreamURL = provider.URL
	cfg.heartbeat = 20 * time.Millisecond
	base := serve(t, New(cfg))

	resp, payload := do(t, http.MethodPost, base+"/api/chat",
		`{"messages":[{"role":"user","content":"hi"}]}`, map[string]string{"Origin": testOrigin})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status: %d (%s)", resp.StatusCode, payload)
	}
	if !strings.Contains(payload, ": ping\n\n") {
		t.Fatalf("idle stream got no heartbeat: %q", payload)
	}
	if !strings.Contains(payload, `"hi"`) {
		t.Fatalf("token frames are missing: %q", payload)
	}
	// Heartbeats are comments, not tokens: token assertions see only data lines.
	var data []string
	for _, line := range strings.Split(strings.TrimSpace(payload), "\n") {
		if line != "" && line != ": ping" {
			data = append(data, line)
		}
	}
	if last := data[len(data)-1]; last != "data: [DONE]" {
		t.Fatalf("stream must still terminate with data: [DONE], got %q", last)
	}
}

// c.Context().Done() is the server-shutdown signal; it must reach the upstream
// request instead of leaving the provider streaming into a dead proxy.
func TestServerShutdownCancelsUpstreamRequest(t *testing.T) {
	provider, started, cancelled := slowProvider(t)

	cfg := testConfig()
	cfg.UpstreamURL = provider.URL
	app := New(cfg)
	base := serve(t, app)

	req, err := http.NewRequest(http.MethodPost, base+"/api/chat",
		strings.NewReader(`{"messages":[{"role":"user","content":"hi"}]}`))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	req.Header.Set("Origin", testOrigin)
	resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		t.Fatalf("stream: %v", err)
	}
	defer resp.Body.Close()

	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("the upstream request never started")
	}

	if err := app.Shutdown(); err != nil {
		t.Fatalf("shutdown: %v", err)
	}
	select {
	case <-cancelled:
	case <-time.After(2 * time.Second):
		t.Fatal("shutdown did not cancel the upstream request")
	}
}

// A browser that disconnects mid-stream is detected by the next write (a
// heartbeat on an otherwise idle stream), which cancels the upstream read.
func TestClosedBrowserSocketCancelsUpstreamRequest(t *testing.T) {
	provider, started, cancelled := slowProvider(t)

	cfg := testConfig()
	cfg.UpstreamURL = provider.URL
	cfg.heartbeat = 20 * time.Millisecond
	base := serve(t, New(cfg))

	req, err := http.NewRequest(http.MethodPost, base+"/api/chat",
		strings.NewReader(`{"messages":[{"role":"user","content":"hi"}]}`))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	req.Header.Set("Origin", testOrigin)
	resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		t.Fatalf("stream: %v", err)
	}

	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("the upstream request never started")
	}
	// Read the first frame so the proxy is mid-stream, then hang up.
	if _, err := bufio.NewReader(resp.Body).ReadString('\n'); err != nil {
		t.Fatalf("read first frame: %v", err)
	}
	_ = resp.Body.Close()

	select {
	case <-cancelled:
	case <-time.After(3 * time.Second):
		t.Fatal("a closed browser socket did not cancel the upstream request")
	}
}
