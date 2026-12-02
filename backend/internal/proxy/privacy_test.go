package proxy

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPrivacyHeadersAreAcceptedAndNotForwarded(t *testing.T) {
	seen := make(chan map[string]string, 1)
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hdr := map[string]string{}
		for key, vals := range r.Header {
			if len(vals) > 0 {
				hdr[strings.ToLower(key)] = vals[0]
			}
		}
		seen <- hdr
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	}))
	defer provider.Close()

	cfg := testConfig()
	cfg.UpstreamURL = provider.URL + "/v1/chat/completions"
	cfg.FreeOnly = false
	cfg.UpstreamModel = "test-model"
	app := New(cfg)

	resp, body := call(t, app, http.MethodPost, "/api/chat",
		`{"messages":[{"role":"user","content":"hi"}]}`,
		map[string]string{
			"Origin":    testOrigin,
			"Cookie":    "session=leftover-localhost-cookie",
			"Sec-Gpc":   "1",
			"Dnt":       "1",
			"Priority":  "u=1, i",
			"Sec-Ch-Ua": `"Chromium";v="120"`,
		})
	if resp.StatusCode == http.StatusBadRequest && strings.Contains(body, "invalid_headers") {
		t.Fatalf("privacy header rejected: %d (%s)", resp.StatusCode, body)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status: %d (%s)", resp.StatusCode, body)
	}

	upstreamHeaders := <-seen
	for _, leaked := range []string{"cookie", "sec-gpc", "dnt", "priority", "sec-ch-ua"} {
		if _, ok := upstreamHeaders[leaked]; ok {
			t.Fatalf("browser header %q leaked upstream: %v", leaked, upstreamHeaders)
		}
	}
	if upstreamHeaders["content-type"] != "application/json" {
		t.Fatalf("content-type not forwarded: %q", upstreamHeaders["content-type"])
	}
}

// The healthcheck flag gates `docker compose up --wait`, so both outcomes are
// pinned: healthy reports nil, an unhealthy probe reports an error.
