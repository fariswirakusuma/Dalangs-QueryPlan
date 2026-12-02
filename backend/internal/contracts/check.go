// Package contracts validates the published JSON contracts under web/static/.
//
// It lives in Go on purpose: the repo's only runtime languages are Go, JS and
// bash, so contract checks must not need a Python toolchain in CI or on a
// contributor machine. The checks run both from `go test ./...` and from
// scripts/verify.sh.
package contracts

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"

	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/catalog"
	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/rpc"
)

// coreMetrics must exist in web/static/telemetry.json: they are the numbers the
// competition brief asks the panel to prove.
var coreMetrics = []string{
	"wasm_exec_duration_ms",
	"js_wasm_bridge_overhead_ms",
	"wasm_linear_memory_pages",
	"agent_loop_total_ms",
	"operation_outcome_status",
}

var emitters = map[string]bool{"wasm_worker": true, "runtime": true, "ui": true}

// credentialWords keeps secrets out of telemetry names.
var credentialWords = []string{"key", "secret", "password", "credential", "apikey"}

var manifestKeys = []string{"manifest_version", "network", "execution", "peers"}

type manifest struct {
	Network struct {
		FrontAgent        string `json:"front_agent"`
		NetworkDefinition string `json:"network_definition"`
	} `json:"network"`
	Execution struct {
		Limits           map[string]int `json:"limits"`
		LocalSiteActions []struct {
			Name      string `json:"name"`
			Artifact  string `json:"artifact"`
			Transport string `json:"transport"`
		} `json:"local_site_actions"`
	} `json:"execution"`
	Inference struct {
		BYOK struct {
			CredentialStorage string `json:"credential_storage"`
		} `json:"byok"`
	} `json:"inference"`
	Cors struct {
		AllowOrigin string   `json:"access_control_allow_origin"`
		Documents   []string `json:"documents"`
	} `json:"cors"`
	Peers []struct {
		ID string `json:"id"`
	} `json:"peers"`
}

type agent struct {
	Name         string          `json:"name"`
	Instructions string          `json:"instructions"`
	InputSchema  json.RawMessage `json:"input_schema"`
	OutputSchema json.RawMessage `json:"output_schema"`
}

type network struct {
	FrontAgent string  `json:"front_agent"`
	Agents     []agent `json:"agents"`
	Tools      []struct {
		Name      string `json:"name"`
		Artifact  string `json:"artifact"`
		Transport string `json:"transport"`
	} `json:"tools"`
	Limits map[string]int `json:"limits"`
	Peers  []struct {
		ID string `json:"id"`
	} `json:"peers"`
	Resolution struct {
		Includes []string `json:"includes"`
	} `json:"resolution"`
	SlyData struct {
		Policy string `json:"policy"`
		Fields []struct {
			Name  string `json:"name"`
			Scope string `json:"scope"`
		} `json:"fields"`
	} `json:"sly_data"`
}

type telemetry struct {
	Rules struct {
		Credentials string `json:"credentials"`
	} `json:"rules"`
	Metrics []struct {
		Name      string `json:"name"`
		Unit      string `json:"unit"`
		EmittedBy string `json:"emitted_by"`
		Phase     string `json:"phase"`
	} `json:"metrics"`
}

// Check validates every contract under rootDir and returns human-readable
// problems. An empty result means the contracts are consistent.
func Check(rootDir string) []string {
	staticDir := filepath.Join(rootDir, "web", "static")
	var problems []string
	if _, err := os.Stat(staticDir); err != nil {
		return []string{"web/static/: missing"}
	}
	problems = append(problems, checkManifest(staticDir)...)
	problems = append(problems, checkNetwork(staticDir)...)
	problems = append(problems, checkContractSet(staticDir)...)
	problems = append(problems, checkPresets(staticDir)...)
	problems = append(problems, checkTelemetry(staticDir)...)
	problems = append(problems, checkOpenAPI(rootDir)...)
	problems = append(problems, checkDeployCORS(rootDir)...)
	problems = append(problems, checkHygiene(staticDir)...)
	return problems
}

