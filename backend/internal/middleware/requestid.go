package middleware

import (
	"crypto/rand"
	"encoding/hex"

	"github.com/gofiber/fiber/v2"
)

// RequestID gives every response a correlation id. The browser can read it
// (CORS exposes it) and quote it in a report; the proxy logs nothing that needs
// it, so it carries no request data. A visitor-supplied id is reused only when
// it is a short, header-safe token, so the value cannot be used to inject or
// amplify anything.
func RequestID() fiber.Handler {
	return func(c *fiber.Ctx) error {
		id := c.Get("X-Request-Id")
		if !validRequestID(id) {
			id = newRequestID()
		}
		c.Set("X-Request-Id", id)
		c.Locals("requestid", id)
		return c.Next()
	}
}

func newRequestID() string {
	var buf [16]byte
	// crypto/rand.Read never returns an error and always fills buf.
	_, _ = rand.Read(buf[:])
	return hex.EncodeToString(buf[:])
}

func validRequestID(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for _, r := range id {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '-', r == '_', r == '.':
		default:
			return false
		}
	}
	return true
}
