package proxy

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestFreeTierRejectsPaidModelBeforeUpstream(t *testing.T) {
	cfg := freeTierConfig(t, roundTripFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("a paid model must never reach the provider")
		return nil, nil
	}))

	for name, body := range map[string]string{
		"explicit paid model": `{"model":"openai/gpt-4o","messages":[{"role":"user","content":"hi"}]}`,
		// testConfig never went through FromEnv, so its paid UPSTREAM_MODEL is
		// what an empty body falls back to: fail closed rather than spend.
		"empty model, paid server default": `{"messages":[{"role":"user","content":"hi"}]}`,
	} {
		resp, payload := call(t, New(cfg), http.MethodPost, "/api/chat", body, map[string]string{"Origin": testOrigin})
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: want 400, got %d (%s)", name, resp.StatusCode, payload)
		}
		if !strings.Contains(payload, "free_tier_only") {
			t.Errorf("%s: body: %s", name, payload)
		}
	}
}

func TestFreeTierForwardsFreeModel(t *testing.T) {
	seen := make(chan string, 2)
	cfg := freeTierConfig(t, roundTripFunc(func(r *http.Request) (*http.Response, error) {
		var body struct {
			Model string `json:"model"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		seen <- body.Model
		return okStream(), nil
	}))

	app := New(cfg)
	resp, payload := call(t, app, http.MethodPost, "/api/chat",
		`{"model":"deepseek/deepseek-r1-0528:free","messages":[{"role":"user","content":"hi"}]}`,
		map[string]string{"Origin": testOrigin})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("free model refused: %d (%s)", resp.StatusCode, payload)
	}
	if got := <-seen; got != "deepseek/deepseek-r1-0528:free" {
		t.Fatalf("upstream model: %q", got)
	}

	// No model in the body: the configured free router is what gets spent.
	cfg.UpstreamModel = defaultFreeModel
	resp, payload = call(t, New(cfg), http.MethodPost, "/api/chat",
		`{"messages":[{"role":"user","content":"hi"}]}`, map[string]string{"Origin": testOrigin})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("default model refused: %d (%s)", resp.StatusCode, payload)
	}
	if got := <-seen; got != defaultFreeModel {
		t.Fatalf("upstream model: %q", got)
	}
}

// The gate is OpenRouter's; a mock or self-hosted provider keeps its own models.

func TestFreeTierIsScopedToOpenRouter(t *testing.T) {
	seen := make(chan string, 1)
	cfg := testConfig()
	cfg.FreeOnly = true
	// The free-tier gate is OpenRouter-only; this deployment still pins its
	// model_policy allowlist, so the non-free id has to be listed explicitly.
	cfg.AllowedModels = []string{"openai/gpt-4o"}
	cfg.Client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		var body struct {
			Model string `json:"model"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		seen <- body.Model
		return okStream(), nil
	})}

	resp, payload := call(t, New(cfg), http.MethodPost, "/api/chat",
		`{"model":"openai/gpt-4o","messages":[{"role":"user","content":"hi"}]}`,
		map[string]string{"Origin": testOrigin})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("non-OpenRouter upstream refused: %d (%s)", resp.StatusCode, payload)
	}
	if got := <-seen; got != "openai/gpt-4o" {
		t.Fatalf("upstream model: %q", got)
	}
}

func TestFreeOnlyConfigFailsClosedOnPaidModel(t *testing.T) {
	t.Setenv("ALLOWED_ORIGINS", testOrigin)
	t.Setenv("UPSTREAM_URL", "https://openrouter.ai/api/v1/chat/completions")
	t.Setenv("UPSTREAM_MODEL", "openai/gpt-4o-mini")

	cfg, err := FromEnv()
	if err != nil {
		t.Fatalf("FromEnv: %v", err)
	}
	if !cfg.FreeOnly || cfg.UpstreamModel != defaultFreeModel {
		t.Fatalf("free-only deployment must fall back to %q, got %q (free_only=%v)", defaultFreeModel, cfg.UpstreamModel, cfg.FreeOnly)
	}

	t.Setenv("OPENROUTER_FREE_ONLY", "false")
	cfg, err = FromEnv()
	if err != nil {
		t.Fatalf("FromEnv: %v", err)
	}
	if cfg.FreeOnly || cfg.UpstreamModel != "openai/gpt-4o-mini" {
		t.Fatalf("free-only off must keep the configured model, got %q", cfg.UpstreamModel)
	}

	t.Setenv("OPENROUTER_FREE_ONLY", "sometimes")
	if _, err := FromEnv(); err == nil {
		t.Fatal("want a validation error for a non-boolean OPENROUTER_FREE_ONLY")
	}
}

// --- browser privacy headers ---------------------------------------------
