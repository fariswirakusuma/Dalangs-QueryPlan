package middleware

import "github.com/gofiber/fiber/v2"

// SecurityHeaders are static and safe for a JSON/SSE API: this origin never
// renders a document, so nothing may be sniffed, framed, or referred onward.
// They are set before the origin guard so a refused request carries them too.
func SecurityHeaders() fiber.Handler {
	return func(c *fiber.Ctx) error {
		c.Set("X-Content-Type-Options", "nosniff")
		c.Set("X-Frame-Options", "DENY")
		c.Set("Referrer-Policy", "no-referrer")
		c.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
		return c.Next()
	}
}
