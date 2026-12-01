package proxy

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
)

// MaxMessages and MaxMessageChars mirror contracts/openapi.yaml. They bound one
// request before a single token is spent upstream.
const (
	MaxMessages     = 64
	MaxMessageChars = 512 * 1024
)

// chatRequest is the strict body described in the OpenAPI document. Optional
// fields are forwarded verbatim so the browser can use tool calling.
type chatRequest struct {
	// Model is optional: an empty value means "whatever UPSTREAM_MODEL says".
	// When present on a free-only OpenRouter deployment it must be a free id.
	Model       string            `json:"model,omitempty"`
	Messages    []message         `json:"messages"`
	Tools       []json.RawMessage `json:"tools,omitempty"`
	Temperature *float64          `json:"temperature,omitempty"`
	MaxTokens   *int              `json:"max_tokens,omitempty"`
}

// message mirrors the OpenAI chat shape closely enough to keep a tool-calling
// loop intact: dropping tool_calls or tool_call_id would make the second turn
// invalid upstream, which is why they are forwarded rather than stripped.
type message struct {
	Role       string            `json:"role"`
	Content    string            `json:"content"`
	ToolCallID string            `json:"tool_call_id,omitempty"`
	ToolCalls  []json.RawMessage `json:"tool_calls,omitempty"`
}

// upstream is the only place that talks to the inference provider. It owns the
// credential so handlers cannot leak it into a response or a log line.
type upstream struct {
	endpoint string
	key      string
	model    string
	freeOnly bool
	client   *http.Client
}

func newUpstream(cfg Config) *upstream {
	client := cfg.Client
	if client == nil {
		// No overall Timeout: a streamed completion can outlive any fixed budget.
		// ResponseHeaderTimeout still stops a half-open connection from holding a
		// 256 MB container slot forever.
		client = &http.Client{
			Timeout: 0,
			Transport: &http.Transport{
				Proxy:                 http.ProxyFromEnvironment,
				ResponseHeaderTimeout: 60 * time.Second,
				MaxIdleConns:          8,
				IdleConnTimeout:       90 * time.Second,
			},
		}
	}
	return &upstream{
		endpoint: cfg.UpstreamURL,
		key:      cfg.UpstreamKey,
		model:    cfg.UpstreamModel,
		freeOnly: cfg.FreeOnly,
		client:   client,
	}
}

// isOpenRouter scopes the free-tier gate to the host it belongs to. A mock or
// self-hosted provider keeps its own model rules.
func isOpenRouter(endpoint string) bool {
	parsed, err := url.Parse(endpoint)
	if err != nil {
		return false
	}
	host := strings.ToLower(parsed.Hostname())
	return host == "openrouter.ai" || strings.HasSuffix(host, ".openrouter.ai")
}

// isFreeModel is the whole free-tier rule: the free router, or a catalogue id
// that carries the :free suffix. Everything else can bill the server key.
func isFreeModel(model string) bool {
	return model == defaultFreeModel || strings.HasSuffix(model, ":free")
}

// modelFor resolves the model this request will spend the server key on and
// refuses it, fail-closed, when it could cost money.
func (u *upstream) modelFor(in chatRequest) (string, error) {
	model := strings.TrimSpace(in.Model)
	if model == "" {
		model = u.model
	}
	if u.freeOnly && isOpenRouter(u.endpoint) && !isFreeModel(model) {
		return "", fmt.Errorf("free_tier_only: model must be %s or end with :free", defaultFreeModel)
	}
	return model, nil
}

// stream posts the request and returns the live response. The caller owns the
// body and must hand it to relay (or close it) — never buffer it.
func (u *upstream) stream(in chatRequest, model string) (*http.Response, error) {
	payload, err := json.Marshal(struct {
		Model       string            `json:"model"`
		Stream      bool              `json:"stream"`
		Messages    []message         `json:"messages"`
		Tools       []json.RawMessage `json:"tools,omitempty"`
		Temperature *float64          `json:"temperature,omitempty"`
		MaxTokens   *int              `json:"max_tokens,omitempty"`
	}{model, true, in.Messages, in.Tools, in.Temperature, in.MaxTokens})
	if err != nil {
		return nil, fmt.Errorf("encode upstream payload: %w", err)
	}

	req, err := http.NewRequest(http.MethodPost, u.endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("build upstream request: %w", err)
	}
	// Browser credentials are never forwarded: only the server-side key is used,
	// so a visitor's BYOK secret cannot be reflected into the upstream request.
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Authorization", "Bearer "+u.key)

	resp, err := u.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("upstream unreachable: %w", err)
	}
	return resp, nil
}

// relay pipes the upstream body to the browser chunk by chunk. Nothing is
// buffered beyond one read: a slow 30 MB stream must not become 30 MB of RSS in
// a container capped at 256 MB.
//
// The body is read after this handler returns, so it is closed here by the
// writer. A deferred Close in the handler would shut the source before fasthttp
// drains it, which kills the connection with EOF.
func (u *upstream) relay(c *fiber.Ctx, resp *http.Response) error {
	contentType := resp.Header.Get("Content-Type")
	if contentType == "" {
		contentType = "text/event-stream"
	}
	c.Set("Content-Type", contentType)
	c.Set("Cache-Control", "no-store")
	c.Set("X-Accel-Buffering", "no")
	// Upstream status is passed through unchanged so a provider 429 is not
	// disguised as a proxy fault.
	c.Status(resp.StatusCode)

	c.Response().SetBodyStreamWriter(func(w *bufio.Writer) {
		defer resp.Body.Close()
		buf := make([]byte, 2048)
		for {
			n, readErr := resp.Body.Read(buf)
			if n > 0 {
				if _, writeErr := w.Write(buf[:n]); writeErr != nil {
					return
				}
				// SSE frames are small: flush per chunk instead of waiting for
				// the 4 KiB fasthttp buffer to fill.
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

// parseChatRequest validates the body against the documented schema. Validation
// happens before any upstream call, so a malformed request never spends a token.
func parseChatRequest(body []byte) (chatRequest, error) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(body, &raw); err != nil {
		return chatRequest{}, fmt.Errorf("body is not a JSON object")
	}
	for key := range raw {
		switch key {
		case "model", "messages", "tools", "temperature", "max_tokens":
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
		case "tool":
			// A tool result must say which call it answers, or upstream rejects it.
			if msg.ToolCallID == "" {
				return chatRequest{}, fmt.Errorf("messages[%d] with role tool needs tool_call_id", i)
			}
		default:
			return chatRequest{}, fmt.Errorf("messages[%d].role must be system, user, assistant, or tool", i)
		}
		// An assistant turn that only requests tools legitimately carries empty
		// content; every other role must say something.
		if msg.Content == "" && !(msg.Role == "assistant" && len(msg.ToolCalls) > 0) {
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
