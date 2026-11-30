// Package proxy builds the stateless inference router the browser calls for
// default inference. It holds no session, no database, and no cost engine: the
// deterministic SQL model runs inside the visitor's browser.
//
// The package is separate from cmd/server so the routes can be exercised with
// fiber's app.Test and a real HTTP round trip, which is what pin them to
// contracts/openapi.yaml.
package proxy

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/cors"
	"github.com/gofiber/fiber/v2/middleware/limiter"
)

// MaxMessageChars and MaxMessages mirror contracts/openapi.yaml. They bound a
// single request before it is forwarded upstream.
const (
	MaxMessages     = 64
	MaxMessageChars = 512 * 1024
)

// Config is everything the process reads from the environment. Keep it explicit
// rather than reading os.Getenv inside request handlers, so tests can pin it.
type Config struct {
	UpstreamURL    string
	UpstreamKey    string
	UpstreamModel  string
	AllowedOrigins []string
	MaxBodyBytes   int
	RateLimitRPM   int
	// Client is the outbound HTTP client. A nil Client means no timeout, which
	// is required for streaming: the upstream may hold the connection open.
	Client *http.Client
}

type message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// chatRequest is the strict body described in the OpenAPI document. Optional
// fields are forwarded verbatim so the browser can use tool calling.
type chatRequest struct {
	Messages    []message         `json:"messages"`
	Tools       []json.RawMessage `json:"tools,omitempty"`
	Temperature *float64          `json:"temperature,omitempty"`
	MaxTokens   *int              `json:"max_tokens,omitempty"`
}

// New returns the Fiber app. Middleware order matters: the origin guard runs
// first so a foreign origin is refused before the limiter counts it, and before
// any upstream credential is touched.
func New(cfg Config) *fiber.App {
	client := cfg.Client
	if client == nil {
		client = &http.Client{Timeout: 0}
	}

	app := fiber.New(fiber.Config{
		AppName:               "dalangs-proxy",
		DisableStartupMessage: true,
		BodyLimit:             cfg.MaxBodyBytes,
		ReadTimeout:           10 * time.Second,
		StreamRequestBody:     false,
	})

	app.Use(originGuard(cfg.AllowedOrigins))
	app.Use(cors.New(cors.Config{
		AllowOrigins: strings.Join(cfg.AllowedOrigins, ","),
		AllowMethods: "GET,POST,OPTIONS",
		AllowHeaders: "Content-Type,Authorization,X-Dalangs-Peer",
		MaxAge:       600,
	}))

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

	app.Get("/healthz", healthz(cfg.UpstreamKey))
	app.Post("/api/chat", chat(cfg, client))
	return app
}

// originGuard fails closed: a browser on an origin outside the allowlist gets a
// 403 instead of a response it could read. Requests without an Origin header
// (curl, health probes) are not browser requests and pass through.
func originGuard(allowed []string) fiber.Handler {
	permitted := map[string]bool{}
	for _, origin := range allowed {
		origin = strings.TrimSpace(origin)
		if origin != "" {
			permitted[strings.ToLower(origin)] = true
		}
	}
	any := permitted["*"]

	return func(c *fiber.Ctx) error {
		c.Vary("Origin")
		origin := c.Get("Origin")
		if origin == "" || any || permitted[strings.ToLower(origin)] {
			return c.Next()
		}
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
			"error":  "origin_not_allowed",
			"origin": origin,
		})
	}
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