type vercelConfig struct {
	Headers []struct {
		Source  string `json:"source"`
		Headers []struct {
			Key   string `json:"key"`
			Value string `json:"value"`
		} `json:"headers"`
	} `json:"headers"`
}

// checkDeployCORS proves the published contracts stay readable cross-origin on
// Vercel. The competition validator and peer sites fetch them without the app's
// help, so a document with no Access-Control-Allow-Origin rule fails closed in
// production while every local test still passes.
func checkDeployCORS(rootDir string) []string {
	var cfg vercelConfig
	if err := readJSON(filepath.Join(rootDir, "web", "vercel.json"), &cfg); err != nil {
		return []string{fmt.Sprintf("web/vercel.json: %v", err)}
	}
	var doc manifest
	if err := readJSON(filepath.Join(rootDir, "web", "static", "agent-manifest.json"), &doc); err != nil {
		return []string{fmt.Sprintf("agent-manifest.json: %v", err)}
	}
	var problems []string
	for _, document := range doc.Cors.Documents {
		if !corsCovers(cfg, document) {
			problems = append(problems, fmt.Sprintf("web/vercel.json: %s is published but no rule sets Access-Control-Allow-Origin: * for it", document))
		}
	}
	return problems
}

func corsCovers(cfg vercelConfig, document string) bool {
	for _, rule := range cfg.Headers {
		allowsAnyOrigin := false
		for _, header := range rule.Headers {
			if strings.EqualFold(header.Key, "Access-Control-Allow-Origin") && header.Value == "*" {
				allowsAnyOrigin = true
			}
		}
		if allowsAnyOrigin && vercelSourceMatches(rule.Source, document) {
			return true
		}
	}
	return false
}

// vercelSourceMatches implements the two Vercel path patterns this repo uses:
// `:param` matches one segment, `:param*` matches the rest of the path.
func vercelSourceMatches(source, document string) bool {
	var pattern strings.Builder
	pattern.WriteString("^")
	for i := 0; i < len(source); i++ {
		if source[i] != ':' {
			pattern.WriteString(regexp.QuoteMeta(string(source[i])))
			continue
		}
		j := i + 1
		for j < len(source) && (source[j] == '_' || source[j] >= 'a' && source[j] <= 'z' || source[j] >= 'A' && source[j] <= 'Z') {
			j++
		}
		if j < len(source) && source[j] == '*' {
			pattern.WriteString(".*")
			j++
		} else {
			pattern.WriteString("[^/]+")
		}
		i = j - 1
	}
	pattern.WriteString("$")
	matched, err := regexp.MatchString(pattern.String(), document)
	return err == nil && matched
}

