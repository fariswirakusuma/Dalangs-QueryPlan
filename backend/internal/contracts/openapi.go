package contracts

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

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
