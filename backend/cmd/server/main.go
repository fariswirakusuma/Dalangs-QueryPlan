// Command server is the stateless inference proxy: no database, no session,
// no cost engine. It streams LLM responses and fails closed on unknown origins.
//
// All behaviour lives in internal/proxy so contracts/openapi.yaml can be pinned
// to a test; this file only reads the environment.
package main

import (
	"log"
	"os"
	"strconv"
	"strings"

	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/proxy"
)

func env(k, def string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return def
}

func envInt(k string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(k)); err == nil && v > 0 {
		return v
	}
	return def
}

func main() {
	app := proxy.New(proxy.Config{
		UpstreamURL:    env("UPSTREAM_URL", "https://api.openai.com/v1/chat/completions"),
		UpstreamKey:    env("UPSTREAM_KEY", ""), // dev default: unset, so the route stays closed
		UpstreamModel:  env("UPSTREAM_MODEL", "gpt-4o-mini"),
		AllowedOrigins: strings.Split(env("ALLOWED_ORIGINS", "http://localhost:5173,http://localhost:5174"), ","),
		MaxBodyBytes:   envInt("MAX_BODY_BYTES", 1<<20),
		RateLimitRPM:   envInt("RATE_LIMIT_RPM", 30),
	})
	log.Fatal(app.Listen(":" + env("PORT", "8080")))
}
