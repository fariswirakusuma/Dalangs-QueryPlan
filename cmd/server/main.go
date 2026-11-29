// Command server is the stateless inference proxy: no database, no session,
// no cost engine. It streams LLM responses and fails closed on unknown origins.
package main

import (
	"bytes"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/cors"
	"github.com/gofiber/fiber/v2/middleware/limiter"
)

type message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatRequest struct {
	Messages []message `json:"messages"`
}

var (
	upstreamURL = env("UPSTREAM_URL", "https://api.openai.com/v1/chat/completions")
	upstreamKey = env("UPSTREAM_KEY", "") // dev default: unset, so the route stays closed
	upstreamMod = env("UPSTREAM_MODEL", "gpt-4o-mini")
	allowed     = strings.Split(env("ALLOWED_ORIGINS", "http://localhost:5173,http://localhost:5174"), ",")
	maxBody     = envInt("MAX_BODY_BYTES", 1<<20)
	rpm         = envInt("RATE_LIMIT_RPM", 30)
	port        = env("PORT", "8080")
)

func env(k, def string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return def
}

func envInt(k string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(k)); err == nil && v > 0 {
		return v
	}
	return def
}

func main() {
	app := fiber.New(fiber.Config{
		AppName:               "dalangs-proxy",
		DisableStartupMessage: true,
		BodyLimit:             maxBody,
		ReadTimeout:           10 * time.Second,
		// streaming responses must not be written into a buffer
		StreamRequestBody: false,
	})

	app.Use(cors.New(cors.Config{
		AllowOrigins: strings.Join(allowed, ","),
		AllowMethods: "GET,POST,OPTIONS",
		AllowHeaders: "Content-Type,Authorization,X-Dalangs-Peer",
		MaxAge:       600,
	}))
	app.Use(limiter.New(limiter.Config{
		Max:        rpm,
		Expiration: time.Minute,
		KeyGenerator: func(c *fiber.Ctx) string {
			return c.IP()
		},
		LimitReached: func(c *fiber.Ctx) error {
			return c.Status(fiber.StatusTooManyRequests).JSON(fiber.Map{"error": "rate_limited"})
		},
	}))

	app.Get("/healthz", func(c *fiber.Ctx) error {
		state := "unset"
		if upstreamKey != "" {
			state = "configured"
		}
		return c.JSON(fiber.Map{"status": "ok", "upstream": state})
	})

	app.Post("/api/chat", func(c *fiber.Ctx) error {
		if upstreamKey == "" {
			return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{
				"error": "no_inference_credential",
				"hint":  "set UPSTREAM_KEY or call the provider directly with BYOK",
			})
		}
		var in chatRequest
		if err := json.Unmarshal(c.Body(), &in); err != nil || len(in.Messages) == 0 {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "invalid_body"})
		}
		payload, err := json.Marshal(map[string]any{
			"model":    upstreamMod,
			"stream":   true,
			"messages": in.Messages,
		})
		if err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "invalid_body"})
		}

		req, err := http.NewRequest(http.MethodPost, upstreamURL, bytes.NewReader(payload))
		if err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "bad_upstream"})
		}
		// Browser credentials are never forwarded: only the server-side key is used.
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+upstreamKey)

		resp, err := (&http.Client{Timeout: 0}).Do(req)
		if err != nil {
			return c.Status(fiber.StatusBadGateway).JSON(fiber.Map{"error": "upstream_unreachable"})
		}
		defer resp.Body.Close()

		ctype := resp.Header.Get("Content-Type")
		if ctype == "" {
			ctype = "text/event-stream"
		}
		c.Set("Content-Type", ctype)
		c.Set("Cache-Control", "no-store")
		c.Set("X-Accel-Buffering", "no")
		return c.Status(resp.StatusCode).SendStream(resp.Body, -1)
	})

	log.Fatal(app.Listen(":" + port))
}
