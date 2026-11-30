// Package rpc implements the JSON-RPC envelope the browser posts to
// dalangs_cost.wasm: {id, method, params} -> {id, result, error}.
//
// It deliberately has no syscall/js dependency, so the protocol is testable on
// any host while cmd/wasm stays a thin browser shim.
package rpc

import (
	"encoding/json"
	"fmt"

	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/catalog"
	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/cost"
)

const (
	MethodParseCatalog = "parseCatalog"
	MethodComputePlan  = "computePlan"
)

// MaxPayloadBytes bounds the whole envelope before it is parsed, so a huge
// request is rejected before it allocates inside the visitor's browser tab.
const MaxPayloadBytes = 512 * 1024

type Request struct {
	ID     string          `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params,omitempty"`
}

type Response struct {
	ID     string `json:"id"`
	Result any    `json:"result,omitempty"`
	Error  string `json:"error,omitempty"`
}

type parseParams struct {
	Format  string `json:"format"`
	Table   string `json:"table,omitempty"`
	Content string `json:"content"`
}

type planParams struct {
	Catalog    catalog.Catalog `json:"catalog"`
	Query      cost.Query      `json:"query"`
	Candidates []catalog.Index `json:"candidates,omitempty"`
}

// Handle maps one raw request string to one raw response string. One string in,
// one string out keeps the JS/Wasm bridge overhead measurable and low.
func Handle(payload string) string {
	if payload == "" {
		return encode(Response{Error: "missing request"})
	}
	if len(payload) > MaxPayloadBytes {
		return encode(Response{Error: "payload exceeds 512 KiB"})
	}
	var req Request
	if err := json.Unmarshal([]byte(payload), &req); err != nil {
		return encode(Response{Error: "invalid request: " + err.Error()})
	}

	result, err := dispatch(req)
	resp := Response{ID: req.ID}
	if err != nil {
		resp.Error = err.Error()
	} else {
		resp.Result = result
	}
	return encode(resp)
}

func dispatch(req Request) (any, error) {
	switch req.Method {
	case MethodParseCatalog:
		var p parseParams
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, fmt.Errorf("invalid params: %w", err)
		}
		return catalog.Parse(p.Format, p.Table, []byte(p.Content))
	case MethodComputePlan:
		var p planParams
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, fmt.Errorf("invalid params: %w", err)
		}
		return cost.Project(p.Catalog, p.Query, p.Candidates)
	default:
		return nil, fmt.Errorf("unknown method %q", req.Method)
	}
}

func encode(r Response) string {
	b, err := json.Marshal(r)
	if err != nil {
		return `{"error":"encode failed"}`
	}
	return string(b)
}
