package proxy

import (
	"encoding/json"
	"net/http"
	"testing"
)

func intPtr(v int) *int { return &v }

// TestMaxTokensCap proves the proxy is the authority on completion length: it
// injects the cap when the browser omits max_tokens, clamps a larger value, and
// never raises a smaller one. The upstream request is captured in the transport.
func TestMaxTokensCap(t *testing.T) {
	body := func(maxTokens string) string {
		if maxTokens == "" {
			return `{"messages":[{"role":"user","content":"hi"}]}`
		}
		return `{"messages":[{"role":"user","content":"hi"}],"max_tokens":` + maxTokens + `}`
	}

	cases := []struct {
		name       string
		cap        int // 0 means the Config default
		request    string
		wantStatus int
		wantTokens *int
	}{
		{"omitted gets the default cap", 0, body(""), http.StatusOK, intPtr(1024)},
		{"smaller value is kept", 0, body("200"), http.StatusOK, intPtr(200)},
		{"above the schema maximum is rejected", 0, body("9000"), http.StatusBadRequest, nil},
		{"larger value is clamped", 0, body("4000"), http.StatusOK, intPtr(1024)},
		{"configured cap clamps", 300, body("4000"), http.StatusOK, intPtr(300)},
		{"configured cap is injected", 300, body(""), http.StatusOK, intPtr(300)},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var (
				forwarded *int
				called    bool
			)
			cfg := testConfig()
			cfg.MaxTokensCap = tc.cap
			cfg.Client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				called = true
				var payload struct {
					MaxTokens *int `json:"max_tokens"`
				}
				_ = json.NewDecoder(r.Body).Decode(&payload)
				forwarded = payload.MaxTokens
				return okStream(), nil
			})}

			resp, payload := call(t, New(cfg), http.MethodPost, "/api/chat", tc.request,
				map[string]string{"Origin": testOrigin})
			if resp.StatusCode != tc.wantStatus {
				t.Fatalf("status %d, want %d (%s)", resp.StatusCode, tc.wantStatus, payload)
			}
			if tc.wantStatus == http.StatusBadRequest {
				if called {
					t.Fatal("a rejected request must not reach the upstream")
				}
				return
			}
			if forwarded == nil {
				t.Fatal("upstream request is missing max_tokens")
			}
			if *forwarded != *tc.wantTokens {
				t.Fatalf("forwarded max_tokens = %d, want %d", *forwarded, *tc.wantTokens)
			}
		})
	}
}