func chat(cfg Config, client *http.Client) fiber.Handler {
	return func(c *fiber.Ctx) error {
		if cfg.UpstreamKey == "" {
			return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{
				"error": "no_inference_credential",
				"hint":  "set UPSTREAM_KEY or call the provider directly with BYOK",
			})
		}

		in, err := parseChatRequest(c.Body())
		if err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "invalid_body", "hint": err.Error()})
		}

		payload, err := json.Marshal(struct {
			Model       string            `json:"model"`
			Stream      bool              `json:"stream"`
			Messages    []message         `json:"messages"`
			Tools       []json.RawMessage `json:"tools,omitempty"`
			Temperature *float64          `json:"temperature,omitempty"`
			MaxTokens   *int              `json:"max_tokens,omitempty"`
		}{cfg.UpstreamModel, true, in.Messages, in.Tools, in.Temperature, in.MaxTokens})
		if err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "invalid_body"})
		}

		req, err := http.NewRequest(http.MethodPost, cfg.UpstreamURL, bytes.NewReader(payload))
		if err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "bad_upstream"})
		}
		// Browser credentials are never forwarded: only the server-side key is used,
		// so a visitor's BYOK secret cannot be reflected into the upstream request.
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "text/event-stream")
		req.Header.Set("Authorization", "Bearer "+cfg.UpstreamKey)

		resp, err := client.Do(req)
		if err != nil {
			return c.Status(fiber.StatusBadGateway).JSON(fiber.Map{"error": "upstream_unreachable"})
		}

		ctype := resp.Header.Get("Content-Type")
		if ctype == "" {
			ctype = "text/event-stream"
		}
		c.Set("Content-Type", ctype)
		c.Set("Cache-Control", "no-store")
		c.Set("X-Accel-Buffering", "no")

		// Upstream status is passed through unchanged so a provider 429 is not
		// disguised as a proxy fault.
		c.Status(resp.StatusCode)
		// The body is read after this handler returns, so the upstream body must
		// be closed here, by the writer, and not by a defer in the handler: a
		// deferred Close would shut the source before fasthttp drains it.
		c.Response().SetBodyStreamWriter(func(w *bufio.Writer) {
			defer resp.Body.Close()
			buf := make([]byte, 2048)
			for {
				n, readErr := resp.Body.Read(buf)
				if n > 0 {
					if _, writeErr := w.Write(buf[:n]); writeErr != nil {
						return
					}
					// Flush per chunk: SSE frames are small and must not wait for
					// the 4 KiB buffer to fill.
					if flushErr := w.Flush(); flushErr != nil {
						return
					}
				}
				if readErr != nil {
					return
				}
			}
		})
		return nil
	}
}

// parseChatRequest validates the body against the documented schema. Validation
// happens before any upstream call, so a malformed request never spends a token.
func parseChatRequest(body []byte) (chatRequest, error) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(body, &raw); err != nil {
		return chatRequest{}, fmt.Errorf("body is not a JSON object")
	}
	for key := range raw {
		switch key {
		case "messages", "tools", "temperature", "max_tokens":
		default:
			return chatRequest{}, fmt.Errorf("unknown field %q", key)
		}
	}

	var in chatRequest
	if err := json.Unmarshal(body, &in); err != nil {
		return chatRequest{}, fmt.Errorf("messages must be an array of {role, content}")
	}
	if len(in.Messages) == 0 || len(in.Messages) > MaxMessages {
		return chatRequest{}, fmt.Errorf("messages must hold 1..%d entries", MaxMessages)
	}
	for i, msg := range in.Messages {
		switch msg.Role {
		case "system", "user", "assistant":
		default:
			return chatRequest{}, fmt.Errorf("messages[%d].role must be system, user, or assistant", i)
		}
		if msg.Content == "" {
			return chatRequest{}, fmt.Errorf("messages[%d].content is empty", i)
		}
		if len(msg.Content) > MaxMessageChars {
			return chatRequest{}, fmt.Errorf("messages[%d].content exceeds %d characters", i, MaxMessageChars)
		}
	}
	if len(in.Tools) > 64 {
		return chatRequest{}, fmt.Errorf("tools must hold at most 64 entries")
	}
	if in.Temperature != nil && (*in.Temperature < 0 || *in.Temperature > 2) {
		return chatRequest{}, fmt.Errorf("temperature must be within 0..2")
	}
	if in.MaxTokens != nil && (*in.MaxTokens < 1 || *in.MaxTokens > 8192) {
		return chatRequest{}, fmt.Errorf("max_tokens must be within 1..8192")
	}
	return in, nil
}
