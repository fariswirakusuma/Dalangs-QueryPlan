package lambdahost

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aws/aws-lambda-go/events"

	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/proxy"
)

const (
	testOrigin      = "http://localhost:3030"
	testProxySecret = "0123456789abcdef0123456789abcdef"
)

func shimConfig(upstreamURL string) proxy.Config {
	return proxy.Config{
		UpstreamURL:    upstreamURL,
		UpstreamKey:    "server-side-key",
		UpstreamModel:  "test-model",
		AllowedOrigins: []string{testOrigin},
		MaxBodyBytes:   1 << 20,
		Port:           8080,
		ProxySecret:    testProxySecret,
	}
}

func withSecret(headers map[string]string) map[string]string {
	out := make(map[string]string, len(headers)+1)
	for key, value := range headers {
		out[key] = value
	}
	out["x-proxy-secret"] = testProxySecret
	return out
}

func newTestShim(t *testing.T, upstreamURL string) *host {
	t.Helper()
	return testShim(t, shimConfig(upstreamURL))
}

func testShim(t *testing.T, cfg proxy.Config) *host {
	t.Helper()
	s, err := New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() { _ = s.shutdown() })
	return s
}

func urlEvent(method, path string, headers map[string]string, body string) *events.LambdaFunctionURLRequest {
	return &events.LambdaFunctionURLRequest{
		Version: "2.0",
		RawPath: path,
		Headers: headers,
		Body:    body,
		RequestContext: events.LambdaFunctionURLRequestContext{
			HTTP: events.LambdaFunctionURLRequestContextHTTPDescription{
				Method: method, Path: path, SourceIP: "203.0.113.7",
			},
		},
	}
}

// readResponse splits the payload Lambda reads: the JSON prelude (status and
// headers) followed by eight zero bytes, then the body.
func readResponse(t *testing.T, resp *events.LambdaFunctionURLStreamingResponse) (int, map[string]string, string) {
	t.Helper()
	raw, err := io.ReadAll(resp)
	if err != nil {
		t.Fatalf("read response: %v", err)
	}
	end := bytes.IndexByte(raw, 0)
	if end < 0 {
		t.Fatalf("no prelude separator in %q", raw)
	}
	var prelude struct {
		StatusCode int               `json:"statusCode"`
		Headers    map[string]string `json:"headers"`
	}
	if err := json.Unmarshal(raw[:end], &prelude); err != nil {
		t.Fatalf("prelude: %v", err)
	}
	return prelude.StatusCode, prelude.Headers, string(raw[end+8:])
}

func TestHealthz(t *testing.T) {
	s := newTestShim(t, "http://127.0.0.1:1/v1/chat/completions")
	resp, err := s.Handle(context.Background(), urlEvent(http.MethodGet, "/healthz", nil, ""))
	if err != nil {
		t.Fatalf("handle: %v", err)
	}
	status, _, body := readResponse(t, resp)
	if status != http.StatusOK || !strings.Contains(body, `"status":"ok"`) {
		t.Fatalf("status %d body %q", status, body)
	}
}

// The platform adds headers the proxy's strict header guard does not know
// (x-amzn-trace-id, x-forwarded-for, cookie). The shim must drop them, or every
// real request through the Function URL would answer 400 invalid_headers.
func TestPlatformHeadersAreDropped(t *testing.T) {
	s := newTestShim(t, "http://127.0.0.1:1/v1/chat/completions")
	resp, err := s.Handle(context.Background(), urlEvent(http.MethodGet, "/healthz", map[string]string{
		"x-amzn-trace-id":   "Root=1-abc",
		"x-forwarded-for":   "203.0.113.7",
		"x-forwarded-proto": "https",
		"cookie":            "session=1",
		"sec-fetch-mode":    "cors",
	}, ""))
	if err != nil {
		t.Fatalf("handle: %v", err)
	}
	if status, _, body := readResponse(t, resp); status != http.StatusOK {
		t.Fatalf("status %d body %q", status, body)
	}
}

