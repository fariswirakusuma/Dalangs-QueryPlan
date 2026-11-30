package proxy

import (
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/cors"
)

// originGuard fails closed. A browser on an origin outside the allowlist gets a
// 403 before the limiter counts it and before any upstream credential is used.
// Requests without an Origin header (curl, Lambda readiness probes) are not
// browser requests and pass through.
func originGuard(allowed []string) fiber.Handler {
	permitted := make(map[string]bool, len(allowed))
	for _, origin := range allowed {
		permitted[strings.ToLower(origin)] = true
	}

	return func(c *fiber.Ctx) error {
		c.Vary("Origin")
		origin := c.Get("Origin")
		if origin == "" || permitted[strings.ToLower(origin)] {
			return c.Next()
		}
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
			"error":  "origin_not_allowed",
			"origin": origin,
		})
	}
}

// corsMiddleware answers the preflight for allowlisted origins only. It runs
// after originGuard, so a foreign origin never reaches the CORS handler.
func corsMiddleware(allowed []string) fiber.Handler {
	return cors.New(cors.Config{
		AllowOrigins: strings.Join(allowed, ","),
		AllowMethods: "GET,POST,OPTIONS",
		AllowHeaders: "Content-Type,Authorization,X-Dalangs-Peer",
		MaxAge:       600,
	})
}
