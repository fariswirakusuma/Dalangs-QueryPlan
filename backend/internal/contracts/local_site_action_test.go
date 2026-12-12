package contracts

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/rpc"
)

// engineMethods is the one list dalangs_network.json, local-site-action.schema.json
// and the Wasm dispatcher must name. It is derived from rpc's constants instead of
// repeated as strings, so renaming a method in Go fails here.
var engineMethods = []string{
	rpc.MethodParseCatalog,
	rpc.MethodCompileSQL,
	rpc.MethodComputePlan,
	rpc.MethodAnalyzeBatch,
	rpc.MethodDetectDialect,
	rpc.MethodClassifyScript,
}

func sortedCopy(values []string) []string {
	out := append([]string(nil), values...)
	sort.Strings(out)
	return out
}

func assertSameMethods(t *testing.T, where string, got []string) {
	t.Helper()
	if len(got) != len(engineMethods) {
		t.Fatalf("%s lists %v, want the six rpc.Method* constants %v", where, got, engineMethods)
	}
	g, w := sortedCopy(got), sortedCopy(engineMethods)
	for i := range g {
		if g[i] != w[i] {
			t.Fatalf("%s lists %v, want %v", where, got, engineMethods)
		}
	}
}

type localSiteAction struct {
	Name        string   `json:"name"`
	Methods     []string `json:"methods"`
	InputSchema struct {
		AdditionalProperties *bool `json:"additionalProperties"`
		Properties           map[string]struct {
			Description string   `json:"description"`
			Enum        []string `json:"enum"`
		} `json:"properties"`
	} `json:"input_schema"`
	OutputSchema struct {
		Required   []string `json:"required"`
		Properties map[string]struct {
			Required []string `json:"required"`
		} `json:"properties"`
	} `json:"output_schema"`
}

// The action the manifest advertises is the tool the browser calls. Its method
// enum, the standalone schema, and rpc must name the same six methods: editing
// either file alone is drift the runtime would only discover mid-call.
func TestLocalSiteActionMethodEnumsAgree(t *testing.T) {
	root := repoRoot(t)

	var networkDoc struct {
		Actions []localSiteAction `json:"actions"`
	}
	if err := readJSON(filepath.Join(root, "web", "static", "dalangs_network.json"), &networkDoc); err != nil {
		t.Fatal(err)
	}
	var action *localSiteAction
	for i := range networkDoc.Actions {
		if networkDoc.Actions[i].Name == "run_cost_model" {
			action = &networkDoc.Actions[i]
		}
	}
	if action == nil {
		t.Fatal("dalangs_network.json declares no run_cost_model action")
	}
	assertSameMethods(t, "dalangs_network.json actions[run_cost_model].methods", action.Methods)
	assertSameMethods(t, "dalangs_network.json actions[run_cost_model].input_schema.method.enum",
		action.InputSchema.Properties["method"].Enum)

	if action.InputSchema.AdditionalProperties == nil || *action.InputSchema.AdditionalProperties {
		t.Fatal("dalangs_network.json actions[run_cost_model].input_schema must set additionalProperties:false")
	}
	if action.InputSchema.Properties["params"].Description == "" {
		t.Fatal("dalangs_network.json params must say why it stays open per method")
	}

	var schemaDoc struct {
		Defs map[string]struct {
			AdditionalProperties *bool `json:"additionalProperties"`
			Required             []string
			Properties           map[string]struct {
				Enum        []string `json:"enum"`
				Required    []string `json:"required"`
				Description string   `json:"description"`
			} `json:"properties"`
		} `json:"$defs"`
	}
	if err := readJSON(filepath.Join(root, "web", "static", "schemas", "local-site-action.schema.json"), &schemaDoc); err != nil {
		t.Fatal(err)
	}
	request, ok := schemaDoc.Defs["request"]
	if !ok {
		t.Fatal("schemas/local-site-action.schema.json has no $defs.request")
	}
	assertSameMethods(t, "schemas/local-site-action.schema.json $defs.request.method.enum",
		request.Properties["method"].Enum)
	if request.AdditionalProperties == nil || *request.AdditionalProperties {
		t.Fatal("schemas/local-site-action.schema.json $defs.request must keep additionalProperties:false")
	}
	if request.Properties["params"].Description == "" {
		t.Fatal("schemas/local-site-action.schema.json request.params must say it stays open per method")
	}

	// rpc.Handle always attaches meta, on success and on error, and the network
	// action must promise exactly the response fields the schema promises.
	response, ok := schemaDoc.Defs["response"]
	if !ok {
		t.Fatal("schemas/local-site-action.schema.json has no $defs.response")
	}
	requiredMeta := response.Properties["meta"].Required
	for _, metric := range []string{"wasm_exec_duration_ms", "wasm_linear_memory_pages", "wasm_heap_alloc_bytes", "wasm_gc_pause_ms"} {
		if !contains(requiredMeta, metric) {
			t.Fatalf("$defs.response.meta does not require %q, but rpc.Meta always emits it", metric)
		}
	}
	if got, want := sortedCopy(action.OutputSchema.Required), sortedCopy(response.Required); !sameStrings(got, want) {
		t.Fatalf("output_schema.required %v disagrees with $defs.response.required %v", action.OutputSchema.Required, response.Required)
	}
	if got, want := sortedCopy(action.OutputSchema.Properties["meta"].Required), sortedCopy(requiredMeta); !sameStrings(got, want) {
		t.Fatalf("output_schema.meta.required %v disagrees with $defs.response.meta.required %v", action.OutputSchema.Properties["meta"].Required, requiredMeta)
	}
}

func contains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func sameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// The peer bundle is fetched by the runtime and by other sites, so it must stay
// parseable JSON even though no Go code reads its fields.
func TestPublishedPeerDocumentsAreJSON(t *testing.T) {
	for _, rel := range []string{
		"web/static/peers/dba-policy/network.json",
		"web/static/peers/dba-policy/agent-manifest.json",
	} {
		body, err := os.ReadFile(filepath.Join(repoRoot(t), rel))
		if err != nil {
			t.Fatalf("%s: %v", rel, err)
		}
		var doc map[string]any
		if err := json.Unmarshal(body, &doc); err != nil {
			t.Fatalf("%s is not a JSON object: %v", rel, err)
		}
	}
}
