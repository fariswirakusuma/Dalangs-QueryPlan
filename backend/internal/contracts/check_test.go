package contracts

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

// TestPublishedContracts is the gate: it fails when a shipped contract drifts.
func TestPublishedContracts(t *testing.T) {
	problems := Check(repoRoot(t))
	if len(problems) > 0 {
		t.Fatalf("contract problems:\n  %s", strings.Join(problems, "\n  "))
	}
}

func TestCheckCatchesBrokenContracts(t *testing.T) {
	dir := t.TempDir()
	write := func(rel, body string) {
		path := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatalf("write: %v", err)
		}
	}

	write("web/static/agent-manifest.json", `{
		"manifest_version": "1.0",
		"network": {"front_agent": "a"},
		"execution": {},
		"peers": [],
		"cors": {"access_control_allow_origin": "https://example.test"}
	}`)
	write("web/static/dalangs_network.json", `{
		"front_agent": "missing_agent",
		"tools": [
			{"name": "dup"}, {"name": "dup"},
			{"name": "incomplete"}
		],
		"actions": [],
		"resolution": {"includes": ["../shared.conf"]}
	}`)
	write("web/static/presets/bad.json", `{"tables": [
		{"name": "empty", "rows": 0, "columns": []},
		{"name": "skewed", "rows": 100, "pageSize": 8192, "columns": [
			{"name": "a", "distinct": 0},
			{"name": "b", "distinct": 500}
		], "indexes": [{"name": "idx_x", "columns": ["missing"]}]}
	]}`)
	write("web/static/telemetry.json", `{
		"rules": {},
		"metrics": [
			{"name": "byok_api_key", "unit": "string", "emitted_by": "runtime", "phase": "consent"},
			{"name": "wasm_gc_total_ms", "unit": "ms", "emitted_by": "wasm_worker", "phase": "local_site_action"}
		]
	}`)
	write("web/static/leak.json", `{"path": "/home/someone/project"}`)
	write("contracts/openapi.yaml", "swagger: 2.0\n")

	got := strings.Join(Check(dir), "\n")
	want := []string{
		"access_control_allow_origin=*",
		"duplicate agent",
		"front_agent is not a declared agent",
		"missing instructions",
		"missing input_schema",
		"must stay resolved",
		"declares no actions",
		"no stats",
		"names a credential",
		"has no field for it",
		"missing core metric",
		"must state the credential rule",
		"absolute local path leaked",
		"must start with an openapi 3.x",
	}
	for _, fragment := range want {
		if !strings.Contains(got, fragment) {
			t.Errorf("missing finding %q in:\n%s", fragment, got)
		}
	}
}

func TestCheckRejectsMissingStaticDir(t *testing.T) {
	if problems := Check(t.TempDir()); len(problems) == 0 {
		t.Fatal("want a problem for a repo without web/static/")
	}
}

// The set gate must catch a manifest that drifts from the network, not just a
// structurally broken file. Mutating one field of the published pair is the
// cheapest way to prove it.
func TestCheckCatchesContractDrift(t *testing.T) {
	cases := map[string]func(doc map[string]any){
		"front_agent": func(doc map[string]any) {
			doc["network"].(map[string]any)["front_agent"] = "plan_detector"
		},
		"limit": func(doc map[string]any) {
			doc["execution"].(map[string]any)["limits"].(map[string]any)["max_delegation_depth"] = 9.0
		},
		"artifact": func(doc map[string]any) {
			actions := doc["execution"].(map[string]any)["local_site_actions"].([]any)
			actions[0].(map[string]any)["artifact"] = "/other.wasm"
		},
		"peers": func(doc map[string]any) {
			// The published manifest advertises no peer, so add one to make the
			// manifest disagree with the (still empty) network list.
			doc["peers"] = []any{map[string]any{"id": "ghost"}}
		},
	}

	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			static := filepath.Join(dir, "web", "static")
			if err := os.MkdirAll(static, 0o755); err != nil {
				t.Fatalf("mkdir: %v", err)
			}

			raw, err := os.ReadFile(filepath.Join(repoRoot(t), "web", "static", "agent-manifest.json"))
			if err != nil {
				t.Fatalf("read manifest: %v", err)
			}
			var doc map[string]any
			if err := json.Unmarshal(raw, &doc); err != nil {
				t.Fatalf("parse manifest: %v", err)
			}
			mutate(doc)
			mutated, _ := json.Marshal(doc)
			if err := os.WriteFile(filepath.Join(static, "agent-manifest.json"), mutated, 0o644); err != nil {
				t.Fatalf("write manifest: %v", err)
			}

			networkRaw, err := os.ReadFile(filepath.Join(repoRoot(t), "web", "static", "dalangs_network.json"))
			if err != nil {
				t.Fatalf("read network: %v", err)
			}
			if err := os.WriteFile(filepath.Join(static, "dalangs_network.json"), networkRaw, 0o644); err != nil {
				t.Fatalf("write network: %v", err)
			}

			problems := strings.Join(Check(dir), "\n")
			if !strings.Contains(problems, "disagree") {
				t.Fatalf("want a disagreement for %s, got:\n%s", name, problems)
			}
		})
	}
}