// checkContractSet is the Go half of the single validation gate. The four files
// carry separate responsibilities, but the app may not ship while they disagree:
// a stale manifest would advertise a front agent, limit, or artifact the network
// no longer has.
func checkContractSet(staticDir string) []string {
	var problems []string

	var doc manifest
	if err := readJSON(filepath.Join(staticDir, "agent-manifest.json"), &doc); err != nil {
		return []string{err.Error()}
	}
	var def network
	if err := readJSON(filepath.Join(staticDir, "dalangs_network.json"), &def); err != nil {
		return []string{err.Error()}
	}

	if doc.Network.FrontAgent != def.FrontAgent {
		problems = append(problems, fmt.Sprintf(
			"front_agent disagrees: manifest %q vs network %q", doc.Network.FrontAgent, def.FrontAgent))
	}

	for _, key := range []string{"max_delegation_depth", "max_agent_invocations", "max_turns", "max_remote_calls"} {
		if doc.Execution.Limits[key] != def.Limits[key] {
			problems = append(problems, fmt.Sprintf(
				"limit %s disagrees: manifest %d vs network %d", key, doc.Execution.Limits[key], def.Limits[key]))
		}
	}

	var actionArtifact, actionTransport string
	for _, action := range doc.Execution.LocalSiteActions {
		if action.Name == "run_cost_model" {
			actionArtifact, actionTransport = action.Artifact, action.Transport
		}
	}
	var toolArtifact, toolTransport string
	found := false
	for _, tool := range def.Tools {
		if tool.Name == "run_cost_model" {
			toolArtifact, toolTransport, found = tool.Artifact, tool.Transport, true
		}
	}
	if actionArtifact == "" || !found {
		problems = append(problems, "run_cost_model must be declared by both the manifest actions and the network tools")
	} else {
		if actionArtifact != toolArtifact {
			problems = append(problems, fmt.Sprintf(
				"run_cost_model artifact disagrees: manifest %q vs network %q", actionArtifact, toolArtifact))
		}
		if actionTransport != toolTransport {
			problems = append(problems, fmt.Sprintf(
				"run_cost_model transport disagrees: manifest %q vs network %q", actionTransport, toolTransport))
		}
	}

	manifestPeers := make([]string, 0, len(doc.Peers))
	for _, peer := range doc.Peers {
		manifestPeers = append(manifestPeers, peer.ID)
	}
	networkPeers := make([]string, 0, len(def.Peers))
	for _, peer := range def.Peers {
		networkPeers = append(networkPeers, peer.ID)
	}
	sort.Strings(manifestPeers)
	sort.Strings(networkPeers)
	if strings.Join(manifestPeers, ",") != strings.Join(networkPeers, ",") {
		problems = append(problems, fmt.Sprintf(
			"peer ids disagree: manifest %v vs network %v", manifestPeers, networkPeers))
	}

	for _, required := range []string{doc.Network.NetworkDefinition, "/agent-manifest.json"} {
		if required == "" {
			continue
		}
		published := false
		for _, document := range doc.Cors.Documents {
			if document == required {
				published = true
			}
		}
		if !published {
			problems = append(problems, fmt.Sprintf("cors.documents must publish %s", required))
		}
	}

	if doc.Inference.BYOK.CredentialStorage != "memory_only" {
		problems = append(problems, `inference.byok.credential_storage must be "memory_only"`)
	}

	return problems
}

func readJSON(path string, target any) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	if err := json.Unmarshal(raw, target); err != nil {
		return fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	return nil
}

func checkManifest(staticDir string) []string {
	var problems []string
	path := filepath.Join(staticDir, "agent-manifest.json")
	raw, err := readRaw(path)
	if err != nil {
		return []string{err.Error()}
	}
	for _, key := range manifestKeys {
		if _, ok := raw[key]; !ok {
			problems = append(problems, fmt.Sprintf("agent-manifest.json missing %s", key))
		}
	}
	var m manifest
	if err := decode(path, &m); err != nil {
		return append(problems, err.Error())
	}
	if m.Network.FrontAgent == "" {
		problems = append(problems, "agent-manifest.json missing network.front_agent")
	}
	if m.Network.NetworkDefinition == "" {
		problems = append(problems, "agent-manifest.json missing network.network_definition")
	}
	if m.Cors.AllowOrigin != "*" {
		problems = append(problems, "agent-manifest.json must publish access_control_allow_origin=*")
	}
	return problems
}

func checkNetwork(staticDir string) []string {
	var problems []string
	path := filepath.Join(staticDir, "dalangs_network.json")
	var n network
	if err := decode(path, &n); err != nil {
		return []string{err.Error()}
	}

	seen := map[string]bool{}
	frontDeclared := false
	for _, a := range n.Agents {
		if seen[a.Name] {
			problems = append(problems, fmt.Sprintf("dalangs_network.json duplicate agent %q", a.Name))
		}
		seen[a.Name] = true
		if a.Name == n.FrontAgent {
			frontDeclared = true
		}
		if a.Name == "" {
			problems = append(problems, "dalangs_network.json has an unnamed agent")
			continue
		}
		if a.Instructions == "" {
			problems = append(problems, fmt.Sprintf("agent %s missing instructions", a.Name))
		}
		if len(a.InputSchema) == 0 {
			problems = append(problems, fmt.Sprintf("agent %s missing input_schema", a.Name))
		}
		if len(a.OutputSchema) == 0 {
			problems = append(problems, fmt.Sprintf("agent %s missing output_schema", a.Name))
		}
	}
	if !frontDeclared {
		problems = append(problems, "dalangs_network.json front_agent is not a declared agent")
	}
	if len(n.Resolution.Includes) > 0 {
		problems = append(problems, "dalangs_network.json must stay resolved (no includes)")
	}
	if len(n.Tools) == 0 {
		problems = append(problems, "dalangs_network.json declares no tools")
	}
	if n.SlyData.Policy != "deny_by_default" {
		problems = append(problems, "dalangs_network.json sly_data policy must be deny_by_default")
	}
	for _, field := range n.SlyData.Fields {
		if field.Scope == "" {
			problems = append(problems, fmt.Sprintf("sly_data field %q has no scope", field.Name))
		}
		lower := strings.ToLower(field.Name)
		for _, word := range credentialWords {
			if strings.Contains(lower, word) {
				problems = append(problems, fmt.Sprintf("sly_data field %q holds a credential; BYOK keys live in the inference adapter, never in sly_data", field.Name))
				break
			}
		}
	}
	return problems
}

