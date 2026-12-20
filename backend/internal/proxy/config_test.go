package proxy

import (
	"testing"
)

func TestFromEnvDefaultsAreUsable(t *testing.T) {
	t.Setenv("UPSTREAM_URL", "")
	t.Setenv("UPSTREAM_KEY", "")
	t.Setenv("UPSTREAM_MODEL", "")
	t.Setenv("ALLOWED_MODELS", "")
	t.Setenv("ALLOWED_ORIGINS", "")
	t.Setenv("MAX_BODY_BYTES", "")
	t.Setenv("RATE_LIMIT_RPM", "")
	t.Setenv("PORT", "")
	t.Setenv("MAX_TOKENS_CAP", "")
	t.Setenv("PROXY_SECRET", "")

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
	if cfg.MaxTokensCap != 1024 {
		t.Fatalf("default MAX_TOKENS_CAP = %d, want 1024", cfg.MaxTokensCap)
	}
}

func TestMaxTokensCapFromEnv(t *testing.T) {
	t.Setenv("MAX_TOKENS_CAP", "512")
	cfg, err := FromEnv()
	if err != nil {
		t.Fatalf("from env: %v", err)
	}
	if cfg.MaxTokensCap != 512 {
		t.Fatalf("MAX_TOKENS_CAP = %d, want 512", cfg.MaxTokensCap)
	}
}

func TestFromEnvFailsFast(t *testing.T) {
	cases := map[string]map[string]string{
		"wildcard origin":               {"ALLOWED_ORIGINS": "*"},
		"nested wildcard":               {"ALLOWED_ORIGINS": "https://*.example.com"},
		"origin with path":              {"ALLOWED_ORIGINS": "https://example.com/app"},
		"origin no scheme":              {"ALLOWED_ORIGINS": "example.com"},
		"empty allowlist":               {"ALLOWED_ORIGINS": " , "},
		"model wildcard":                {"ALLOWED_MODELS": "gpt-*"},
		"allowed without default model": {"ALLOWED_MODELS": "other-model"},
		"bad upstream url":              {"UPSTREAM_URL": "not-a-url"},
		"zero body limit":               {"MAX_BODY_BYTES": "0"},
		"negative rpm":                  {"RATE_LIMIT_RPM": "-1"},
		"port out of range":             {"PORT": "70000"},
		"zero token cap":                {"MAX_TOKENS_CAP": "0"},
		"negative token cap":            {"MAX_TOKENS_CAP": "-5"},
		"short proxy secret":            {"PROXY_SECRET": "too-short"},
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
