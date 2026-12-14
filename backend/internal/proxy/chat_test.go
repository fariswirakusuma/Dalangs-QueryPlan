package proxy

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestChatStreamsSSEToDone(t *testing.T) {
	type captured struct {
		auth     string
		ctype    string
		model    string
		stream   bool
		hasTools bool
	}
	got := make(chan captured, 1)

	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model    string            `json:"model"`
			Stream   bool              `json:"stream"`
			Messages []message         `json:"messages"`
			Tools    []json.RawMessage `json:"tools"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		got <- captured{
			auth:     r.Header.Get("Authorization"),
			ctype:    r.Header.Get("Content-Type"),
			model:    body.Model,
			stream:   body.Stream,
			hasTools: len(body.Tools) == 1,
		}

		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		flusher, _ := w.(http.Flusher)
		for _, frame := range []string{
			`data: {"choices":[{"delta":{"content":"hello"}}]}`,
			`data: {"choices":[{"delta":{"content":" world"}}]}`,
			"data: [DONE]",
		} {
			_, _ = io.WriteString(w, frame+"\n\n")
			if flusher != nil {
				flusher.Flush()
			}
		}
	}))
	defer provider.Close()

	cfg := testConfig()
	cfg.UpstreamURL = provider.URL
	base := serve(t, New(cfg))

	body := `{"messages":[{"role":"user","content":"hi"}],"tools":[{"type":"function","function":{"name":"run_cost_model"}}]}`
	resp, payload := do(t, http.MethodPost, base+"/api/chat", body, map[string]string{
		"Origin":        testOrigin,
		"Authorization": "Bearer visitor-byok-key", // must never be forwarded
	})

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status: %d (%s)", resp.StatusCode, payload)
	}
	if got := resp.Header.Get("Content-Type"); !strings.HasPrefix(got, "text/event-stream") {
		t.Fatalf("content type: %q", got)
	}
	if got := resp.Header.Get("X-Resolved-Model"); got != "test-model" {
		t.Fatalf("resolved model header %q, want test-model", got)
	}
	if !strings.HasSuffix(strings.TrimSpace(payload), "data: [DONE]") {
		t.Fatalf("stream must terminate with data: [DONE], got %q", payload)
	}
	if !strings.Contains(payload, `"hello"`) {
		t.Fatalf("delta frames are missing: %q", payload)
	}

	seen := <-got
	if seen.auth != "Bearer server-side-key" {
		t.Fatalf("upstream must only see the server key, got %q", seen.auth)
	}
	if seen.model != "test-model" || !seen.stream || !seen.hasTools {
		t.Fatalf("forwarded payload wrong: %+v", seen)
	}
}

func TestUpstreamErrorBodyNeverLeaksTheServerKey(t *testing.T) {
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// A provider that echoes the request's credential in its error must not
		// have that echoed text relayed back to the browser.
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"invalid key Bearer ` + r.Header.Get("Authorization") + `"}`))
	}))
	defer provider.Close()

	cfg := testConfig()
	cfg.UpstreamURL = provider.URL
	app := New(cfg)

	resp, body := call(t, app, http.MethodPost, "/api/chat",
		`{"messages":[{"role":"user","content":"hi"}]}`, map[string]string{"Origin": testOrigin})
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status: %d (%s)", resp.StatusCode, body)
	}
	if strings.Contains(body, "server-side-key") {
		t.Fatalf("upstream error body leaked the server key: %s", body)
	}
	if !strings.Contains(body, "[redacted]") {
		t.Fatalf("expected a redacted marker, got: %s", body)
	}
}

func TestMissingCredentialFailsClosedBeforeUpstream(t *testing.T) {
	calls := atomic.Int32{}
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
	}))
	defer provider.Close()

	cfg := testConfig()
	cfg.UpstreamKey = ""
	cfg.UpstreamURL = provider.URL
	app := New(cfg)

	resp, body := call(t, app, http.MethodPost, "/api/chat",
		`{"messages":[{"role":"user","content":"hi"}]}`, map[string]string{"Origin": testOrigin})
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("status: %d (%s)", resp.StatusCode, body)
	}
	if !strings.Contains(body, "no_inference_credential") {
		t.Fatalf("body: %s", body)
	}
	if calls.Load() != 0 {
		t.Fatal("the proxy reached the upstream without a credential")
	}
}

func TestUpstreamUnreachableIsReported(t *testing.T) {
	dead := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	cfg := testConfig()
	cfg.UpstreamURL = dead.URL + "/v1/chat/completions"
	dead.Close()
	app := New(cfg)

	resp, body := call(t, app, http.MethodPost, "/api/chat",
		`{"messages":[{"role":"user","content":"hi"}]}`, map[string]string{"Origin": testOrigin})
	if resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("status: %d (%s)", resp.StatusCode, body)
	}
	if !strings.Contains(body, "upstream_unreachable") {
		t.Fatalf("body: %s", body)
	}
}

func TestInvalidBodiesAreRejected(t *testing.T) {
	app := New(testConfig())
	cases := map[string]string{
		"not json":          `nope`,
		"no messages":       `{"messages":[]}`,
		"bad role":          `{"messages":[{"role":"root","content":"x"}]}`,
		"empty content":     `{"messages":[{"role":"user","content":""}]}`,
		"unknown field":     `{"messages":[{"role":"user","content":"x"}],"stream":true}`,
		"temperature":       `{"messages":[{"role":"user","content":"x"}],"temperature":9}`,
		"too many messages": `{"messages":[` + strings.Repeat(`{"role":"user","content":"x"},`, 65) + `{"role":"user","content":"x"}]}`,
		"tool without id":   `{"messages":[{"role":"tool","content":"{}"}]}`,
		"model too long":    `{"model":"` + strings.Repeat("a", 129) + `","messages":[{"role":"user","content":"x"}]}`,
	}
	for name, body := range cases {
		resp, payload := call(t, app, http.MethodPost, "/api/chat", body, map[string]string{"Origin": testOrigin})
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: want 400, got %d (%s)", name, resp.StatusCode, payload)
		}
	}
}

// A 400 must tell the client what to fix: the browser shows this string on the
// step card, so a generic "bad request" would hide the real cause.
func TestInvalidBodyReportsTheExactReason(t *testing.T) {
	app := New(testConfig())
	resp, payload := call(t, app, http.MethodPost, "/api/chat",
		`{"messages":[{"role":"user","content":"hi"},{"role":"assistant","content":""}]}`,
		map[string]string{"Origin": testOrigin})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("want 400, got %d (%s)", resp.StatusCode, payload)
	}
	var body struct {
		Error string `json:"error"`
		Hint  string `json:"hint"`
	}
	if err := json.Unmarshal([]byte(payload), &body); err != nil {
		t.Fatalf("400 body is not JSON: %v (%s)", err, payload)
	}
	if body.Error != "invalid_body" || !strings.Contains(body.Hint, "messages[1].content is empty") {
		t.Fatalf("400 must name the reason, got %+v", body)
	}
}

// --- free tier ------------------------------------------------------------
