// Package rpc implements the JSON-RPC envelope the browser posts to
// dalangs_cost.wasm: {id, method, params} -> {id, result, error, meta}.
//
// It deliberately has no syscall/js dependency, so the protocol is testable on
// any host while cmd/wasm stays a thin browser shim.
package rpc

import (
	"encoding/json"
	"fmt"
	"runtime"
	"strings"
	"time"

	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/catalog"
	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/cost"
	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/sqlparse"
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

// Meta carries the metrics web/static/telemetry.json declares as emitted_by
// wasm_worker. Emitting them from the module itself is what keeps the published
// contract and the artifact from drifting apart.
type Meta struct {
	WasmExecDurationMS    float64 `json:"wasm_exec_duration_ms"`
	WasmLinearMemoryPages int64   `json:"wasm_linear_memory_pages"`
	WasmHeapAllocBytes    uint64  `json:"wasm_heap_alloc_bytes"`
	WasmGCPauseMS         float64 `json:"wasm_gc_pause_ms"`
}

type Response struct {
	ID     string `json:"id"`
	Result any    `json:"result,omitempty"`
	Error  string `json:"error,omitempty"`
	Meta   *Meta  `json:"meta,omitempty"`
}

type parseParams struct {
	Format  string `json:"format"`
	Table   string `json:"table,omitempty"`
	Content string `json:"content"`
}

type planParams struct {
	Catalog catalog.Catalog `json:"catalog"`
	// SQL is compiled through Lex -> Parse -> Lower. Query stays available for
	// callers that already hold a plan spec.
	SQL        string          `json:"sql,omitempty"`
	Query      cost.PlanSpec   `json:"query,omitempty"`
	Candidates []catalog.Index `json:"candidates,omitempty"`
}

// Handle maps one raw request string to one raw response string. One string in,
// one string out keeps the JS/Wasm bridge overhead measurable and low.
func Handle(payload string) string {
	var before runtime.MemStats
	runtime.ReadMemStats(&before)
	// Start after the snapshot: sampling memory must not inflate the number it reports.
	started := time.Now()

	resp := Response{}
	switch {
	case payload == "":
		resp.Error = "missing request"
	case len(payload) > MaxPayloadBytes:
		resp.Error = "payload exceeds 512 KiB"
	default:
		var req Request
		if err := json.Unmarshal([]byte(payload), &req); err != nil {
			resp.Error = "invalid request: " + err.Error()
		} else {
			resp.ID = req.ID
			result, err := dispatch(req)
			if err != nil {
				resp.Error = err.Error()
			} else {
				resp.Result = result
			}
		}
	}
	resp.Meta = readMeta(time.Since(started), &before)
	return encode(resp)
}

// readMeta samples the runtime twice per call: the GC pause is reported as a
// delta so a call without collection reports 0 instead of a lifetime total.
func readMeta(elapsed time.Duration, before *runtime.MemStats) *Meta {
	var after runtime.MemStats
	runtime.ReadMemStats(&after)

	pauseMS := 0.0
	if after.PauseTotalNs >= before.PauseTotalNs {
		pauseMS = float64(after.PauseTotalNs-before.PauseTotalNs) / 1e6
	}
	return &Meta{
		WasmExecDurationMS: float64(elapsed.Nanoseconds()) / 1e6,
		// shortcut: the Go runtime does not expose the wasm linear memory size, so
		// Sys (bytes obtained from the host) is the closest deterministic proxy.
		WasmLinearMemoryPages: int64(after.Sys / (64 << 10)),
		WasmHeapAllocBytes:    after.HeapAlloc,
		WasmGCPauseMS:         pauseMS,
	}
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
		spec := p.Query
		if strings.TrimSpace(p.SQL) != "" {
			lowered, err := sqlparse.Compile(p.SQL, p.Catalog)
			if err != nil {
				return nil, err
			}
			spec = lowered
		}
		return cost.Project(p.Catalog, spec, p.Candidates)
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
