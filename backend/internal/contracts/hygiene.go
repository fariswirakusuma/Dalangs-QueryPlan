package contracts

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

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