// The proxy's /api/mcp is fixture-backed and must reach the browser through the
// Function URL too: a missing entry here would 404 a route the proxy serves.
func TestMCPReachesFixtureThroughShim(t *testing.T) {
	s := newTestShim(t, "http://127.0.0.1:1/v1/chat/completions")
	resp, err := s.Handle(context.Background(), urlEvent(http.MethodPost, "/api/mcp", withSecret(map[string]string{
		"origin":       testOrigin,
		"content-type": "application/json",
	}), `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"introspect_catalog"}}`))
	if err != nil {
		t.Fatalf("handle: %v", err)
	}
	status, headers, body := readResponse(t, resp)
	if status != http.StatusOK {
		t.Fatalf("status %d body %q", status, body)
	}
	if headers["Access-Control-Allow-Origin"] != testOrigin {
		t.Fatalf("allow-origin %q", headers["Access-Control-Allow-Origin"])
	}
	if !strings.Contains(body, "oltp_pg") {
		t.Fatalf("catalog was not served: %q", body)
	}

	// The shim still allowlists the method as well as the path.
	resp, err = s.Handle(context.Background(), urlEvent(http.MethodGet, "/api/mcp", withSecret(map[string]string{"origin": testOrigin}), ""))
	if err != nil {
		t.Fatalf("handle: %v", err)
	}
	if status, _, _ := readResponse(t, resp); status != http.StatusMethodNotAllowed {
		t.Fatalf("GET status %d, want 405", status)
	}
}

