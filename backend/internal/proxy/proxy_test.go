package proxy

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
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

func TestFromEnvDefaultsAreUsable(t *testing.T) {
	t.Setenv("UPSTREAM_URL", "")
	t.Setenv("UPSTREAM_KEY", "")
	t.Setenv("UPSTREAM_MODEL", "")
	t.Setenv("ALLOWED_ORIGINS", "")
	t.Setenv("MAX_BODY_BYTES", "")
	t.Setenv("RATE_LIMIT_RPM", "")
	t.Setenv("PORT", "")

	cfg, err := FromEnv()
	if err != nil {
		t.Fatalf("defaults must be usable: %v", err)
	}
	// One explicit dev origin, no wildcard, and no credential by default.
	// Both loopback spellings are allowed so the proxy works whether the visitor
	// opened localhost:3030 or 127.0.0.1:3030.
	if len(cfg.AllowedOrigins) != 2 || cfg.AllowedOrigins[0] != testOrigin || cfg.UpstreamKey != "" {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
}

func TestFromEnvFailsFast(t *testing.T) {
	cases := map[string]map[string]string{
		"wildcard origin":   {"ALLOWED_ORIGINS": "*"},
		"nested wildcard":   {"ALLOWED_ORIGINS": "https://*.example.com"},
		"origin with path":  {"ALLOWED_ORIGINS": "https://example.com/app"},
		"origin no scheme":  {"ALLOWED_ORIGINS": "example.com"},
		"empty allowlist":   {"ALLOWED_ORIGINS": " , "},
		"bad upstream url":  {"UPSTREAM_URL": "not-a-url"},
		"zero body limit":   {"MAX_BODY_BYTES": "0"},
		"negative rpm":      {"RATE_LIMIT_RPM": "-1"},
		"port out of range": {"PORT": "70000"},
	}
	for name, env := range cases {
		t.Run(name, func(t *testing.T) {
			for key, value := range env {
				t.Setenv(key, value)
			}
			if _, err := FromEnv(); err == nil {
				t.Fatalf("%s: want a boot error", name)
			}
		})
	}
}

// A blank env var means "use the default", so the model guard is exercised on
// the struct directly: New() must still refuse an empty model.
func TestConfigValidateRejectsEmptyModel(t *testing.T) {
	cfg := testConfig()
	cfg.UpstreamModel = " "
	if err := cfg.validate(); err == nil {
		t.Fatal("want a validation error for an empty model")
	}
}

func TestParseOriginsNormalisesEntries(t *testing.T) {
	origins, err := ParseOrigins(" HTTP://localhost:3030 , https://example.com ")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(origins) != 2 || origins[0] != "http://localhost:3030" || origins[1] != "https://example.com" {
		t.Fatalf("origins: %v", origins)
	}
}

// --- contract -------------------------------------------------------------

func TestHealthzMatchesContract(t *testing.T) {
	cfg := testConfig()
	cfg.UpstreamKey = ""
	app := New(cfg)

	resp, body := call(t, app, http.MethodGet, "/healthz", "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status: %d", resp.StatusCode)
	}
	if got := resp.Header.Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
		t.Fatalf("content type: %q", got)
	}
	var out struct {
		Status   string `json:"status"`
		Upstream string `json:"upstream"`
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatalf("body: %v (%s)", err, body)
	}
	// openapi.yaml pins status=ok and upstream in {configured, unset}.
	if out.Status != "ok" || (out.Upstream != "configured" && out.Upstream != "unset") {
		t.Fatalf("body does not match the contract: %s", body)
	}
}

func TestRoutesMatchOpenAPI(t *testing.T) {
	doc, err := os.ReadFile(filepath.Join("..", "..", "..", "contracts", "openapi.yaml"))
	if err != nil {
		t.Fatalf("read contract: %v", err)
	}
	declared := map[string]bool{}
	pathLine := regexp.MustCompile(`^ {2}(/[A-Za-z0-9_./{}-]*):\s*$`)
	methodLine := regexp.MustCompile(`^ {4}(get|post|put|patch|delete):\s*$`)
	current := ""
	for _, line := range strings.Split(string(doc), "\n") {
		if m := pathLine.FindStringSubmatch(line); m != nil {
			current = m[1]
			continue
		}
		if m := methodLine.FindStringSubmatch(line); m != nil && current != "" {
			declared[strings.ToUpper(m[1])+" "+current] = true
		}
	}

	registered := map[string]bool{}
	for _, route := range New(testConfig()).GetRoutes() {
		// Fiber reports `app.Use(...)` middleware as method routes on "/".
		if route.Path == "/" || route.Method == "HEAD" || route.Method == "OPTIONS" {
			continue
		}
		if route.Method == fiber.MethodGet || route.Method == fiber.MethodPost {
			registered[route.Method+" "+route.Path] = true
		}
	}

	for route := range registered {
		if !declared[route] {
			t.Errorf("route %s is served but not declared in contracts/openapi.yaml", route)
		}
	}
	for route := range declared {
		if !registered[route] {
			t.Errorf("contract declares %s but the proxy does not serve it", route)
		}
	}
	if len(registered) == 0 {
		t.Fatal("no routes registered")
	}
}

// --- origin allowlist -----------------------------------------------------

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

