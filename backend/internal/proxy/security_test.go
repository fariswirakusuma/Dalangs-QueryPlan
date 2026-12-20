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
	if strings.Contains(resp.Header.Get("Access-Control-Allow-Origin"), "*") {
		t.Fatal("the allowlist must never become a wildcard")
	}
	if !strings.Contains(strings.ToLower(resp.Header.Get("Vary")), "origin") {
		t.Fatalf("Vary must include Origin, got %q", resp.Header.Get("Vary"))
	}
	if !strings.Contains(resp.Header.Get("Access-Control-Expose-Headers"), "X-Request-Id") {
		t.Fatalf("the browser must be able to read the request id, got %q", resp.Header.Get("Access-Control-Expose-Headers"))
	}
}

// Every response, including a refusal, carries the static headers and a
// correlation id the browser can quote.
func TestSecurityHeadersAndRequestID(t *testing.T) {
	app := New(testConfig())
	for name, headers := range map[string]map[string]string{
		"allowed": {"Origin": testOrigin},
		"refused": {"Origin": "https://evil.example"},
	} {
		resp, _ := call(t, app, http.MethodGet, "/healthz", "", headers)
		for header, want := range map[string]string{
			"X-Content-Type-Options": "nosniff",
			"X-Frame-Options":        "DENY",
			"Referrer-Policy":        "no-referrer",
		} {
			if got := resp.Header.Get(header); got != want {
				t.Errorf("%s: %s = %q, want %q", name, header, got, want)
			}
		}
		if got := resp.Header.Get("Content-Security-Policy"); !strings.Contains(got, "frame-ancestors 'none'") {
			t.Errorf("%s: CSP = %q", name, got)
		}
		if id := resp.Header.Get("X-Request-Id"); len(id) != 32 {
			t.Errorf("%s: request id %q is not a generated token", name, id)
		}
	}
}

// A request id supplied by the caller is accepted by the strict header guard
// and echoed; it is validated as a short token, so it cannot smuggle anything.
func TestCallerRequestIDIsAcceptedAndEchoed(t *testing.T) {
	resp, body := call(t, New(testConfig()), http.MethodPost, "/api/chat",
		`{"messages":[{"role":"user","content":"hi"}]}`,
		map[string]string{"Origin": testOrigin, "X-Request-Id": "trace-1234"})
	if resp.StatusCode == http.StatusBadRequest && strings.Contains(body, "invalid_headers") {
		t.Fatalf("X-Request-Id was rejected by the header guard: %s", body)
	}
	if got := resp.Header.Get("X-Request-Id"); got != "trace-1234" {
		t.Fatalf("request id: %q", got)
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

// CORS constrains browsers only, so a non-browser client that sends no Origin
// would otherwise spend the publisher's upstream key. Every mutating method must
// present an allowlisted Origin; only the safe methods a probe uses stay open.
func TestMissingOriginFailsClosedOnMutatingRoutes(t *testing.T) {
	calls := atomic.Int32{}
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
	}))
	defer provider.Close()

	cfg := testConfig()
	cfg.UpstreamURL = provider.URL
	app := New(cfg)

	for name, tc := range map[string]struct{ method, target, body string }{
		"chat":      {http.MethodPost, "/api/chat", `{"messages":[{"role":"user","content":"hi"}]}`},
		"mcp":       {http.MethodPost, "/api/mcp", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`},
		"preflight": {http.MethodOptions, "/api/chat", ""},
	} {
		resp, body := call(t, app, tc.method, tc.target, tc.body, nil)
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("%s: want 403, got %d (%s)", name, resp.StatusCode, body)
		}
		if !strings.Contains(body, "origin_required") {
			t.Errorf("%s: body: %s", name, body)
		}
		if resp.Header.Get("Access-Control-Allow-Origin") != "" {
			t.Errorf("%s: a no-Origin refusal must not receive an allow-origin header", name)
		}
	}
	if calls.Load() != 0 {
		t.Fatalf("a request without an Origin reached the upstream %d times", calls.Load())
	}

	// The distroless readiness probe and the compose healthcheck are GETs.
	if resp, body := call(t, app, http.MethodGet, "/healthz", "", nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /healthz without Origin: %d (%s)", resp.StatusCode, body)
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

// CloudFront OAC signs POST requests to the AWS_IAM Function URL and requires
// the viewer to send the body SHA-256 hash in x-amz-content-sha256. The header
// guard must accept it or every edge chat request dies as invalid_headers.
func TestCloudFrontContentSha256HeaderIsAccepted(t *testing.T) {
	resp, body := call(t, New(testConfig()), http.MethodPost, "/api/chat",
		`{"messages":[{"role":"user","content":"hi"}]}`,
		map[string]string{
			"Origin":               testOrigin,
			"X-Amz-Content-Sha256": strings.Repeat("a", 64),
		})
	if resp.StatusCode == http.StatusBadRequest && strings.Contains(body, "invalid_headers") {
		t.Fatalf("x-amz-content-sha256 was rejected by the header guard: %s", body)
	}
}

// A preflight asking for the OAC body-hash header must be allowed, or the
// browser never sends the real POST through CloudFront.
func TestPreflightAllowsContentSha256Header(t *testing.T) {
	resp, _ := call(t, New(testConfig()), http.MethodOptions, "/api/chat", "",
		map[string]string{
			"Origin":                         testOrigin,
			"Access-Control-Request-Method":  "POST",
			"Access-Control-Request-Headers": "content-type,x-amz-content-sha256",
		})
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("preflight status %d", resp.StatusCode)
	}
	allow := strings.ToLower(resp.Header.Get("Access-Control-Allow-Headers"))
	if !strings.Contains(allow, "x-amz-content-sha256") {
		t.Fatalf("allow-headers %q is missing x-amz-content-sha256", allow)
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