func checkPresets(staticDir string) []string {
	var problems []string
	paths, err := filepath.Glob(filepath.Join(staticDir, "presets", "*.json"))
	if err != nil {
		return []string{fmt.Sprintf("presets: %v", err)}
	}
	for _, path := range paths {
		// Decode into the type the engine actually uses, so a preset that the
		// cost model cannot read fails here instead of at runtime.
		var c catalog.Catalog
		if err := decode(path, &c); err != nil {
			problems = append(problems, err.Error())
			continue
		}
		name := filepath.Base(path)
		if len(c.Tables) == 0 {
			problems = append(problems, fmt.Sprintf("%s: no tables", name))
		}
		for _, table := range c.Tables {
			if table.Name == "" {
				problems = append(problems, fmt.Sprintf("%s: table without a name", name))
				continue
			}
			if table.Rows <= 0 || len(table.Columns) == 0 {
				problems = append(problems, fmt.Sprintf("%s: table %s has no stats", name, table.Name))
			}
			if table.Rows > 100_000_000 {
				problems = append(problems, fmt.Sprintf("%s: table %s row count implausible", name, table.Name))
			}
			if table.PageSize <= 0 {
				problems = append(problems, fmt.Sprintf("%s: table %s has no pageSize", name, table.Name))
			}
			for _, column := range table.Columns {
				if column.Name == "" {
					problems = append(problems, fmt.Sprintf("%s: table %s has an unnamed column", name, table.Name))
					continue
				}
				if column.Distinct <= 0 {
					problems = append(problems, fmt.Sprintf("%s: column %s.%s has no distinct estimate", name, table.Name, column.Name))
				}
				if column.Distinct > table.Rows {
					problems = append(problems, fmt.Sprintf("%s: column %s.%s distinct exceeds rows", name, table.Name, column.Name))
				}
			}
			for _, index := range table.Indexes {
				if len(index.Columns) == 0 {
					problems = append(problems, fmt.Sprintf("%s: index %s has no columns", name, index.Name))
					continue
				}
				if index.Table != "" && index.Table != table.Name {
					problems = append(problems, fmt.Sprintf("%s: index %s declares a different table %s", name, index.Name, index.Table))
				}
				for _, column := range index.Columns {
					if _, ok := table.Column(column); !ok {
						problems = append(problems, fmt.Sprintf("%s: index %s references unknown column %s", name, index.Name, column))
					}
				}
			}
		}
	}
	return problems
}

func checkTelemetry(staticDir string) []string {
	var problems []string
	path := filepath.Join(staticDir, "telemetry.json")
	var tm telemetry
	if err := decode(path, &tm); err != nil {
		return []string{err.Error()}
	}

	declared := map[string]bool{}
	for _, metric := range tm.Metrics {
		if declared[metric.Name] {
			problems = append(problems, fmt.Sprintf("telemetry.json duplicate metric %q", metric.Name))
		}
		declared[metric.Name] = true
		for field, value := range map[string]string{
			"name": metric.Name, "unit": metric.Unit, "emitted_by": metric.EmittedBy, "phase": metric.Phase,
		} {
			if value == "" {
				problems = append(problems, fmt.Sprintf("telemetry.json metric %q missing %s", metric.Name, field))
			}
		}
		if !emitters[metric.EmittedBy] {
			problems = append(problems, fmt.Sprintf("telemetry.json metric %q has unknown emitter %q", metric.Name, metric.EmittedBy))
		}
		lower := strings.ToLower(metric.Name)
		for _, word := range credentialWords {
			if strings.Contains(lower, word) {
				problems = append(problems, fmt.Sprintf("telemetry.json metric %q names a credential; telemetry must not carry secrets", metric.Name))
				break
			}
		}
	}
	for _, core := range coreMetrics {
		if !declared[core] {
			problems = append(problems, fmt.Sprintf("telemetry.json missing core metric %s", core))
		}
	}
	if tm.Rules.Credentials == "" {
		problems = append(problems, "telemetry.json must state the credential rule")
	}
	return append(problems, checkTelemetryBridge(tm)...)
}

