package contracts

import (
	"fmt"
	"path/filepath"
	"strings"
)

func checkNetwork(staticDir string) []string {
	var problems []string
	path := filepath.Join(staticDir, "dalangs_network.json")
	var n network
	if err := decode(path, &n); err != nil {
		return []string{err.Error()}
	}

	seen := map[string]bool{}
	frontDeclared := false
	for _, a := range n.Tools {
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
		if a.Description == "" {
			problems = append(problems, fmt.Sprintf("agent %s missing description", a.Name))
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
	if len(n.Actions) == 0 {
		problems = append(problems, "dalangs_network.json declares no actions")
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
