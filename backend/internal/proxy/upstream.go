package proxy

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

// defaultHeartbeat is the idle ping interval on the SSE stream. It is well
// under the 120 s Lambda / browser turn budget so a dead connection is noticed
// while the model is still thinking.
const defaultHeartbeat = 15 * time.Second

// upstream is the only place that talks to the inference provider. It owns the
// credential so handlers cannot leak it into a response or a log line.
type upstream struct {
	endpoint  string
	key       string
	model     string
	freeOnly  bool
	allowed   []string
	maxTokens int
	heartbeat time.Duration
	client    *http.Client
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
				ResponseHeaderTimeout: 30 * time.Second,
				MaxIdleConns:          8,
				IdleConnTimeout:       90 * time.Second,
			},
		}
	}
	heartbeat := cfg.heartbeat
	if heartbeat <= 0 {
		heartbeat = defaultHeartbeat
	}
	maxTokens := cfg.MaxTokensCap
	if maxTokens <= 0 {
		maxTokens = defaultMaxTokensCap
	}
	return &upstream{
		endpoint:  cfg.UpstreamURL,
		key:       cfg.UpstreamKey,
		model:     cfg.UpstreamModel,
		freeOnly:  cfg.FreeOnly,
		allowed:   cfg.AllowedModels,
		maxTokens: maxTokens,
		heartbeat: heartbeat,
		client:    client,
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

// policyError is the deterministic 400 a refused model gets. Neither field
// ever carries the model id or a credential.
type policyError struct {
	code string
	hint string
}

func (e *policyError) Error() string { return e.hint }

// modelFor resolves the model this request will spend the server key on and
// refuses it, fail-closed, before any upstream request exists.
func (u *upstream) modelFor(in chatRequest) (string, *policyError) {
	model := strings.TrimSpace(in.Model)
	if model == "" {
		model = u.model
	}
	if u.freeOnly && isOpenRouter(u.endpoint) && !isFreeModel(model) {
		return "", &policyError{
			code: "free_tier_only",
			hint: "model must be " + defaultFreeModel + " or end with :free",
		}
	}
	if !u.allows(model) {
		return "", &policyError{
			code: "model_not_allowed",
			hint: "model is not in this deployment's allowlist",
		}
	}
	return model, nil
}

// clampMaxTokens enforces the server-side completion cap. The browser may ask
// for less, never more: an omitted value gets the cap and a larger value is
// clamped down. The resulting value is never logged.
func (u *upstream) clampMaxTokens(in *chatRequest) {
	if in.MaxTokens != nil && *in.MaxTokens <= u.maxTokens {
		return
	}
	tokens := u.maxTokens
	in.MaxTokens = &tokens
}

// allows is the model_policy gate. An explicit ALLOWED_MODELS is exact. Without
// one, the deployment's own model is the list -- except on a free-only
// OpenRouter deployment, where the free-tier check above already narrowed the
// request to the dynamic free catalogue, so there is nothing left to enumerate.
func (u *upstream) allows(model string) bool {
	if len(u.allowed) == 0 {
		return (u.freeOnly && isOpenRouter(u.endpoint)) || model == u.model
	}
	return slices.Contains(u.allowed, model)
}

// stream posts the request and returns the live response. The caller owns the
// body and must hand it to relay (or close it) — never buffer it. ctx is the
// browser's request: cancelling it aborts the upstream read immediately.
func (u *upstream) stream(ctx context.Context, in chatRequest, model string) (*http.Response, error) {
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

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.endpoint, bytes.NewReader(payload))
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
