package contracts

import (
	"os"
	"path/filepath"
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
		"agents": [
			{"name": "dup"}, {"name": "dup"},
			{"name": "incomplete"}
		],
		"tools": [],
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
		"declares no tools",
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

func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot resolve test file path")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", ".."))
}
