package lambdahost

import (
	"io"
	"net/http"
	"strings"

	"github.com/aws/aws-lambda-go/events"
)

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
