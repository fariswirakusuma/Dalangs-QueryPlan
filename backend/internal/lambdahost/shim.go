// Package lambdahost hosts the stateless proxy on the Go Lambda runtime.
//
// It replays a Function URL event onto the Fiber app over a loopback socket, so
// /api/chat keeps streaming SSE frames: fasthttp needs a real connection to
// flush to, and the Lambda runtime reads that socket frame by frame. Buffering
// the body (as an http.Handler adapter would) would break the stream.
package lambdahost

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"log"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/aws/aws-lambda-go/events"

	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/proxy"
)

// framingHeaders belong to the HTTP client and the Lambda runtime, not to the
// response we hand back: forwarding a stale Content-Length would truncate a
// streamed body.
var framingHeaders = map[string]bool{
	"connection":        true,
	"content-length":    true,
	"keep-alive":        true,
	"transfer-encoding": true,
	"upgrade":           true,
}

type host struct {
	base     string
	secret   string
	client   *http.Client
	shutdown func() error
}

// New starts the proxy on a loopback socket and returns the Lambda handler
// that replays Function URL requests onto it. The socket is what makes the
// response streaming honest: fasthttp needs a real connection to flush to.
func New(cfg proxy.Config) (*host, error) {
	// The Function URL is public (AuthType: NONE). Never let a Lambda deploy
	// boot without the server-side proxy secret: local cmd/server keeps the
	// empty-secret development path, Lambda does not.
	if cfg.ProxySecret == "" {
		return nil, fmt.Errorf("PROXY_SECRET is required on Lambda")
	}
	app := proxy.New(cfg)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("loopback listen: %w", err)
	}
	go func() {
		if err := app.Listener(ln); err != nil {
			log.Printf("dalangs-lambda: proxy stopped: %v", err)
		}
	}()
	return &host{
		base:   "http://" + ln.Addr().String(),
		secret: cfg.ProxySecret,
		// No overall Timeout: a completion may stream past any fixed budget.
		client: &http.Client{
			Transport: &http.Transport{MaxIdleConns: 4, IdleConnTimeout: 90 * time.Second},
		},
		shutdown: app.Shutdown,
	}, nil
}

// authorized fails closed when a secret is configured. GET /healthz stays open
// for uptime probes and OPTIONS stays open for CORS preflight; both answer
// without touching the body, an upstream credential, or a provider.
func (s *host) authorized(event *events.LambdaFunctionURLRequest) bool {
	if s.secret == "" {
		return true
	}
	method := event.RequestContext.HTTP.Method
	if method == "" {
		method = http.MethodGet
	}
	if method == http.MethodOptions || (method == http.MethodGet && event.RawPath == "/healthz") {
		return true
	}
	got := headerValue(event.Headers, "x-proxy-secret")
	return subtle.ConstantTimeCompare([]byte(got), []byte(s.secret)) == 1
}

func headerValue(headers map[string]string, name string) string {
	if value, ok := headers[name]; ok {
		return value
	}
	for key, value := range headers {
		if strings.EqualFold(key, name) {
			return value
		}
	}
	return ""
}

func (s *host) Handle(ctx context.Context, event *events.LambdaFunctionURLRequest) (*events.LambdaFunctionURLStreamingResponse, error) {
	// Trust boundary before any body decode or upstream client work: the
	// Function URL is public, so only the server-side proxy carrying the shared
	// secret may reach /api/chat or /api/mcp.
	if !s.authorized(event) {
		return reply(http.StatusUnauthorized, `{"error":"unauthorized"}`), nil
	}
	payload := []byte(event.Body)
	if event.IsBase64Encoded {
		decoded, err := base64.StdEncoding.DecodeString(event.Body)
		if err != nil {
			return reply(http.StatusBadRequest, `{"error":"invalid_body"}`), nil
		}
		payload = decoded
	}

	// The proxy owns exactly two routes. Selecting the path from a fixed
	// allowlist keeps the untrusted event path from choosing a network target;
	// the method is allowlisted for the same reason.
	var path, method string
	requested := event.RequestContext.HTTP.Method
	if requested == "" {
		requested = http.MethodGet
	}
	switch event.RawPath {
	case "/healthz":
		if requested != http.MethodGet && requested != http.MethodOptions {
			return reply(http.StatusMethodNotAllowed, `{"error":"method_not_allowed"}`), nil
		}
		path, method = "/healthz", requested
	case "/api/chat":
		if requested != http.MethodPost && requested != http.MethodOptions {
			return reply(http.StatusMethodNotAllowed, `{"error":"method_not_allowed"}`), nil
		}
		path, method = "/api/chat", requested
	case "/api/mcp":
		// Fixture-backed and stateless: the path never reaches an upstream, and
		// the tool arguments cannot choose one.
		if requested != http.MethodPost && requested != http.MethodOptions {
			return reply(http.StatusMethodNotAllowed, `{"error":"method_not_allowed"}`), nil
		}
		path, method = "/api/mcp", requested
	default:
		return reply(http.StatusNotFound, `{"error":"not_found"}`), nil
	}
	req, err := http.NewRequestWithContext(ctx, method, s.base+path, bytes.NewReader(payload))
	if err != nil {
		return reply(http.StatusBadRequest, `{"error":"invalid_request"}`), nil
	}
	req.Header = proxy.InboundHeaders(event.Headers)
	// AWS sets the source IP on the event, not in a header a client can choose.
	// It becomes the rate-limit key; the proxy trusts it only over loopback.
	if ip := event.RequestContext.HTTP.SourceIP; ip != "" {
		req.Header.Set("X-Forwarded-For", ip)
	}

	resp, err := s.client.Do(req)
	if err != nil {
		// The browser gets a proxy fault it can show, not a Lambda error page.
		log.Printf("dalangs-lambda: %s %s: %v", method, path, err)
		return reply(http.StatusBadGateway, `{"error":"proxy_unreachable"}`), nil
	}
	return stream(resp), nil
}
