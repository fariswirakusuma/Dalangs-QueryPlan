//go:build js && wasm

// Command wasm exposes the deterministic cost engine to the browser as a
// JSON-RPC envelope: {id, method, params} -> {id, result, error}.
package main

import (
	"encoding/json"
	"fmt"
	"syscall/js"

	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/catalog"
	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/cost"
)

type request struct {
	ID     string          `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params,omitempty"`
}

type response struct {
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

func main() {
	js.Global().Set("dalangsCall", js.FuncOf(call))
	select {}
}

// call(payload: string) -> string. One string in, one string out keeps the
// JS/Wasm bridge overhead measurable and low.
func call(_ js.Value, args []js.Value) any {
	if len(args) == 0 {
		return reply(response{Error: "missing request"})
	}
	var req request
	if err := json.Unmarshal([]byte(args[0].String()), &req); err != nil {
		return reply(response{Error: "invalid request: " + err.Error()})
	}

	var (
		result any
		err    error
	)
	switch req.Method {
	case "parseCatalog":
		var p parseParams
		if err = json.Unmarshal(req.Params, &p); err == nil {
			result, err = catalog.Parse(p.Format, p.Table, []byte(p.Content))
		}
	case "computePlan":
		var p planParams
		if err = json.Unmarshal(req.Params, &p); err == nil {
			result, err = cost.Project(p.Catalog, p.Query, p.Candidates)
		}
	default:
		err = fmt.Errorf("unknown method %q", req.Method)
	}

	resp := response{ID: req.ID}
	if err != nil {
		resp.Error = err.Error()
	} else {
		resp.Result = result
	}
	return reply(resp)
}

func reply(r response) string {
	b, err := json.Marshal(r)
	if err != nil {
		return `{"error":"encode failed"}`
	}
	return string(b)
}
