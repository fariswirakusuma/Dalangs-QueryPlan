// Package contracts validates the published JSON contracts under web/static/.
//
// It lives in Go on purpose: the repo's only runtime languages are Go, JS and
// bash, so contract checks must not need a Python toolchain in CI or on a
// contributor machine. The checks run both from `go test ./...` and from
// scripts/verify.sh.
package contracts

import (
	"encoding/json"
)

// coreMetrics must exist in web/static/telemetry.json: they are the numbers the
// competition brief asks the panel to prove.
var coreMetrics = []string{
	"wasm_exec_duration_ms",
	"js_wasm_bridge_overhead_ms",
	"wasm_linear_memory_pages",
	"agent_loop_total_ms",
	"batch_statements_count",
	"plan_summary_bytes",
	"operation_outcome_status",
}

var emitters = map[string]bool{"wasm_worker": true, "runtime": true, "ui": true}

// credentialWords keeps secrets out of telemetry names.
var credentialWords = []string{"key", "secret", "password", "credential", "apikey"}

var manifestKeys = []string{"manifest_version", "network", "execution", "peers"}

type manifestNetwork struct {
	Name              string `json:"name"`
	FrontAgent        string `json:"front_agent"`
	NetworkDefinition string `json:"network_definition"`
}

type manifest struct {
	Network struct {
		Name              string `json:"name"`
		FrontAgent        string `json:"front_agent"`
		NetworkDefinition string `json:"network_definition"`
	} `json:"network"`
	Networks  []manifestNetwork `json:"networks"`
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
		ModelPolicy struct {
			ToolCalling       bool     `json:"tool_calling"`
			MinContextTokens  int      `json:"min_context_tokens"`
			SupportedModels   []string `json:"supported_models"`
			ToolCallingModels []string `json:"tool_calling_models"`
		} `json:"model_policy"`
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
	Description  string          `json:"description"`
	Instructions string          `json:"instructions"`
	InputSchema  json.RawMessage `json:"input_schema"`
	OutputSchema json.RawMessage `json:"output_schema"`
}

type network struct {
	FrontAgent string  `json:"front_agent"`
	Tools      []agent `json:"tools"`
	Actions    []struct {
		Name      string `json:"name"`
		Artifact  string `json:"artifact"`
		Transport string `json:"transport"`
	} `json:"actions"`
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
