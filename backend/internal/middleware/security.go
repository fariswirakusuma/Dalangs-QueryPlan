// Package middleware holds the HTTP guards that wrap the proxy. Each file is
// one guard: it knows about requests and origins, never about inference.
package middleware

import (
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/cors"
)

// OriginGuard fails closed. A browser on an origin outside the allowlist gets a
// 403 before the limiter counts it and before any upstream credential is used.
// A request without an Origin header is only accepted for the safe methods a
// readiness probe or a healthcheck uses (GET/HEAD): CORS never constrains a
// non-browser client, so anything that mutates must present an Origin.
func OriginGuard(allowed []string) fiber.Handler {
	permitted := make(map[string]bool, len(allowed))
	for _, origin := range allowed {
		permitted[strings.ToLower(origin)] = true
	}

	return func(c *fiber.Ctx) error {
		c.Vary("Origin")
		origin := c.Get("Origin")
		if origin == "" {
			if c.Method() == fiber.MethodGet || c.Method() == fiber.MethodHead {
				return c.Next()
			}
			return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": "origin_required"})
		}
		if permitted[strings.ToLower(origin)] {
			return c.Next()
		}
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
			"error":  "origin_not_allowed",
			"origin": origin,
		})
	}
}

// CORS answers the preflight for allowlisted origins only. It runs after
// OriginGuard, so a foreign origin never reaches the CORS handler. Widening
// either list (origins or headers) is never the way to make a caller work.
func CORS(allowed []string) fiber.Handler {
	return cors.New(cors.Config{
		AllowOrigins:  strings.Join(allowed, ","),
		AllowMethods:  "GET,POST,OPTIONS",
		AllowHeaders:  "Content-Type,Authorization,X-Dalangs-Peer,X-Request-Id,MCP-Protocol-Version,Mcp-Session-Id,X-Amz-Content-Sha256",
		ExposeHeaders: "X-Resolved-Model,X-Request-Id",
		MaxAge:        600,
	})
}
