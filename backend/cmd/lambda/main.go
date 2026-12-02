// Command lambda hosts the same stateless proxy on the Go Lambda runtime.
//
// The Web Adapter extension is gone: this binary is the function. It keeps the
// browser contract intact by serving /healthz and /api/chat from internal/proxy,
// and it keeps /api/chat streaming: Fiber writes each SSE frame to a loopback
// socket, and the Lambda runtime reads that socket frame by frame. Buffering the
// body (as an http.Handler adapter would) would break the stream.
//
// The binary must be built with -tags lambda.norpc for Function URL response
// streaming, and the Function URL must set InvokeMode: RESPONSE_STREAM.
package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-lambda-go/lambda"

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

type shim struct {
	base     string
	client   *http.Client
	shutdown func() error
}

// newShim starts the proxy on a loopback socket and returns the Lambda handler
// that replays Function URL requests onto it. The socket is what makes the
// response streaming honest: fasthttp needs a real connection to flush to.
func newShim(cfg proxy.Config) (*shim, error) {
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
	return &shim{
		base: "http://" + ln.Addr().String(),
		// No overall Timeout: a completion may stream past any fixed budget.
		client: &http.Client{
			Transport: &http.Transport{MaxIdleConns: 4, IdleConnTimeout: 90 * time.Second},
		},
		shutdown: app.Shutdown,
	}, nil
}

func (s *shim) handle(ctx context.Context, event *events.LambdaFunctionURLRequest) (*events.LambdaFunctionURLStreamingResponse, error) {
	payload := []byte(event.Body)
	if event.IsBase64Encoded {
		decoded, err := base64.StdEncoding.DecodeString(event.Body)
		if err != nil {
			return reply(http.StatusBadRequest, `{"error":"invalid_body"}`), nil
		}
		payload = decoded
	}

	target := s.base + event.RawPath
	if event.RawQueryString != "" {
		target += "?" + event.RawQueryString
	}
	method := event.RequestContext.HTTP.Method
	if method == "" {
		method = http.MethodGet
	}
	req, err := http.NewRequestWithContext(ctx, method, target, bytes.NewReader(payload))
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
		log.Printf("dalangs-lambda: %s %s: %v", method, event.RawPath, err)
		return reply(http.StatusBadGateway, `{"error":"proxy_unreachable"}`), nil
	}
	return stream(resp), nil
}

// stream forwards the proxy response without reading the body: Lambda drains the
// reader as it is produced, so an SSE frame reaches the visitor immediately.
func stream(resp *http.Response) *events.LambdaFunctionURLStreamingResponse {
	out := &events.LambdaFunctionURLStreamingResponse{
		StatusCode: resp.StatusCode,
		Headers:    make(map[string]string, len(resp.Header)),
		Body:       closeOnEnd{resp.Body},
	}
	for key, values := range resp.Header {
		switch lower := strings.ToLower(key); {
		case lower == "set-cookie":
			out.Cookies = values
		case framingHeaders[lower]:
		default:
			out.Headers[key] = strings.Join(values, ",")
		}
	}
	return out
}

func reply(status int, body string) *events.LambdaFunctionURLStreamingResponse {
	return &events.LambdaFunctionURLStreamingResponse{
		StatusCode: status,
		Headers:    map[string]string{"content-type": "application/json"},
		Body:       strings.NewReader(body),
	}
}

// closeOnEnd returns the upstream connection to the pool as soon as Lambda has
// read the body, including on a client disconnect.
type closeOnEnd struct{ io.ReadCloser }

func (b closeOnEnd) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if err != nil {
		_ = b.ReadCloser.Close()
	}
	return n, err
}

func main() {
	cfg, err := proxy.FromEnv()
	if err != nil {
		log.Fatalf("dalangs-lambda: %v", err)
	}
	s, err := newShim(cfg)
	if err != nil {
		log.Fatalf("dalangs-lambda: %v", err)
	}
	// The proxy listens for the life of the execution environment; Lambda freezes
	// and thaws the process between invocations, so the socket is reused.
	lambda.Start(s.handle)
}
