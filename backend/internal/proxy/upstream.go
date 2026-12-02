package proxy

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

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
				ResponseHeaderTimeout: 30 * time.Second,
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
