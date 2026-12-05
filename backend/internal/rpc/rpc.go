// Package rpc implements the JSON-RPC envelope the browser posts to
// dalangs_cost.wasm: {id, method, params} -> {id, result, error, meta}.
//
// It deliberately has no syscall/js dependency, so the protocol is testable on
// any host while cmd/wasm stays a thin browser shim.
package rpc

import (
	"bytes"
	"encoding/json"
	"fmt"
	"runtime"
	"strings"
	"time"

	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/batch"
	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/catalog"
	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/cost"
	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/planner"
	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/sqlparse"
)

const (
	MethodParseCatalog   = "parseCatalog"
	MethodCompileSQL     = "compileSql"
	MethodComputePlan    = "computePlan"
	MethodAnalyzeBatch   = "analyzeBatch"
	MethodDetectDialect  = "detectDialect"
	MethodClassifyScript = "classifyScript"
)

// MaxPayloadBytes bounds the whole envelope before it is parsed, so a huge
// request is rejected before it allocates inside the visitor's browser tab.
const MaxPayloadBytes = 512 * 1024

// MaxBatchPayloadBytes leaves room for the 5 MiB SQL budget plus the session
// catalog that travels with the statements.
const MaxBatchPayloadBytes = 8 << 20

type Request struct {
	ID     string          `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params,omitempty"`
}

// Meta carries the metrics static/telemetry.json declares as emitted_by
// wasm_worker. Emitting them from the module itself is what keeps the published
// contract and the artifact from drifting apart.
type Meta struct {
	WasmExecDurationMS    float64 `json:"wasm_exec_duration_ms"`
	WasmLinearMemoryPages int64   `json:"wasm_linear_memory_pages"`
	WasmHeapAllocBytes    uint64  `json:"wasm_heap_alloc_bytes"`
	WasmGCPauseMS         float64 `json:"wasm_gc_pause_ms"`
	// Go runtime internals: evidence that the module is a real runtime, not a
	// single function call. wasm_cold_boot_ms is measured by the worker and
	// injected before posting, so Go always reports 0 here.
	WasmColdBootMS   float64 `json:"wasm_cold_boot_ms"`
	WasmParseLowerMS float64 `json:"wasm_parse_lower_ms"`
	WasmCostSolveMS  float64 `json:"wasm_cost_solve_ms"`
	GoHeapInuseBytes uint64  `json:"go_heap_inuse_bytes"`
	GoGCCycles       uint64  `json:"go_gc_cycles"`
	GoGoroutines     int64   `json:"go_goroutines"`
	// Batch metrics stay next to the module timings so telemetry.json can
	// declare them wasm_worker-emitted without a second channel.
	BatchStatementsCount int `json:"batch_statements_count"`
	PlanSummaryBytes     int `json:"plan_summary_bytes"`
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

type compileParams struct {
	SQL     string          `json:"sql"`
	Catalog catalog.Catalog `json:"catalog"`
}

type planParams struct {
	Catalog catalog.Catalog `json:"catalog"`
	// SQL is compiled through Lex -> Parse -> Lower. Query stays available for
	// callers that already hold a plan spec; it accepts either a PlanSpec
	// object or a SQL string, so a model that sends raw SQL never breaks the
	// unmarshal.
	SQL        string          `json:"sql,omitempty"`
	Query      json.RawMessage `json:"query,omitempty"`
	Candidates []catalog.Index `json:"candidates,omitempty"`
	// Dialect is the UI override: "auto"/"" lets the detector decide.
	Dialect string `json:"dialect,omitempty"`
}

type detectParams struct {
	SQL     string          `json:"sql,omitempty"`
	DDL     string          `json:"ddl,omitempty"`
	Dialect string          `json:"dialect,omitempty"`
	Catalog catalog.Catalog `json:"catalog,omitempty"`
}

type classifyParams struct {
	SQL string `json:"sql"`
}

// dispatchTiming carries phase durations from dispatch back to readMeta without
// touching package state, so Handle stays safe to call concurrently.
type dispatchTiming struct {
	parseLowerMS    float64
	costSolveMS     float64
	batchStatements int
	summaryBytes    int
}

// Handle maps one raw request string to one raw response string. One string in,
// one string out keeps the JS/Wasm bridge overhead measurable and low.
func Handle(payload string) string {
	var before runtime.MemStats
	runtime.ReadMemStats(&before)
	// Start after the snapshot: sampling memory must not inflate the number it reports.
	started := time.Now()

	timing := &dispatchTiming{}
	resp := Response{}
	switch {
	case payload == "":
		resp.Error = "missing request"
	case len(payload) > MaxPayloadBytes && !isBatch(payload):
		resp.Error = "payload exceeds 512 KiB"
	case len(payload) > MaxBatchPayloadBytes:
		resp.Error = "payload exceeds 8 MiB"
	default:
		var req Request
		if err := json.Unmarshal([]byte(payload), &req); err != nil {
			var partial struct {
				ID string `json:"id"`
			}
			_ = json.Unmarshal([]byte(payload), &partial)
			resp.ID = partial.ID
			resp.Error = "invalid request: " + err.Error()
		} else {
			resp.ID = req.ID
			result, err := dispatch(req, timing)
			if err != nil {
				resp.Error = err.Error()
			} else {
				resp.Result = result
			}
		}
	}
	resp.Meta = readMeta(time.Since(started), &before, timing)
	return encode(resp)
}

// readMeta samples the runtime twice per call: the GC pause is reported as a
// delta so a call without collection reports 0 instead of a lifetime total.
func readMeta(elapsed time.Duration, before *runtime.MemStats, timing *dispatchTiming) *Meta {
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
		// Cold boot is measured by the worker and injected before posting, so Go
		// always reports 0 here; the field exists so the contract stays complete.
		WasmColdBootMS:   0,
		WasmParseLowerMS: timing.parseLowerMS,
		WasmCostSolveMS:  timing.costSolveMS,
		GoHeapInuseBytes: after.HeapInuse,
		GoGCCycles:       uint64(after.NumGC - before.NumGC),
		GoGoroutines:     int64(runtime.NumGoroutine()),

		BatchStatementsCount: timing.batchStatements,
		PlanSummaryBytes:     timing.summaryBytes,
	}
}

