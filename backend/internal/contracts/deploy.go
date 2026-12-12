package contracts

import (
	"fmt"
	"os"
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
	problems := checkVercelCORS(rootDir)
	problems = append(problems, checkNginxCORS(rootDir)...)
	return problems
}

func checkVercelCORS(rootDir string) []string {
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

// nginxLocation is the part of a location block the CORS gate reads: its match
// pattern and the Access-Control-Allow-Origin values it adds.
type nginxLocation struct {
	modifier string
	pattern  string
	origins  []string
}

// checkNginxCORS is the container half of the same gate. The Vercel headers do
// not exist in the docker-compose stack, so nginx must carry its own rule for
// every document the manifest publishes. Deleting one location's add_header
// silently breaks cross-origin discovery there, which no browser test sees
// because the app itself is same-origin.
func checkNginxCORS(rootDir string) []string {
	raw, err := os.ReadFile(filepath.Join(rootDir, "deploy", "nginx.conf"))
	if err != nil {
		return []string{fmt.Sprintf("deploy/nginx.conf: %v", err)}
	}
	var doc manifest
	if err := readJSON(filepath.Join(rootDir, "web", "static", "agent-manifest.json"), &doc); err != nil {
		return []string{fmt.Sprintf("agent-manifest.json: %v", err)}
	}
	locations := parseNginxLocations(string(raw))
	var problems []string
	for _, document := range doc.Cors.Documents {
		if !nginxCovers(locations, document) {
			problems = append(problems, fmt.Sprintf("deploy/nginx.conf: %s is published but no location sets Access-Control-Allow-Origin for it", document))
		}
	}
	return problems
}

// parseNginxLocations reads `location [modifier] pattern { ... }` blocks and the
// add_header lines inside each. It is line-based on purpose: the repo's config
// uses no brace-carrying regex, and a full nginx parser would be a dependency.
func parseNginxLocations(conf string) []nginxLocation {
	lines := strings.Split(conf, "\n")
	var locations []nginxLocation
	for i := 0; i < len(lines); i++ {
		fields := strings.Fields(strings.TrimSpace(lines[i]))
		if len(fields) < 2 || fields[0] != "location" {
			continue
		}
		loc := nginxLocation{pattern: fields[1]}
		if len(fields) >= 3 && (fields[1] == "=" || fields[1] == "~" || fields[1] == "~*" || fields[1] == "^~") {
			loc.modifier, loc.pattern = fields[1], fields[2]
		}
		depth, opened := 0, false
		for j := i; j < len(lines); j++ {
			depth += strings.Count(lines[j], "{") - strings.Count(lines[j], "}")
			if !opened && strings.Contains(lines[j], "{") {
				opened = true
			}
			text := strings.TrimSpace(lines[j])
			if strings.HasPrefix(text, "add_header ") {
				if header := strings.Fields(text); len(header) >= 3 && strings.EqualFold(header[1], "Access-Control-Allow-Origin") {
					loc.origins = append(loc.origins, strings.Trim(header[2], `";`))
				}
			}
			if opened && depth <= 0 {
				break
			}
		}
		locations = append(locations, loc)
	}
	return locations
}

func nginxCovers(locations []nginxLocation, document string) bool {
	for _, loc := range locations {
		if !loc.matches(document) {
			continue
		}
		for _, origin := range loc.origins {
			if origin == "*" {
				return true
			}
		}
	}
	return false
}

func (l nginxLocation) matches(document string) bool {
	switch l.modifier {
	case "=":
		return document == l.pattern
	case "~", "~*":
		matched, err := regexp.MatchString(l.pattern, document)
		return err == nil && matched
	}
	return strings.HasPrefix(document, l.pattern)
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
