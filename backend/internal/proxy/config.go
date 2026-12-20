package proxy

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	defaultUpstreamURL    = "https://api.openai.com/v1/chat/completions"
	defaultUpstreamModel  = "gpt-4o-mini"
	defaultAllowedOrigins = "http://localhost:3030,http://127.0.0.1:3030"
	defaultMaxBodyBytes   = 1 << 20
	defaultRateLimitRPM   = 30
	defaultPort           = 8080
	defaultMaxTokensCap   = 1024
	// defaultFreeModel is OpenRouter's own free router: the one id that is free
	// without naming a specific catalogue entry.
	defaultFreeModel = "openrouter/free"
)

// Config is the whole environment of the process, parsed once. Handlers never
// read os.Getenv, so a misconfiguration cannot surface on the first request.
type Config struct {
	UpstreamURL    string
	UpstreamKey    string
	UpstreamModel  string
	AllowedOrigins []string
	MaxBodyBytes   int
	RateLimitRPM   int
	Port           int
	// MaxTokensCap is the server-side completion bound on the default router.
	// The proxy is the authority: an omitted max_tokens gets the cap injected
	// and a larger value is clamped down before the upstream request, while a
	// smaller visitor value is never raised. Default 1024 (MAX_TOKENS_CAP).
	MaxTokensCap int
	// FreeOnly refuses any model that could bill the server key. It is scoped
	// to OpenRouter: a self-hosted or mock provider keeps its own model rules.
	FreeOnly bool
	// ProxySecret is the shared secret a server-side edge proxy sends as
	// X-Proxy-Secret. The Lambda host rejects a /api/chat or /api/mcp request
	// without it before reading the body. Empty disables the check for local
	// development; production sets it (deploy/template.yaml ProxySecret).
	ProxySecret string
	// Client is the outbound HTTP client. Nil means the streaming default from
	// upstream.go, which has no overall timeout on purpose.
	Client *http.Client
	// AllowedModels is the model_policy allowlist for the default router.
	// An explicit ALLOWED_MODELS is exact: any id outside it is refused with
	// 400 before the upstream request, and wildcards are rejected at boot.
	//
	// Empty is the safe default: only the deployment's own UPSTREAM_MODEL may
	// be spent, except on a free-only OpenRouter deployment where the free
	// catalogue (openrouter/free or *:free) is the published dynamic list. The
	// picker discovers those ids at runtime, so they cannot be enumerated here.
	AllowedModels []string
	// heartbeat is the SSE idle ping interval. Unexported: tests shorten it,
	// production uses defaultHeartbeat.
	heartbeat time.Duration
}

