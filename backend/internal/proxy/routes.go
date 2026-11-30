package proxy

import (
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

		resp, err := client.stream(in)
		if err != nil {
			return c.Status(fiber.StatusBadGateway).JSON(fiber.Map{"error": "upstream_unreachable"})
		}
		return client.relay(c, resp)
	}
}
