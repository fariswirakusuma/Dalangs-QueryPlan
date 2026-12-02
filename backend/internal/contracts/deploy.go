package contracts

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
)

type vercelConfig struct {
	Headers []struct {
		Source  string `json:"source"`
		Headers []struct {
			Key   string `json:"key"`
			Value string `json:"value"`
		} `json:"headers"`
	} `json:"headers"`
}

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