func dispatch(req Request, timing *dispatchTiming) (any, error) {
	switch req.Method {
	case MethodParseCatalog:
		var p parseParams
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, fmt.Errorf("invalid params: %w", err)
		}
		return catalog.Parse(p.Format, p.Table, []byte(p.Content))
	case MethodCompileSQL:
		var p compileParams
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, fmt.Errorf("invalid params: %w", err)
		}
		started := time.Now()
		spec, err := sqlparse.Compile(p.SQL, p.Catalog)
		timing.parseLowerMS = float64(time.Since(started).Nanoseconds()) / 1e6
		if err != nil {
			return nil, err
		}
		return spec, nil
	case MethodAnalyzeBatch:
		var p batch.Request
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, fmt.Errorf("invalid params: %w", err)
		}
		result, trace, err := batch.Analyze(p)
		timing.parseLowerMS += trace.ParseMS
		timing.costSolveMS += trace.CostMS
		timing.batchStatements = trace.Statements
		timing.summaryBytes = trace.SummaryBytes
		if err != nil {
			return nil, err
		}
		return result, nil
	case MethodComputePlan:
		var p planParams
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, fmt.Errorf("invalid params: %w", err)
		}
		spec := cost.PlanSpec{}
		var features []string
		dialectInfo := planner.DetectDialect("", "", p.Dialect)
		var result *cost.Result
		trimmedQuery := bytes.TrimSpace(p.Query)
		if len(trimmedQuery) > 0 && !bytes.Equal(trimmedQuery, []byte("null")) {
			// A string is raw SQL that still needs compiling; an object is an
			// already-lowered PlanSpec. Accepting both keeps a stray string from
			// breaking the unmarshal.
			var asSQL string
			if err := json.Unmarshal(trimmedQuery, &asSQL); err == nil {
				if strings.TrimSpace(p.SQL) == "" {
					p.SQL = asSQL
				}
			} else {
				if err := json.Unmarshal(trimmedQuery, &spec); err != nil {
					return nil, fmt.Errorf("invalid params: query must be a SQL string or a plan spec: %w", err)
				}
			}
		}
		if strings.TrimSpace(p.SQL) != "" {
			if inner, ok := stripExplainPrefix(p.SQL); ok {
				p.SQL = inner
			}
			if kind, effect, kerr := batch.ClassifyStatement(p.SQL); kerr == nil && kind != "select" {
				// Non-SELECT statements are simulated, never executed. This keeps
				// Compute Plan usable for DML/DDL and avoids "expected SELECT".
				return simulateNonSelect(p.SQL, kind, effect, p.Catalog, p.Dialect), nil
			}
			started := time.Now()
			lowered, compileErr := sqlparse.Compile(p.SQL, p.Catalog)
			timing.parseLowerMS = float64(time.Since(started).Nanoseconds()) / 1e6
			analysis, aerr := planner.Analyze(p.SQL, p.Catalog, planner.Options{
				MaxRelations: 32,
				MaxDepth:     16,
				Dialect:      p.Dialect,
			})
			usePlanner := func() {
				features = analysis.Features
				dialectInfo = analysis.Dialect
				timing.costSolveMS = analysis.PlanMS
				root := analysis.Root
				result = &cost.Result{
					Before:   cost.Plan{Root: root, Total: analysis.Total},
					After:    cost.Plan{Root: root, Total: analysis.Total},
					Spec:     analysis.Spec,
					PlanTree: &cost.PlanTreeResult{Baseline: root, Projected: root},
				}
			}
			switch {
			case compileErr != nil:
				if aerr != nil {
					// Both failed: the analyzer error carries the real
					// table/column/parse reason, so it wins.
					return nil, aerr
				}
				if hasSetOp(analysis.Features) {
					// A set operation that analyzes still reports the positioned
					// single-block error from Compile.
					return nil, compileErr
				}
				// Aggregations, CTEs and expressions lower through the DAG planner.
				usePlanner()
			case aerr == nil && !analysis.Projectable:
				// The single-block lowering succeeded, but the block carries an
				// aggregate/CTE/expression: the DAG plan is the real shape.
				usePlanner()
			default:
				spec = lowered
				if aerr == nil {
					features = analysis.Features
					dialectInfo = analysis.Dialect
				}
			}
		}
		if result == nil {
			if strings.TrimSpace(spec.Table) == "" {
				return nil, fmt.Errorf("invalid params: query.table or sql is required")
			}
			started := time.Now()
			projected, err := cost.ProjectProfile(p.Catalog, spec, p.Candidates, dialectInfo.Name)
			timing.costSolveMS += float64(time.Since(started).Nanoseconds()) / 1e6
			if err != nil {
				return nil, err
			}
			result = &projected
		}
		result.DetectedDialect = dialectInfo.Name
		result.DialectConfidence = dialectInfo.Confidence
		result.DialectCues = dialectInfo.Cues
		result.Features = features
		rows, writes := tableStats(p.Catalog, result.Spec.Table)
		result.WriteRatePerSec = writes
		accepted, bestReduction, bestWrite := cost.AcceptedCandidates(result.Candidates)
		result.BottleneckKind, result.BottleneckDetail = planner.ClassifyBottleneck(planner.Workload{
			Dialect:          dialectInfo.Name,
			Sql:              p.SQL,
			Features:         features,
			Table:            result.Spec.Table,
			FilterColumn:     result.Spec.FilterColumn,
			RowCount:         rows,
			WriteRatePerSec:  writes,
			CandidateCount:   accepted,
			BestReductionPct: bestReduction,
			BestWritePct:     bestWrite,
			Pages:            result.Before.Root.Pages,
			UsesIndex:        cost.UsesIndexScan(result.Before.Root),
		})
		return result, nil
	case MethodDetectDialect:
		var p detectParams
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, fmt.Errorf("invalid params: %w", err)
		}
		ddl := p.DDL
		if types := planner.TypeText(p.Catalog, nil); types != "" {
			ddl += " " + types
		}
		return planner.DetectDialect(p.SQL, ddl, p.Dialect), nil
	case MethodClassifyScript:
		var p classifyParams
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, fmt.Errorf("invalid params: %w", err)
		}
		return batch.ClassifyScript(p.SQL), nil
	default:
		return nil, fmt.Errorf("unknown method %q", req.Method)
	}
}

// isBatch peeks the method so only analyzeBatch may carry the larger envelope.
func isBatch(payload string) bool {
	var head struct {
		Method string `json:"method"`
	}
	return json.Unmarshal([]byte(payload), &head) == nil && head.Method == MethodAnalyzeBatch
}

func encode(r Response) string {
	b, err := json.Marshal(r)
	if err != nil {
		return `{"error":"encode failed"}`
	}
	return string(b)
}

func tableStats(cat catalog.Catalog, name string) (rows, writeRate int) {
	if tbl, ok := cat.Table(name); ok {
		return tbl.Rows, tbl.WriteRatePerSec
	}
	return 0, 0
}

func hasSetOp(features []string) bool {
	for _, f := range features {
		if strings.HasPrefix(f, "setop:") {
			return true
		}
	}
	return false
}
