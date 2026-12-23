package contracts

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
)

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
	seenNetworks := map[string]bool{}
	for _, network := range m.Networks {
		if network.Name == "" || network.FrontAgent == "" || network.NetworkDefinition == "" {
			problems = append(problems, "agent-manifest.json networks entries need name, front_agent, and network_definition")
			continue
		}
		if seenNetworks[network.Name] {
			problems = append(problems, fmt.Sprintf("agent-manifest.json declares network %q twice", network.Name))
		}
		seenNetworks[network.Name] = true
		if !strings.HasPrefix(network.NetworkDefinition, "/") {
			problems = append(problems, fmt.Sprintf("network %s definition must be an absolute path", network.Name))
		}
	}
	if len(m.Networks) > 0 && m.Network.Name != "" && !seenNetworks[m.Network.Name] {
		problems = append(problems, fmt.Sprintf("agent-manifest.json default network %q is not listed in networks", m.Network.Name))
	}
	return problems
}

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

	for _, key := range []string{"max_delegation_depth", "max_agent_invocations", "max_turns", "max_remote_calls", "max_run_ms"} {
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
	for _, tool := range def.Actions {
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

	requiredDocuments := []string{doc.Network.NetworkDefinition, "/agent-manifest.json"}
	for _, entry := range doc.Networks {
		requiredDocuments = append(requiredDocuments, entry.NetworkDefinition)
		path := filepath.Join(staticDir, strings.TrimPrefix(entry.NetworkDefinition, "/"))
		var extra network
		if err := readJSON(path, &extra); err != nil {
			problems = append(problems, fmt.Sprintf("network %s definition unreadable: %v", entry.Name, err))
			continue
		}
		if extra.FrontAgent != entry.FrontAgent {
			problems = append(problems, fmt.Sprintf(
				"network %s front_agent disagrees: manifest %q vs definition %q", entry.Name, entry.FrontAgent, extra.FrontAgent))
		}
		if len(extra.Tools) == 0 || len(extra.Actions) == 0 || extra.SlyData.Policy != "deny_by_default" || len(extra.Resolution.Includes) > 0 {
			problems = append(problems, fmt.Sprintf(
				"network %s definition must have tools, actions, resolved includes, and deny_by_default sly_data", entry.Name))
		}
		for key, value := range doc.Execution.Limits {
			if extra.Limits[key] != 0 && extra.Limits[key] != value {
				problems = append(problems, fmt.Sprintf(
					"network %s limit %s disagrees: manifest %d vs definition %d", entry.Name, key, value, extra.Limits[key]))
			}
		}
	}
	for _, required := range requiredDocuments {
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

	if doc.Inference.BYOK.CredentialStorage != "memory_only" && doc.Inference.BYOK.CredentialStorage != "origin_scoped_local_storage" {
		problems = append(problems, "inference.byok.credential_storage must be memory_only or origin_scoped_local_storage")
	}
	if !doc.Inference.ModelPolicy.ToolCalling {
		problems = append(problems, "inference.model_policy.tool_calling must be true")
	}
	if doc.Inference.ModelPolicy.MinContextTokens <= 0 {
		problems = append(problems, "inference.model_policy.min_context_tokens must be positive")
	}
	if len(doc.Inference.ModelPolicy.SupportedModels) == 0 {
		problems = append(problems, "inference.model_policy.supported_models must not be empty")
	}
	for _, model := range doc.Inference.ModelPolicy.ToolCallingModels {
		if strings.Contains(model, "*") {
			problems = append(problems, fmt.Sprintf(
				"inference.model_policy.tool_calling_models must list exact verified ids, found wildcard %q", model))
		}
	}

	return problems
}
