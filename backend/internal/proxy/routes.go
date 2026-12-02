package proxy

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/limiter"
)

// New builds the app described by contracts/openapi.yaml. Middleware order is
// deliberate: the origin guard runs before the limiter (a foreign origin must
// not consume a rate-limit slot) and before any upstream credential is touched.
func New(cfg Config) *fiber.App {
	app := fiber.New(fiber.Config{
		AppName:               "dalangs-proxy",
		DisableStartupMessage: true,
		BodyLimit:             cfg.MaxBodyBytes,
		ReadTimeout:           10 * time.Second,
		StreamRequestBody:     false,
		// The Lambda entrypoint replays the Function URL source IP over
		// loopback, so the rate limiter keys on the visitor instead of on
		// 127.0.0.1. Only loopback is trusted, so a browser cannot spoof its key.
		ProxyHeader:             fiber.HeaderXForwardedFor,
		EnableTrustedProxyCheck: true,
		TrustedProxies:          []string{"127.0.0.1", "::1"},
	})

	app.Use(originGuard(cfg.AllowedOrigins))
	app.Use(corsMiddleware(cfg.AllowedOrigins))

	if cfg.RateLimitRPM > 0 {
		app.Use(limiter.New(limiter.Config{
			Max:        cfg.RateLimitRPM,
			Expiration: time.Minute,
			KeyGenerator: func(c *fiber.Ctx) string {
				return c.IP()
			},
			LimitReached: func(c *fiber.Ctx) error {
				return c.Status(fiber.StatusTooManyRequests).JSON(fiber.Map{"error": "rate_limited"})
			},
		}))
	}

	client := newUpstream(cfg)
	app.Get("/healthz", healthz(cfg.UpstreamKey))
	app.Post("/api/chat", chat(client))
	return app
}

// Probe is the container readiness check. The image is distroless, so it has no
// shell and no curl: the binary probes itself and exits, which is what a compose
// healthcheck or `docker compose up --wait` needs.
func Probe(port int) error {
	return ProbeURL(fmt.Sprintf("http://127.0.0.1:%d/healthz", port))
}

// ProbeURL checks one /healthz endpoint. Split out so the failure path is
// testable without binding a port.
func ProbeURL(target string) error {
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get(target)
	if err != nil {
		return fmt.Errorf("healthz: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("healthz: status %d", resp.StatusCode)
	}
	var body struct {
		Status string `json:"status"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return fmt.Errorf("healthz: %w", err)
	}
	if body.Status != "ok" {
		return fmt.Errorf("healthz: status %q", body.Status)
	}
	return nil
}

func healthz(key string) fiber.Handler {
	state := "unset"
	if key != "" {
		state = "configured"
	}
	return func(c *fiber.Ctx) error {
		return c.JSON(fiber.Map{"status": "ok", "upstream": state})
	}
}

// allowedRequestHeaders is the strict inbound allowlist. fasthttp hands us the
// request as-is; anything outside this set is rejected. Authorization is accepted
// as input (so a visitor's BYOK key can be sent, e.g. for the proxy contract
// test) but it is never copied to the upstream request: upstream.go builds that
// request from scratch with Content-Type, Accept, and "Bearer <server key>".
// Cookie, X-Forwarded-*, and every other unknown header are refused outright.
var allowedRequestHeaders = map[string]bool{
	"accept":        true,
	"authorization": true,
	// Preflight headers: a browser sends these on OPTIONS, and an HTTP shim
	// (Lambda) must replay them or the CORS middleware cannot answer the
	// preflight. The chat handler never sees them.
	"access-control-request-method":  true,
	"access-control-request-headers": true,
	"accept-encoding":                true,
	"accept-language":                true,
	"content-length":                 true,
	"host":                           true,
	"content-type":                   true,
	"connection":                     true,
	"origin":                         true,
	"referer":                        true,
	"sec-ch-ua":                      true,
	"sec-ch-ua-mobile":               true,
	"sec-ch-ua-platform":             true,
	"sec-fetch-dest":                 true,
	"sec-fetch-mode":                 true,
	"sec-fetch-site":                 true,
	"sec-gpc":                        true,
	"dnt":                            true,
	"priority":                       true,
	"user-agent":                     true,
	"x-dalangs-peer":                 true,
	// Set by the Lambda entrypoint from the Function URL source IP; only the
	// loopback peer is trusted, so it cannot be spoofed from a browser.
	"x-forwarded-for": true,
}

func checkRequestHeaders(c *fiber.Ctx) error {
	var unexpected string
	c.Request().Header.VisitAll(func(key, _ []byte) {
		if unexpected != "" {
			return
		}
		if !allowedRequestHeaders[strings.ToLower(string(key))] {
			unexpected = string(key)
		}
	})
	if unexpected != "" {
		return fmt.Errorf("unexpected header %q", unexpected)
	}
	return nil
}

// InboundHeaders builds the header set an HTTP shim (the Lambda entrypoint)
// replays onto the loopback request. It is allowedRequestHeaders minus the
// headers the HTTP client owns, so the shim cannot trip the header guard with
// platform headers such as x-amzn-trace-id or x-forwarded-for.
func InboundHeaders(in map[string]string) http.Header {
	out := make(http.Header, len(in))
	for key, value := range in {
		lower := strings.ToLower(key)
		switch lower {
		case "host", "content-length", "connection":
			continue
		}
		if allowedRequestHeaders[lower] {
			out.Set(lower, value)
		}
	}
	return out
}

func chat(client *upstream) fiber.Handler {
	return func(c *fiber.Ctx) error {
		if err := checkRequestHeaders(c); err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "invalid_headers", "hint": err.Error()})
		}
		if client.key == "" {
			return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{
				"error": "no_inference_credential",
				"hint":  "set UPSTREAM_KEY or call the provider directly with BYOK",
			})
		}

		in, err := parseChatRequest(c.Body())
		if err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "invalid_body", "hint": err.Error()})
		}

		// Free-tier enforcement lives here, not in the browser: the model that
		// decides what the server key pays for is settled before any upstream call.
		model, err := client.modelFor(in)
		if err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"error": "free_tier_only",
				"hint":  err.Error(),
			})
		}

		resp, err := client.stream(in, model)
		if err != nil {
			return c.Status(fiber.StatusBadGateway).JSON(fiber.Map{"error": "upstream_unreachable"})
		}
		return client.relay(c, resp)
	}
}
