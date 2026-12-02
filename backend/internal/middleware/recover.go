package middleware

import (
	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/recover"
)

// Recover turns a handler panic into a 500 instead of letting it kill the
// process (and with it every in-flight stream on that container).
func Recover() fiber.Handler {
	return recover.New()
}