// FromEnv parses and validates the environment. It fails fast: a bad origin
// allowlist or an unusable upstream URL stops the process at boot rather than
// failing closed on every request later.
func FromEnv() (Config, error) {
	freeOnly, err := envBool("OPENROUTER_FREE_ONLY", true)
	if err != nil {
		return Config{}, err
	}
	cfg := Config{
		UpstreamURL:   env("UPSTREAM_URL", defaultUpstreamURL),
		UpstreamKey:   env("UPSTREAM_KEY", ""),
		UpstreamModel: env("UPSTREAM_MODEL", defaultUpstreamModel),
		MaxBodyBytes:  envInt("MAX_BODY_BYTES", defaultMaxBodyBytes),
		RateLimitRPM:  envInt("RATE_LIMIT_RPM", defaultRateLimitRPM),
		Port:          envInt("PORT", defaultPort),
		MaxTokensCap:  envInt("MAX_TOKENS_CAP", defaultMaxTokensCap),
		FreeOnly:      freeOnly,
		ProxySecret:   env("PROXY_SECRET", ""),
	}

	// Fail closed, never silently paid: a paid model on a free-only OpenRouter
	// deployment is replaced by the free router, so no request can spend.
	if cfg.FreeOnly && isOpenRouter(cfg.UpstreamURL) && !isFreeModel(cfg.UpstreamModel) {
		cfg.UpstreamModel = defaultFreeModel
	}

	origins, err := ParseOrigins(env("ALLOWED_ORIGINS", defaultAllowedOrigins))
	if err != nil {
		return Config{}, err
	}
	cfg.AllowedOrigins = origins

	models, err := ParseModels(env("ALLOWED_MODELS", ""))
	if err != nil {
		return Config{}, err
	}
	cfg.AllowedModels = models

	if err := cfg.validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// ParseOrigins turns a comma-separated allowlist into exact origins. Wildcards
// are rejected: "any origin" is not an allowlist, and the profile requires the
// proxy to fail closed on origins it was not configured for.
func ParseOrigins(raw string) ([]string, error) {
	var origins []string
	for _, entry := range strings.Split(raw, ",") {
		origin := strings.TrimSpace(entry)
		if origin == "" {
			continue
		}
		if strings.Contains(origin, "*") {
			return nil, fmt.Errorf("ALLOWED_ORIGINS must list exact origins, found wildcard %q", origin)
		}
		parsed, err := url.Parse(origin)
		if err != nil {
			return nil, fmt.Errorf("ALLOWED_ORIGINS entry %q: %w", origin, err)
		}
		if parsed.Scheme != "http" && parsed.Scheme != "https" {
			return nil, fmt.Errorf("ALLOWED_ORIGINS entry %q needs an http or https scheme", origin)
		}
		if parsed.Host == "" {
			return nil, fmt.Errorf("ALLOWED_ORIGINS entry %q has no host", origin)
		}
		if parsed.Path != "" || parsed.RawQuery != "" || parsed.Fragment != "" {
			return nil, fmt.Errorf("ALLOWED_ORIGINS entry %q must be a bare origin", origin)
		}
		origins = append(origins, parsed.Scheme+"://"+parsed.Host)
	}
	if len(origins) == 0 {
		return nil, fmt.Errorf("ALLOWED_ORIGINS is empty: the proxy has no origin it may answer")
	}
	return origins, nil
}

// ParseModels turns ALLOWED_MODELS into exact model ids. Wildcards are refused
// ("*byok*" is a manifest marker, not something the server key may spend on).
// Empty means "no explicit list", which modelFor resolves to the deployment's
// own model plus the free tier (see Config.AllowedModels).
func ParseModels(raw string) ([]string, error) {
	var models []string
	for _, entry := range strings.Split(raw, ",") {
		model := strings.TrimSpace(entry)
		if model == "" {
			continue
		}
		if strings.Contains(model, "*") {
			return nil, fmt.Errorf("ALLOWED_MODELS must list exact model ids, found wildcard %q", model)
		}
		models = append(models, model)
	}
	return models, nil
}

func (c Config) validate() error {
	parsed, err := url.Parse(c.UpstreamURL)
	if err != nil {
		return fmt.Errorf("UPSTREAM_URL: %w", err)
	}
	if (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return fmt.Errorf("UPSTREAM_URL %q must be an absolute http(s) URL", c.UpstreamURL)
	}
	if strings.TrimSpace(c.UpstreamModel) == "" {
		return fmt.Errorf("UPSTREAM_MODEL must not be empty")
	}
	// An explicit list that excludes the deployment default can never answer a
	// request that leaves the model out, so it is a boot error, not a 400 later.
	if len(c.AllowedModels) > 0 && !slices.Contains(c.AllowedModels, c.UpstreamModel) {
		return fmt.Errorf("ALLOWED_MODELS must include UPSTREAM_MODEL %q", c.UpstreamModel)
	}
	if c.MaxBodyBytes <= 0 {
		return fmt.Errorf("MAX_BODY_BYTES must be positive")
	}
	if c.RateLimitRPM < 0 {
		return fmt.Errorf("RATE_LIMIT_RPM must not be negative")
	}
	if c.Port <= 0 || c.Port > 65535 {
		return fmt.Errorf("PORT must be within 1..65535")
	}
	if c.MaxTokensCap <= 0 {
		return fmt.Errorf("MAX_TOKENS_CAP must be positive")
	}
	if c.ProxySecret != "" && len(c.ProxySecret) < 16 {
		return fmt.Errorf("PROXY_SECRET must be at least 16 characters")
	}
	return nil
}

func env(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

func envBool(key string, fallback bool) (bool, error) {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback, nil
	}
	parsed, err := strconv.ParseBool(value)
	if err != nil {
		return false, fmt.Errorf("%s must be true or false, got %q", key, value)
	}
	return parsed, nil
}

func envInt(key string, fallback int) int {
	if value, err := strconv.Atoi(os.Getenv(key)); err == nil {
		return value
	}
	return fallback
}
