package proxy

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
)

const (
	defaultUpstreamURL    = "https://api.openai.com/v1/chat/completions"
	defaultUpstreamModel  = "gpt-4o-mini"
	defaultAllowedOrigins = "http://localhost:3030,http://127.0.0.1:3030"
	defaultMaxBodyBytes   = 1 << 20
	defaultRateLimitRPM   = 30
	defaultPort           = 8080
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
	// Client is the outbound HTTP client. Nil means the streaming default from
	// upstream.go, which has no overall timeout on purpose.
	Client *http.Client
}

// FromEnv parses and validates the environment. It fails fast: a bad origin
// allowlist or an unusable upstream URL stops the process at boot rather than
// failing closed on every request later.
func FromEnv() (Config, error) {
	cfg := Config{
		UpstreamURL:   env("UPSTREAM_URL", defaultUpstreamURL),
		UpstreamKey:   env("UPSTREAM_KEY", ""),
		UpstreamModel: env("UPSTREAM_MODEL", defaultUpstreamModel),
		MaxBodyBytes:  envInt("MAX_BODY_BYTES", defaultMaxBodyBytes),
		RateLimitRPM:  envInt("RATE_LIMIT_RPM", defaultRateLimitRPM),
		Port:          envInt("PORT", defaultPort),
	}

	origins, err := ParseOrigins(env("ALLOWED_ORIGINS", defaultAllowedOrigins))
	if err != nil {
		return Config{}, err
	}
	cfg.AllowedOrigins = origins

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
	if c.MaxBodyBytes <= 0 {
		return fmt.Errorf("MAX_BODY_BYTES must be positive")
	}
	if c.RateLimitRPM < 0 {
		return fmt.Errorf("RATE_LIMIT_RPM must not be negative")
	}
	if c.Port <= 0 || c.Port > 65535 {
		return fmt.Errorf("PORT must be within 1..65535")
	}
	return nil
}

func env(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

func envInt(key string, fallback int) int {
	if value, err := strconv.Atoi(os.Getenv(key)); err == nil {
		return value
	}
	return fallback
}
