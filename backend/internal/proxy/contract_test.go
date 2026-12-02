package proxy

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
)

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
