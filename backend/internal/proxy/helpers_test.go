package proxy

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
)

const testOrigin = "http://localhost:3030"

func testConfig() Config {
	return Config{
		UpstreamURL:    "http://127.0.0.1:1/v1/chat/completions",
		UpstreamKey:    "server-side-key",
		UpstreamModel:  "test-model",
		AllowedOrigins: []string{testOrigin},
		MaxBodyBytes:   1 << 20,
		Port:           8080,
	}
}

// call runs one request through fiber's in-process test transport. It is the
// unit-level path: no socket, no OS scheduler, no port to leak.

func call(t *testing.T, app *fiber.App, method, target, body string, headers map[string]string) (*http.Response, string) {
	t.Helper()
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("%s %s: %v", method, target, err)
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return resp, string(payload)
}

// serve exposes the same app on a real socket. Only the streaming test needs
// this: app.Test assembles the whole body, which would not prove that SSE frames
// reach the client one chunk at a time.

func serve(t *testing.T, app *fiber.App) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	go func() { _ = app.Listener(ln) }()
	t.Cleanup(func() { _ = app.Shutdown() })
	return "http://" + ln.Addr().String()
}

func do(t *testing.T, method, url, body string, headers map[string]string) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return resp, string(payload)
}

// --- config ---------------------------------------------------------------

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func okStream() *http.Response {
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
		Body:       io.NopCloser(strings.NewReader("data: [DONE]\n\n")),
	}
}

func freeTierConfig(t *testing.T, transport http.RoundTripper) Config {
	t.Helper()
	cfg := testConfig()
	cfg.UpstreamURL = "https://openrouter.ai/api/v1/chat/completions"
	cfg.FreeOnly = true
	cfg.Client = &http.Client{Transport: transport}
	return cfg
}