func TestChatStreamsSSEToDone(t *testing.T) {
	type captured struct {
		auth     string
		ctype    string
		model    string
		stream   bool
		hasTools bool
	}
	got := make(chan captured, 1)

	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model    string            `json:"model"`
			Stream   bool              `json:"stream"`
			Messages []message         `json:"messages"`
			Tools    []json.RawMessage `json:"tools"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		got <- captured{
			auth:     r.Header.Get("Authorization"),
			ctype:    r.Header.Get("Content-Type"),
			model:    body.Model,
			stream:   body.Stream,
			hasTools: len(body.Tools) == 1,
		}

		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		flusher, _ := w.(http.Flusher)
		for _, frame := range []string{
			`data: {"choices":[{"delta":{"content":"hello"}}]}`,
			`data: {"choices":[{"delta":{"content":" world"}}]}`,
			"data: [DONE]",
		} {
			_, _ = io.WriteString(w, frame+"\n\n")
			if flusher != nil {
				flusher.Flush()
			}
		}
	}))
	defer provider.Close()

	cfg := testConfig()
	cfg.UpstreamURL = provider.URL
	base := serve(t, New(cfg))

	body := `{"messages":[{"role":"user","content":"hi"}],"tools":[{"type":"function","function":{"name":"run_cost_model"}}]}`
	resp, payload := do(t, http.MethodPost, base+"/api/chat", body, map[string]string{
		"Origin":        testOrigin,
		"Authorization": "Bearer visitor-byok-key", // must never be forwarded
	})

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status: %d (%s)", resp.StatusCode, payload)
	}
	if got := resp.Header.Get("Content-Type"); !strings.HasPrefix(got, "text/event-stream") {
		t.Fatalf("content type: %q", got)
	}
	if !strings.HasSuffix(strings.TrimSpace(payload), "data: [DONE]") {
		t.Fatalf("stream must terminate with data: [DONE], got %q", payload)
	}
	if !strings.Contains(payload, `"hello"`) {
		t.Fatalf("delta frames are missing: %q", payload)
	}

	seen := <-got
	if seen.auth != "Bearer server-side-key" {
		t.Fatalf("upstream must only see the server key, got %q", seen.auth)
	}
	if seen.model != "test-model" || !seen.stream || !seen.hasTools {
		t.Fatalf("forwarded payload wrong: %+v", seen)
	}
}

func TestMissingCredentialFailsClosedBeforeUpstream(t *testing.T) {
	calls := atomic.Int32{}
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
	}))
	defer provider.Close()

	cfg := testConfig()
	cfg.UpstreamKey = ""
	cfg.UpstreamURL = provider.URL
	app := New(cfg)

	resp, body := call(t, app, http.MethodPost, "/api/chat",
		`{"messages":[{"role":"user","content":"hi"}]}`, map[string]string{"Origin": testOrigin})
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("status: %d (%s)", resp.StatusCode, body)
	}
	if !strings.Contains(body, "no_inference_credential") {
		t.Fatalf("body: %s", body)
	}
	if calls.Load() != 0 {
		t.Fatal("the proxy reached the upstream without a credential")
	}
}

func TestUpstreamUnreachableIsReported(t *testing.T) {
	dead := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	cfg := testConfig()
	cfg.UpstreamURL = dead.URL + "/v1/chat/completions"
	dead.Close()
	app := New(cfg)

	resp, body := call(t, app, http.MethodPost, "/api/chat",
		`{"messages":[{"role":"user","content":"hi"}]}`, map[string]string{"Origin": testOrigin})
	if resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("status: %d (%s)", resp.StatusCode, body)
	}
	if !strings.Contains(body, "upstream_unreachable") {
		t.Fatalf("body: %s", body)
	}
}

func TestInvalidBodiesAreRejected(t *testing.T) {
	app := New(testConfig())
	cases := map[string]string{
		"not json":          `nope`,
		"no messages":       `{"messages":[]}`,
		"bad role":          `{"messages":[{"role":"root","content":"x"}]}`,
		"empty content":     `{"messages":[{"role":"user","content":""}]}`,
		"unknown field":     `{"messages":[{"role":"user","content":"x"}],"model":"gpt"}`,
		"temperature":       `{"messages":[{"role":"user","content":"x"}],"temperature":9}`,
		"too many messages": `{"messages":[` + strings.Repeat(`{"role":"user","content":"x"},`, 65) + `{"role":"user","content":"x"}]}`,
		"tool without id":   `{"messages":[{"role":"tool","content":"{}"}]}`,
	}
	for name, body := range cases {
		resp, payload := call(t, app, http.MethodPost, "/api/chat", body, map[string]string{"Origin": testOrigin})
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: want 400, got %d (%s)", name, resp.StatusCode, payload)
		}
	}
}

// The healthcheck flag gates `docker compose up --wait`, so both outcomes are
// pinned: healthy reports nil, an unhealthy probe reports an error.
func TestProbeURL(t *testing.T) {
	healthy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"status":"ok","upstream":"unset"}`)
	}))
	defer healthy.Close()
	if err := ProbeURL(healthy.URL + "/healthz"); err != nil {
		t.Fatalf("healthy probe: %v", err)
	}

	broken := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer broken.Close()
	if err := ProbeURL(broken.URL + "/healthz"); err == nil {
		t.Fatal("want an error for a non-200 healthz")
	}

	if err := ProbeURL("http://127.0.0.1:1/healthz"); err == nil {
		t.Fatal("want an error when nothing is listening")
	}
}

func TestRateLimitReturns429(t *testing.T) {
	cfg := testConfig()
	cfg.RateLimitRPM = 1
	app := New(cfg)

	first, _ := call(t, app, http.MethodGet, "/healthz", "", nil)
	if first.StatusCode != http.StatusOK {
		t.Fatalf("first request: %d", first.StatusCode)
	}
	second, body := call(t, app, http.MethodGet, "/healthz", "", nil)
	if second.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("second request: %d (%s)", second.StatusCode, body)
	}
}
