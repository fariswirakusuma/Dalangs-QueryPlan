package contracts

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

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

// checkDeployCORS proves the published contracts stay readable cross-origin on
// Vercel. The competition validator and peer sites fetch them without the app's
// help, so a document with no Access-Control-Allow-Origin rule fails closed in
// production while every local test still passes.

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