// checkTelemetryBridge keeps web/static/telemetry.json and rpc.Meta from drifting:
// every wasm_worker metric must exist on Meta, and a live response must carry a
// finite, non-negative value for each declared field.
func checkTelemetryBridge(tm telemetry) []string {
	var problems []string

	declared := map[string]bool{}
	typ := reflect.TypeOf(rpc.Meta{})
	for i := 0; i < typ.NumField(); i++ {
		name := strings.Split(typ.Field(i).Tag.Get("json"), ",")[0]
		declared[name] = true
	}
	for _, metric := range tm.Metrics {
		if metric.EmittedBy == "wasm_worker" && !declared[metric.Name] {
			problems = append(problems, fmt.Sprintf(
				"telemetry.json metric %s is emitted_by wasm_worker but rpc.Meta has no field for it", metric.Name))
		}
	}

	probe := rpc.Handle(`{"id":"contract-probe","method":"parseCatalog","params":{"format":"csv","table":"probe","content":"a\n1\n"}}`)
	var resp rpc.Response
	if err := json.Unmarshal([]byte(probe), &resp); err != nil {
		return append(problems, fmt.Sprintf("rpc meta probe: %v", err))
	}
	if resp.Meta == nil {
		return append(problems, "rpc responses carry no meta block")
	}
	body, err := json.Marshal(resp.Meta)
	if err != nil {
		return append(problems, fmt.Sprintf("rpc meta encode: %v", err))
	}
	var values map[string]float64
	if err := json.Unmarshal(body, &values); err != nil {
		return append(problems, fmt.Sprintf("rpc meta decode: %v", err))
	}
	for name := range declared {
		value, ok := values[name]
		if !ok {
			problems = append(problems, fmt.Sprintf("rpc.Meta field %s is missing from the response", name))
			continue
		}
		if math.IsNaN(value) || math.IsInf(value, 0) || value < 0 {
			problems = append(problems, fmt.Sprintf("rpc.Meta field %s is not a valid metric: %v", name, value))
		}
	}
	return problems
}

func checkOpenAPI(rootDir string) []string {
	path := filepath.Join(rootDir, "contracts", "openapi.yaml")
	body, err := os.ReadFile(path)
	if err != nil {
		return []string{fmt.Sprintf("contracts/openapi.yaml: %v", err)}
	}
	if !strings.HasPrefix(string(body), "openapi: 3.") {
		return []string{"contracts/openapi.yaml must start with an openapi 3.x version"}
	}
	return nil
}

// checkHygiene catches developer-machine paths leaking into published files.
func checkHygiene(staticDir string) []string {
	var problems []string
	err := filepath.WalkDir(staticDir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".json") {
			return err
		}
		body, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		text := string(body)
		rel, _ := filepath.Rel(filepath.Dir(staticDir), path)
		if strings.Contains(text, "/home/") {
			problems = append(problems, fmt.Sprintf("%s: absolute local path leaked", rel))
		}
		if strings.Contains(text, "file://") {
			problems = append(problems, fmt.Sprintf("%s: file:// URL leaked", rel))
		}
		return nil
	})
	if err != nil {
		problems = append(problems, fmt.Sprintf("web/static/: %v", err))
	}
	return problems
}

func readRaw(path string) (map[string]json.RawMessage, error) {
	body, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	return raw, nil
}

func decode(path string, dst any) error {
	body, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	if err := json.Unmarshal(body, dst); err != nil {
		return fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	return nil
}
