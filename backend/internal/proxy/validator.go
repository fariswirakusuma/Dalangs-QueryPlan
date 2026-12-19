package proxy

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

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

// allowedRequestHeaders is the strict inbound allowlist. fasthttp hands us the
// request as-is; anything outside this set is rejected. Authorization is accepted
// as input (so a visitor's BYOK key can be sent, e.g. for the proxy contract
// test) but it is never copied to the upstream request: upstream.go builds that
// request from scratch with Content-Type, Accept, and "Bearer <server key>".
// Cookie is accepted because browsers send an ambient one for localhost, but it
// is never forwarded and grants nothing: the proxy keeps no session. Every
// other unknown header is refused outright; the only X-Forwarded-* entry is the
// loopback-trusted source IP set by cmd/lambda.
var allowedRequestHeaders = map[string]bool{
	"accept":        true,
	"authorization": true,
	"cookie":        true,
	// Preflight headers: a browser sends these on OPTIONS, and an HTTP shim
	// (Lambda) must replay them or the CORS middleware cannot answer the
	// preflight. The chat handler never sees them.
	"access-control-request-method":  true,
	"access-control-request-headers": true,
	"accept-encoding":                true,
	"accept-language":                true,
	"content-length":                 true,
	"host":                           true,
	"content-type":                   true,
	"connection":                     true,
	"origin":                         true,
	"referer":                        true,
	"sec-ch-ua":                      true,
	"sec-ch-ua-mobile":               true,
	"sec-ch-ua-platform":             true,
	"sec-fetch-dest":                 true,
	"sec-fetch-mode":                 true,
	"sec-fetch-site":                 true,
	"sec-gpc":                        true,
	"dnt":                            true,
	"priority":                       true,
	"user-agent":                     true,
	"x-dalangs-peer":                 true,
	"x-request-id":                   true,
	// CloudFront OAC requires the viewer to send the lowercase SHA-256 hex of
	// the body on POST; the Lambda shim replays it and this guard must accept it.
	"x-amz-content-sha256": true,
	// MCP streamable-HTTP headers. The browser client sends the protocol
	// version on every call after initialize, and the session id when the
	// server returns one; rejecting them breaks discovery at the second hop.
	"mcp-protocol-version": true,
	"mcp-session-id":       true,
	// Set by the Lambda entrypoint from the Function URL source IP; only the
	// loopback peer is trusted, so it cannot be spoofed from a browser.
	"x-forwarded-for": true,
}

func checkRequestHeaders(c *fiber.Ctx) error {
	var unexpected string
	c.Request().Header.VisitAll(func(key, _ []byte) {
		if unexpected != "" {
			return
		}
		if !allowedRequestHeaders[strings.ToLower(string(key))] {
			unexpected = string(key)
		}
	})
	if unexpected != "" {
		return fmt.Errorf("unexpected header %q", unexpected)
	}
	return nil
}

// InboundHeaders builds the header set an HTTP shim (the Lambda entrypoint)
// replays onto the loopback request. It is allowedRequestHeaders minus the
// headers the HTTP client owns, so the shim cannot trip the header guard with
// platform headers such as x-amzn-trace-id or x-forwarded-for.
func InboundHeaders(in map[string]string) http.Header {
	out := make(http.Header, len(in))
	for key, value := range in {
		lower := strings.ToLower(key)
		switch lower {
		case "host", "content-length", "connection":
			continue
		}
		if allowedRequestHeaders[lower] {
			out.Set(lower, value)
		}
	}
	return out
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
	if len(in.Model) > 128 {
		return chatRequest{}, fmt.Errorf("model exceeds 128 characters")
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