// The shim rebuilds headers through proxy.InboundHeaders. If "origin" ever left
// that allowlist, every browser POST would answer 403 origin_required.
func TestOriginHeaderIsForwardedToTheProxy(t *testing.T) {
	headers := proxy.InboundHeaders(map[string]string{
		"Origin":          testOrigin,
		"x-amzn-trace-id": "Root=1-abc",
	})
	if got := headers.Get("Origin"); got != testOrigin {
		t.Fatalf("shim dropped Origin: %q", got)
	}

	s := newTestShim(t, "http://127.0.0.1:1/v1/chat/completions")
	resp, err := s.Handle(context.Background(), urlEvent(http.MethodPost, "/api/mcp", withSecret(map[string]string{
		"origin":       testOrigin,
		"content-type": "application/json",
	}), `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	if err != nil {
		t.Fatalf("handle: %v", err)
	}
	if status, _, body := readResponse(t, resp); status != http.StatusOK {
		t.Fatalf("POST with Origin through the shim: %d (%s)", status, body)
	}

	// And the shim never invents one: the guard still fails closed without it.
	resp, err = s.Handle(context.Background(), urlEvent(http.MethodPost, "/api/mcp", withSecret(map[string]string{
		"content-type": "application/json",
	}), `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	if err != nil {
		t.Fatalf("handle: %v", err)
	}
	if status, _, body := readResponse(t, resp); status != http.StatusForbidden || !strings.Contains(body, "origin_required") {
		t.Fatalf("POST without Origin through the shim: %d (%s)", status, body)
	}
}

func TestPreflightFromAllowedOrigin(t *testing.T) {
	s := newTestShim(t, "http://127.0.0.1:1/v1/chat/completions")
	resp, err := s.Handle(context.Background(), urlEvent(http.MethodOptions, "/api/chat", map[string]string{
		"origin":                         testOrigin,
		"access-control-request-method":  "POST",
		"access-control-request-headers": "content-type",
	}, ""))
	if err != nil {
		t.Fatalf("handle: %v", err)
	}
	status, headers, _ := readResponse(t, resp)
	if status != http.StatusNoContent {
		t.Fatalf("status %d, want 204", status)
	}
	if got := headers["Access-Control-Allow-Origin"]; got != testOrigin {
		t.Fatalf("allow-origin %q, want %q", got, testOrigin)
	}
}

func TestForeignOriginFailsClosed(t *testing.T) {
	s := newTestShim(t, "http://127.0.0.1:1/v1/chat/completions")
	resp, err := s.Handle(context.Background(), urlEvent(http.MethodGet, "/healthz", map[string]string{
		"origin": "https://example.invalid",
	}, ""))
	if err != nil {
		t.Fatalf("handle: %v", err)
	}
	status, headers, _ := readResponse(t, resp)
	if status != http.StatusForbidden {
		t.Fatalf("status %d, want 403", status)
	}
	if got := headers["Access-Control-Allow-Origin"]; got != "" {
		t.Fatalf("foreign origin got allow-origin %q", got)
	}
}

// The whole point of the loopback shim is that an SSE frame leaves the function
// while the provider is still generating. A buffering adapter would fail here.
func TestChatStreamsFramesBeforeUpstreamFinishes(t *testing.T) {
	var once sync.Once
	releaseCh := make(chan struct{})
	release := func() { once.Do(func() { close(releaseCh) }) }
	t.Cleanup(release)

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		flusher := w.(http.Flusher)
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"hi\"}}]}\n\n")
		flusher.Flush()
		<-releaseCh
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
		flusher.Flush()
	}))
	t.Cleanup(upstream.Close)

	s := newTestShim(t, upstream.URL)
	resp, err := s.Handle(context.Background(), urlEvent(http.MethodPost, "/api/chat", withSecret(map[string]string{
		"origin":       testOrigin,
		"content-type": "application/json",
	}), `{"messages":[{"role":"user","content":"plan this"}]}`))
	if err != nil {
		t.Fatalf("handle: %v", err)
	}

	buf := make([]byte, 4096)
	if n, err := resp.Read(buf); err != nil || bytes.IndexByte(buf[:n], 0) < 0 {
		t.Fatalf("prelude read: n=%d err=%v", n, err)
	}

	type frame struct {
		n    int
		err  error
		text string
	}
	first := make(chan frame, 1)
	go func() {
		n, err := resp.Read(buf)
		first <- frame{n, err, string(buf[:n])}
	}()
	select {
	case got := <-first:
		if got.err != nil || !strings.Contains(got.text, `"content":"hi"`) {
			t.Fatalf("first frame: %q err=%v", got.text, got.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("first SSE frame was buffered until the upstream finished")
	}

	release()
	rest, err := io.ReadAll(resp)
	if err != nil {
		t.Fatalf("read rest: %v", err)
	}
	if !strings.Contains(string(rest), "data: [DONE]") {
		t.Fatalf("stream did not reach [DONE]: %q", rest)
	}
}

// A warm container serves every visitor, so the rate limiter must key on the
// Function URL source IP, not on the loopback peer. A spoofed x-forwarded-for
// header must lose to the event's sourceIp.
// A Lambda deployment must never boot with the secret gate disabled.
func TestLambdaRejectsEmptyProxySecret(t *testing.T) {
	cfg := shimConfig("http://127.0.0.1:1/v1/chat/completions")
	cfg.ProxySecret = ""
	s, err := New(cfg)
	if err == nil {
		if s != nil {
			_ = s.shutdown()
		}
		t.Fatal("New accepted an empty PROXY_SECRET; Lambda must fail closed")
	}
	if !strings.Contains(err.Error(), "PROXY_SECRET") {
		t.Fatalf("error %q does not name PROXY_SECRET", err)
	}
}

// The public Function URL must reject a request without the server-side proxy's
// shared secret before decoding or parsing the body. Malformed JSON proves the
// rejection happens ahead of body handling.
func TestProxySecretRejectsBeforeBodyParsing(t *testing.T) {
	cfg := shimConfig("http://127.0.0.1:1/v1/chat/completions")
	cfg.ProxySecret = "0123456789abcdef0123456789abcdef"
	s := testShim(t, cfg)

	for name, headers := range map[string]map[string]string{
		"missing": {"origin": testOrigin, "content-type": "application/json"},
		"wrong":   {"origin": testOrigin, "content-type": "application/json", "x-proxy-secret": "wrong-secret-value-000000000000"},
		"empty":   {"origin": testOrigin, "content-type": "application/json", "x-proxy-secret": ""},
		"on mcp":  {"origin": testOrigin, "content-type": "application/json"},
	} {
		path := "/api/chat"
		if name == "on mcp" {
			path = "/api/mcp"
		}
		resp, err := s.Handle(context.Background(), urlEvent(http.MethodPost, path, headers, `{not json`))
		if err != nil {
			t.Fatalf("%s: handle: %v", name, err)
		}
		status, _, body := readResponse(t, resp)
		if status != http.StatusUnauthorized || !strings.Contains(body, `"error":"unauthorized"`) {
			t.Fatalf("%s: status %d body %q, want 401 unauthorized", name, status, body)
		}
	}
}

func TestProxySecretAcceptsOnlyTheExactSecret(t *testing.T) {
	cfg := shimConfig("http://127.0.0.1:1/v1/chat/completions")
	cfg.ProxySecret = "0123456789abcdef0123456789abcdef"
	s := testShim(t, cfg)

	// A valid secret passes the gate and reaches body validation; a non-secret
	// header would be rejected earlier as unexpected, so invalid_body proves the
	// platform header was stripped by InboundHeaders.
	for _, key := range []string{"x-proxy-secret", "X-Proxy-Secret"} {
		resp, err := s.Handle(context.Background(), urlEvent(http.MethodPost, "/api/chat", map[string]string{
			"origin":       testOrigin,
			"content-type": "application/json",
			key:            cfg.ProxySecret,
		}, `{not json`))
		if err != nil {
			t.Fatalf("handle: %v", err)
		}
		if status, _, body := readResponse(t, resp); status != http.StatusBadRequest || !strings.Contains(body, `"error":"invalid_body"`) {
			t.Fatalf("%s: status %d body %q, want 400 invalid_body", key, status, body)
		}
	}
}

func TestProxySecretLeavesHealthzProbeOpen(t *testing.T) {
	cfg := shimConfig("http://127.0.0.1:1/v1/chat/completions")
	cfg.ProxySecret = "0123456789abcdef0123456789abcdef"
	s := testShim(t, cfg)

	resp, err := s.Handle(context.Background(), urlEvent(http.MethodGet, "/healthz", nil, ""))
	if err != nil {
		t.Fatalf("handle: %v", err)
	}
	if status, _, body := readResponse(t, resp); status != http.StatusOK {
		t.Fatalf("status %d body %q, want 200", status, body)
	}
}

func TestRateLimitKeysOnForwardedSourceIP(t *testing.T) {
	cfg := shimConfig("http://127.0.0.1:1/v1/chat/completions")
	cfg.RateLimitRPM = 1
	s := testShim(t, cfg)

	hit := func(sourceIP string) int {
		event := urlEvent(http.MethodGet, "/healthz", map[string]string{"x-forwarded-for": "198.51.100.9"}, "")
		event.RequestContext.HTTP.SourceIP = sourceIP
		resp, err := s.Handle(context.Background(), event)
		if err != nil {
			t.Fatalf("handle: %v", err)
		}
		status, _, _ := readResponse(t, resp)
		return status
	}

	if got := hit("203.0.113.7"); got != http.StatusOK {
		t.Fatalf("first call from visitor A: %d, want 200", got)
	}
	if got := hit("203.0.113.7"); got != http.StatusTooManyRequests {
		t.Fatalf("second call from visitor A: %d, want 429", got)
	}
	if got := hit("203.0.113.8"); got != http.StatusOK {
		t.Fatalf("first call from visitor B: %d, want 200 (spoofed header must be ignored)", got)
	}
}