func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot resolve test file path")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", ".."))
}

// A published document the Vercel headers do not expose cross-origin is
// unreachable for the competition validator and for peer sites, even though
// every local test passes. Pin the two path patterns the config relies on.
func TestVercelCORSMatchesPublishedDocuments(t *testing.T) {
	cfg := vercelConfig{}
	add := func(source, value string) {
		var rule struct {
			Source  string `json:"source"`
			Headers []struct {
				Key   string `json:"key"`
				Value string `json:"value"`
			} `json:"headers"`
		}
		rule.Source = source
		rule.Headers = append(rule.Headers, struct {
			Key   string `json:"key"`
			Value string `json:"value"`
		}{Key: "Access-Control-Allow-Origin", Value: value})
		cfg.Headers = append(cfg.Headers, rule)
	}
	add("/agent-manifest.json", "*")
	add("/presets/:file", "*")
	add("/peers/:path*", "*")
	add("/(.*)", "")

	cases := map[string]bool{
		"/agent-manifest.json":                  true,
		"/presets/warehouse_mesh.json":          true,
		"/peers/dba-policy/agent-manifest.json": true,
		"/dalangs_network.json":                 false, // no rule: must be reported
		"/presets/nested/file.json":             false, // :file is one segment
	}
	for document, want := range cases {
		if got := corsCovers(cfg, document); got != want {
			t.Errorf("corsCovers(%q) = %v, want %v", document, got, want)
		}
	}
}

// The container image serves the same documents, so deploy/nginx.conf must carry
// its own Access-Control-Allow-Origin for every one of them.
func TestNginxCORSMatchesPublishedDocuments(t *testing.T) {
	if problems := checkNginxCORS(repoRoot(t)); len(problems) > 0 {
		t.Fatalf("deploy/nginx.conf CORS gaps:\n  %s", strings.Join(problems, "\n  "))
	}
}

// Deleting one location block is exactly the regression the container stack
// cannot observe: the app is same-origin, so only a foreign fetch breaks.
func TestCheckCatchesMissingNginxCORS(t *testing.T) {
	root := t.TempDir()
	manifest, err := os.ReadFile(filepath.Join(repoRoot(t), "web", "static", "agent-manifest.json"))
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	conf, err := os.ReadFile(filepath.Join(repoRoot(t), "deploy", "nginx.conf"))
	if err != nil {
		t.Fatalf("read nginx.conf: %v", err)
	}
	stripped := regexp.MustCompile(`(?s)\n\tlocation \^~ /peers/ \{.*?\n\t\}\n`).ReplaceAllString(string(conf), "\n")
	if stripped == string(conf) {
		t.Fatal("deploy/nginx.conf has no peer location block to remove")
	}
	for name, body := range map[string][]byte{
		filepath.Join("web", "static", "agent-manifest.json"): manifest,
		filepath.Join("deploy", "nginx.conf"):                 []byte(stripped),
	} {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(path, body, 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}

	problems := strings.Join(checkNginxCORS(root), "\n")
	if !strings.Contains(problems, "/peers/dba-policy/agent-manifest.json") {
		t.Fatalf("want a finding for the unstyled peer document, got:\n%s", problems)
	}
}
