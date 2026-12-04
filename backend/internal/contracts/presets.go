package contracts

import (
	"fmt"
	"path/filepath"

	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/catalog"
)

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
			if table.Rows > 2_000_000_000 {
				// Go's wasm target is 32-bit: a row count above max int32 would
				// overflow when the module decodes the preset.
				problems = append(problems, fmt.Sprintf("%s: table %s row count exceeds the 32-bit wasm limit", name, table.Name))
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
