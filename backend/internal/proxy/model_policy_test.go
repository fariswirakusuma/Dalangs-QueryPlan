package proxy

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// An id outside model_policy is refused with a deterministic 400 before any
// upstream request exists, and the refusal does not echo the id.
func TestModelPolicyFailsClosedBeforeUpstream(t *testing.T) {
	calls := atomic.Int32{}
	cfg := testConfig()
	cfg.AllowedModels = []string{"test-model"}
	cfg.Client = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		calls.Add(1)
		return okStream(), nil
	})}

	resp, body := call(t, New(cfg), http.MethodPost, "/api/chat",
		`{"model":"not-in-policy","messages":[{"role":"user","content":"hi"}]}`,
		map[string]string{"Origin": testOrigin})

	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("want 400, got %d (%s)", resp.StatusCode, body)
	}
	if !strings.Contains(body, "model_not_allowed") {
		t.Fatalf("body: %s", body)
	}
	if strings.Contains(body, "not-in-policy") {
		t.Fatalf("the refusal echoed the model id: %s", body)
	}
	if calls.Load() != 0 {
		t.Fatal("a model outside the allowlist reached the upstream")
	}
}

func TestModelPolicyForwardsAnAllowedModel(t *testing.T) {
	seen := make(chan string, 1)
	cfg := testConfig()
	cfg.AllowedModels = []string{"test-model", "other-model"}
	cfg.Client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		var body struct {
			Model string `json:"model"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		seen <- body.Model
		return okStream(), nil
	})}

	resp, body := call(t, New(cfg), http.MethodPost, "/api/chat",
		`{"model":"other-model","messages":[{"role":"user","content":"hi"}]}`,
		map[string]string{"Origin": testOrigin})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("allowed model refused: %d (%s)", resp.StatusCode, body)
	}
	if got := <-seen; got != "other-model" {
		t.Fatalf("upstream model: %q", got)
	}
}

// With no ALLOWED_MODELS, a non-free deployment may only spend its own model.
// This is the safe default the env var widens.
func TestModelPolicyDefaultsToTheDeploymentModel(t *testing.T) {
	cfg := testConfig()
	cfg.Client = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return okStream(), nil
	})}
	app := New(cfg)

	resp, body := call(t, app, http.MethodPost, "/api/chat",
		`{"model":"someone-elses-model","messages":[{"role":"user","content":"hi"}]}`,
		map[string]string{"Origin": testOrigin})
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(body, "model_not_allowed") {
		t.Fatalf("default allowlist must refuse foreign ids: %d (%s)", resp.StatusCode, body)
	}

	resp, body = call(t, app, http.MethodPost, "/api/chat",
		`{"messages":[{"role":"user","content":"hi"}]}`,
		map[string]string{"Origin": testOrigin})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("the deployment model must pass: %d (%s)", resp.StatusCode, body)
	}
}

func TestAllowedModelsFromEnv(t *testing.T) {
	t.Setenv("ALLOWED_ORIGINS", testOrigin)
	t.Setenv("UPSTREAM_URL", "")
	t.Setenv("UPSTREAM_KEY", "")
	t.Setenv("UPSTREAM_MODEL", "test-model")

	t.Setenv("ALLOWED_MODELS", " test-model , other ")
	cfg, err := FromEnv()
	if err != nil {
		t.Fatalf("FromEnv: %v", err)
	}
	if len(cfg.AllowedModels) != 2 || cfg.AllowedModels[1] != "other" {
		t.Fatalf("models: %v", cfg.AllowedModels)
	}

	for name, raw := range map[string]string{
		"wildcard":              "*",
		"missing default model": "other",
	} {
		t.Setenv("ALLOWED_MODELS", raw)
		if _, err := FromEnv(); err == nil {
			t.Errorf("%s: want a boot error", name)
		}
	}
}

// /api/chat is the publisher router, not a BYOK forwarder: a visitor's
// Authorization header is accepted by the guard but never adopted as the server
// key. Without UPSTREAM_KEY the route stays closed (503) instead of silently
// spending the visitor's credential or forwarding it.
func TestVisitorAuthorizationIsNeverAdopted(t *testing.T) {
	calls := atomic.Int32{}
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
	}))
	defer provider.Close()

	cfg := testConfig()
	cfg.UpstreamKey = ""
	cfg.UpstreamURL = provider.URL

	resp, body := call(t, New(cfg), http.MethodPost, "/api/chat",
		`{"messages":[{"role":"user","content":"hi"}]}`,
		map[string]string{"Origin": testOrigin, "Authorization": "Bearer visitor-byok-key"})
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("want 503, got %d (%s)", resp.StatusCode, body)
	}
	if calls.Load() != 0 {
		t.Fatal("the visitor credential was forwarded upstream")
	}
}
