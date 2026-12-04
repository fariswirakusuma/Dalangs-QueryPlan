package contracts

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// The batch ABI is published as JSON Schema, so a rename in Go or TS that
// forgets the contract must fail here before a client sees it.
func TestBatchSchemasArePublished(t *testing.T) {
	cases := []struct {
		path     string
		required []string
	}{
		{"schemas/batch-request.schema.json", []string{"databases", "statements"}},
		{"schemas/plan-summary.schema.json", []string{"statement", "plan", "cost"}},
	}
	for _, tc := range cases {
		body, err := os.ReadFile(filepath.Join(repoRoot(t), "web", "static", tc.path))
		if err != nil {
			t.Fatalf("%s: %v", tc.path, err)
		}
		var doc struct {
			Required   []string                   `json:"required"`
			Properties map[string]json.RawMessage `json:"properties"`
			Defs       map[string]json.RawMessage `json:"$defs"`
		}
		if err := json.Unmarshal(body, &doc); err != nil {
			t.Fatalf("%s is not JSON: %v", tc.path, err)
		}
		for _, name := range tc.required {
			found := false
			for _, got := range doc.Required {
				if got == name {
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("%s does not require %q", tc.path, name)
			}
		}
		if len(doc.Properties) == 0 {
			t.Fatalf("%s declares no properties", tc.path)
		}
		for _, name := range []string{"database", "schema", "table", "statement"} {
			if _, ok := doc.Defs[name]; !ok && tc.path == "schemas/batch-request.schema.json" {
				t.Fatalf("%s is missing $defs.%s", tc.path, name)
			}
		}
	}
}
