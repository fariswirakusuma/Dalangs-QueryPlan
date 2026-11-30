// Command server is the stateless inference proxy: no database, no session, no
// cost engine. It streams LLM responses and fails closed on unknown origins.
//
// All behaviour lives in internal/proxy so contracts/openapi.yaml can be pinned
// to a test; this file only wires the parsed environment to a listener.
package main

import (
	"fmt"
	"log"

	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/proxy"
)

func main() {
	cfg, err := proxy.FromEnv()
	if err != nil {
		log.Fatalf("dalangs-proxy: %v", err)
	}
	if err := proxy.New(cfg).Listen(fmt.Sprintf(":%d", cfg.Port)); err != nil {
		log.Fatalf("dalangs-proxy: %v", err)
	}
}
