package proxy

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/middleware"
)

// New builds the app described by contracts/openapi.yaml. Middleware order is
// deliberate: recovery wraps everything, the request id and static headers are
// set on every response (including a refusal), the origin guard runs before the
// limiter (a foreign origin must not consume a rate-limit slot) and before any
// upstream credential is touched.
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

	app.Use(middleware.Recover())
	app.Use(middleware.RequestID())
	app.Use(middleware.SecurityHeaders())
	app.Use(middleware.OriginGuard(cfg.AllowedOrigins))
	app.Use(middleware.CORS(cfg.AllowedOrigins))
	if cfg.RateLimitRPM > 0 {
		app.Use(middleware.RateLimit(cfg.RateLimitRPM))
	}

	client := newUpstream(cfg)
	app.Get("/healthz", healthz(cfg.UpstreamKey))
	app.Post("/api/chat", chat(client))
	// A same-origin demo MCP server. It serves an embedded fixture and has no
	// upstream of its own, so it adds no SSRF or credential surface.
	app.Post("/api/mcp", mcp())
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

		// Free-tier and model_policy enforcement live here, not in the browser:
		// what the server key may spend is settled before any upstream request.
		model, policyErr := client.modelFor(in)
		if policyErr != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"error": policyErr.code,
				"hint":  policyErr.hint,
			})
		}

		// The server, not the browser, owns completion length: inject the cap
		// when omitted and clamp a larger request before any upstream call.
		client.clampMaxTokens(&in)

		// The browser must see which concrete model the server key spent, even
		// when the request left UPSTREAM_MODEL to decide. CORS must expose it.
		c.Set("X-Resolved-Model", model)
		// A shutdown must cancel in-flight completions. fasthttp's RequestCtx
		// is pooled and reset once this handler returns, so the shutdown
		// channel is captured now and bridged onto an independent context;
		// relay cancels it as soon as a write to a closed browser socket fails.
		serverDone := c.Context().Done()
		ctx, cancel := context.WithCancel(context.Background())
		go func() {
			select {
			case <-serverDone:
				cancel()
			case <-ctx.Done():
			}
		}()
		resp, err := client.stream(ctx, in, model)
		if err != nil {
			cancel()
			return c.Status(fiber.StatusBadGateway).JSON(fiber.Map{"error": "upstream_unreachable"})
		}
		return client.relay(ctx, cancel, c, resp)
	}
}
