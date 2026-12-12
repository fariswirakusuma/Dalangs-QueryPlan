package rpc

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/catalog"
	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/cost"
)

func decode(t *testing.T, raw string) Response {
	t.Helper()
	var resp Response
	if err := json.Unmarshal([]byte(raw), &resp); err != nil {
		t.Fatalf("response is not json: %v (%s)", err, raw)
	}
	return resp
}

func call(t *testing.T, payload any) Response {
	t.Helper()
	b, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal request: %v", err)
	}
	return decode(t, Handle(string(b)))
}

func TestParseCatalogEchoesIDAndReturnsCatalog(t *testing.T) {
	resp := call(t, map[string]any{
		"id":     "req-1",
		"method": MethodParseCatalog,
		"params": map[string]any{"format": "csv", "table": "logs", "content": "id,level\n1,warn\n2,error\n3,warn\n"},
	})
	if resp.Error != "" {
		t.Fatalf("unexpected error: %s", resp.Error)
	}
	if resp.ID != "req-1" {
		t.Fatalf("id not echoed: %q", resp.ID)
	}
	b, _ := json.Marshal(resp.Result)
	var cat catalog.Catalog
	if err := json.Unmarshal(b, &cat); err != nil {
		t.Fatalf("result is not a catalog: %v", err)
	}
	if len(cat.Tables) != 1 || cat.Tables[0].Rows != 3 {
		t.Fatalf("unexpected catalog: %+v", cat)
	}
	if cat.Tables[0].Columns[1].Distinct != 2 {
		t.Fatalf("distinct not computed: %+v", cat.Tables[0].Columns)
	}
}

func TestComputePlanReturnsWhatIfResult(t *testing.T) {
	resp := call(t, map[string]any{
		"id":     "req-2",
		"method": MethodComputePlan,
		"params": map[string]any{
			"catalog": map[string]any{"tables": []any{map[string]any{
				"name": "orders", "rows": 1_000_000, "pageSize": 8192,
				"columns": []any{map[string]any{"name": "customer_id", "distinct": 250_000}},
				"indexes": []any{},
			}}},
			"query": map[string]any{"table": "orders", "filterColumn": "customer_id", "selectivity": 0.001},
		},
	})
	if resp.Error != "" {
		t.Fatalf("unexpected error: %s", resp.Error)
	}
	b, _ := json.Marshal(resp.Result)
	var out struct {
		Before       map[string]any `json:"before"`
		After        map[string]any `json:"after"`
		DeltaPercent float64        `json:"deltaPercent"`
		ExportSQL    string         `json:"exportSql"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("result shape: %v", err)
	}
	if out.DeltaPercent <= 0 || !strings.Contains(out.ExportSQL, "CREATE INDEX") {
		t.Fatalf("what-if not projected: %+v", out)
	}
}

func TestErrorsStayInEnvelope(t *testing.T) {
	cases := []struct{ name, payload, want string }{
		{"empty", "", "missing request"},
		{"not json", "{", "invalid request"},
		{"unknown method", `{"id":"x","method":"dropTables"}`, "unknown method"},
		{"bad params", `{"id":"x","method":"computePlan","params":"nope"}`, "invalid params"},
		{"missing query", `{"id":"x","method":"computePlan","params":{"catalog":{"tables":[]},"query":null}}`, "query.table or sql is required"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp := decode(t, Handle(tc.payload))
			if !strings.Contains(resp.Error, tc.want) {
				t.Fatalf("want error containing %q, got %q", tc.want, resp.Error)
			}
			if resp.Result != nil {
				t.Fatalf("error response must not carry a result")
			}
		})
	}
}

func TestOversizedPayloadIsRejectedBeforeParsing(t *testing.T) {
	resp := decode(t, Handle(`{"id":"big","method":"parseCatalog","params":{"pad":"`+strings.Repeat("a", MaxPayloadBytes)+`"}}`))
	if !strings.Contains(resp.Error, "512 KiB") {
		t.Fatalf("want payload cap error, got %q", resp.Error)
	}
}

func TestComputePlanPayloadCapAllowsLargeCatalog(t *testing.T) {
	resp := call(t, map[string]any{
		"id": "big-plan", "method": MethodComputePlan,
		"params": map[string]any{
			"catalog": shopCatalog(),
			// The padding rides inside the plan spec: params are decoded with
			// DisallowUnknownFields, so an unknown top-level key is rejected.
			"query": map[string]any{
				"table": "orders", "filterColumn": "customer_id", "selectivity": 0.001,
				"pad": strings.Repeat("a", 600*1024),
			},
		},
	})
	if resp.Error != "" {
		t.Fatalf("600 KiB computePlan rejected by envelope cap: %s", resp.Error)
	}
	if resp.Result == nil {
		t.Fatal("600 KiB computePlan returned no result")
	}

	oversized := decode(t, Handle(`{"id":"big-plan-2","method":"computePlan","params":{"pad":"`+strings.Repeat("a", MaxPlanPayloadBytes)+`"}}`))
	if !strings.Contains(oversized.Error, "8 MiB") {
		t.Fatalf("want 8 MiB cap error, got %q", oversized.Error)
	}
}

func TestOversizedCatalogIsRejectedNotBuffered(t *testing.T) {
	resp := call(t, map[string]any{
		"id":     "req-3",
		"method": MethodParseCatalog,
		"params": map[string]any{"format": "sql", "content": strings.Repeat("a", catalog.MaxInputBytes+1)},
	})
	if !strings.Contains(resp.Error, "512 KiB") {
		t.Fatalf("want size cap error, got %q", resp.Error)
	}
}

// TestHandleHoldsNoSharedState documents why the wasm worker needs no mutex: the
// engine keeps no package-level mutable state, so a single-threaded worker
// cannot race. A future shared cache would fail here under -race.
func TestHandleHoldsNoSharedState(t *testing.T) {
	const workers = 64
	var wg sync.WaitGroup
	failures := make(chan string, workers)

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			id := fmt.Sprintf("req-%d", i)
			payload, err := json.Marshal(map[string]any{
				"id":     id,
				"method": MethodParseCatalog,
				"params": map[string]any{"format": "csv", "table": "t", "content": "a\n1\n2\n"},
			})
			if err != nil {
				failures <- fmt.Sprintf("marshal %s: %v", id, err)
				return
			}
			var resp Response
			if err := json.Unmarshal([]byte(Handle(string(payload))), &resp); err != nil {
				failures <- fmt.Sprintf("decode %s: %v", id, err)
				return
			}
			if resp.ID != id || resp.Error != "" {
				failures <- fmt.Sprintf("%s: id=%q err=%q", id, resp.ID, resp.Error)
			}
		}(i)
	}
	wg.Wait()
	close(failures)

	for failure := range failures {
		t.Error(failure)
	}
}

func TestMetaCarriesEveryWasmWorkerMetric(t *testing.T) {
	resp := call(t, map[string]any{
		"id":     "meta-1",
		"method": MethodParseCatalog,
		"params": map[string]any{"format": "csv", "table": "t", "content": "a\n1\n2\n"},
	})
	if resp.Meta == nil {
		t.Fatal("response carries no meta: telemetry contract declares wasm_worker metrics")
	}
	if resp.Meta.WasmExecDurationMS < 0 {
		t.Fatalf("negative duration: %v", resp.Meta.WasmExecDurationMS)
	}
	if resp.Meta.WasmLinearMemoryPages <= 0 {
		t.Fatalf("linear memory pages not reported: %d", resp.Meta.WasmLinearMemoryPages)
	}
	if resp.Meta.WasmHeapAllocBytes == 0 {
		t.Fatalf("heap alloc not reported: %d", resp.Meta.WasmHeapAllocBytes)
	}
	if resp.Meta.WasmGCPauseMS < 0 {
		t.Fatalf("negative gc pause: %v", resp.Meta.WasmGCPauseMS)
	}
}

func TestMetaIsAttachedToFailuresToo(t *testing.T) {
	resp := call(t, map[string]any{"id": "meta-2", "method": "nope"})
	if resp.Error == "" {
		t.Fatal("expected an error")
	}
	if resp.Meta == nil {
		t.Fatal("failed calls must still report telemetry")
	}
}

func shopCatalog() map[string]any {
	return map[string]any{"tables": []any{
		map[string]any{
			"name": "orders", "rows": 1_000_000, "pageSize": 8192,
			"columns": []any{
				map[string]any{"name": "id", "distinct": 1_000_000, "indexed": true},
				map[string]any{"name": "customer_id", "distinct": 250_000},
			},
			"indexes": []any{},
		},
		map[string]any{
			"name": "customers", "rows": 500_000, "pageSize": 8192,
			"columns": []any{
				map[string]any{"name": "id", "distinct": 500_000, "indexed": true},
				map[string]any{"name": "country", "distinct": 40},
			},
			"indexes": []any{},
		},
	}}
}

func TestComputePlanAcceptsRawSQL(t *testing.T) {
	resp := call(t, map[string]any{
		"id":     "sql-1",
		"method": MethodComputePlan,
		"params": map[string]any{
			"catalog": shopCatalog(),
			"sql":     "SELECT * FROM orders o JOIN customers c ON o.customer_id = c.id WHERE o.customer_id = 42",
		},
	})
	if resp.Error != "" {
		t.Fatalf("unexpected error: %s", resp.Error)
	}
	body, _ := json.Marshal(resp.Result)
	var out struct {
		DeltaPercent float64 `json:"deltaPercent"`
		ExportSQL    string  `json:"exportSql"`
		Spec         struct {
			Table        string  `json:"table"`
			FilterColumn string  `json:"filterColumn"`
			Selectivity  float64 `json:"selectivity"`
			Joins        []struct {
				Table  string `json:"table"`
				Column string `json:"column"`
			} `json:"joins"`
		} `json:"spec"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("result shape: %v", err)
	}
	if out.Spec.Table != "orders" || out.Spec.FilterColumn != "customer_id" {
		t.Fatalf("lowered spec wrong: %+v", out.Spec)
	}
	if len(out.Spec.Joins) != 1 || out.Spec.Joins[0].Column != "id" {
		t.Fatalf("join not lowered: %+v", out.Spec.Joins)
	}
	if out.DeltaPercent <= 0 || !strings.Contains(out.ExportSQL, "CREATE INDEX") {
		t.Fatalf("what-if not projected: %+v", out)
	}
}

func TestComputePlanReportsParseErrorsWithPosition(t *testing.T) {
	resp := call(t, map[string]any{
		"id":     "sql-2",
		"method": MethodComputePlan,
		"params": map[string]any{
			"catalog": shopCatalog(),
			"sql":     "SELECT * FROM orders UNION SELECT 1",
		},
	})
	if !strings.Contains(resp.Error, "line 1, column") || !strings.Contains(resp.Error, "UNION is not supported") {
		t.Fatalf("want a positioned unsupported-construct error, got %q", resp.Error)
	}
}

func TestCompileSqlAndStringQueryProduceAPlan(t *testing.T) {
	catalog := map[string]any{"tables": []any{
		map[string]any{"name": "orders", "rows": 1_000_000, "pageSize": 8192, "columns": []any{
			map[string]any{"name": "id", "distinct": 1_000_000},
			map[string]any{"name": "total_cents", "distinct": 5000},
			map[string]any{"name": "customer_id", "distinct": 250_000},
		}, "indexes": []any{}},
		map[string]any{"name": "customers", "rows": 500_000, "pageSize": 8192, "columns": []any{
			map[string]any{"name": "id", "distinct": 500_000},
			map[string]any{"name": "country", "distinct": 40},
		}, "indexes": []any{}},
	}}
	sql := "SELECT o.id, o.total_cents FROM orders o JOIN customers c ON o.customer_id = c.id WHERE c.country = 'US' AND o.total_cents = 4999"

	compiled := call(t, map[string]any{
		"id": "c", "method": MethodCompileSQL,
		"params": map[string]any{"sql": sql, "catalog": catalog},
	})
	if compiled.Error != "" {
		t.Fatalf("compileSql: %s", compiled.Error)
	}
	b, _ := json.Marshal(compiled.Result)
	var spec cost.PlanSpec
	if err := json.Unmarshal(b, &spec); err != nil {
		t.Fatalf("compileSql result is not a PlanSpec: %v", err)
	}
	if spec.Table != "orders" || len(spec.Joins) != 1 {
		t.Fatalf("unexpected spec: %+v", spec)
	}

	viaSpec := call(t, map[string]any{
		"id": "s", "method": MethodComputePlan,
		"params": map[string]any{"catalog": catalog, "query": compiled.Result},
	})
	if viaSpec.Error != "" {
		t.Fatalf("computePlan (spec): %s", viaSpec.Error)
	}

	viaString := call(t, map[string]any{
		"id": "q", "method": MethodComputePlan,
		"params": map[string]any{"catalog": catalog, "query": sql},
	})
	if viaString.Error != "" {
		t.Fatalf("computePlan (string query): %s", viaString.Error)
	}
}

func TestAnalyzeBatchReturnsSummariesAndBatchMetrics(t *testing.T) {
	resp := call(t, map[string]any{
		"id":     "batch-1",
		"method": MethodAnalyzeBatch,
		"params": map[string]any{
			"databases": []any{map[string]any{
				"name": "shop", "dialect": "postgres",
				"schemas": []any{map[string]any{
					"name": "public",
					"tables": []any{map[string]any{
						"name": "orders", "rows": 1_000_000,
						"columns": []any{map[string]any{"name": "customer_id", "distinct": 250_000}},
					}},
				}},
			}},
			"default_database": "shop",
			"statements":       []any{map[string]any{"sql": "SELECT customer_id FROM shop.public.orders WHERE customer_id = 7"}},
		},
	})
	if resp.Error != "" {
		t.Fatalf("unexpected error: %s", resp.Error)
	}
	if resp.Meta == nil || resp.Meta.BatchStatementsCount != 1 || resp.Meta.PlanSummaryBytes <= 0 {
		t.Fatalf("batch metrics not emitted: %+v", resp.Meta)
	}
	b, _ := json.Marshal(resp.Result)
	var out struct {
		Summaries []struct {
			Plan string `json:"plan"`
		} `json:"top_k_summaries"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("result is not a batch response: %v", err)
	}
	if len(out.Summaries) != 1 || !strings.HasPrefix(out.Summaries[0].Plan, "SeqScan") {
		t.Fatalf("unexpected summaries: %+v", out.Summaries)
	}
}

func TestAnalyzeBatchLimitFailsClosed(t *testing.T) {
	statements := make([]any, 501)
	for i := range statements {
		statements[i] = map[string]any{"sql": "SELECT 1"}
	}
	resp := call(t, map[string]any{
		"id": "batch-2", "method": MethodAnalyzeBatch,
		"params": map[string]any{
			"databases":  []any{map[string]any{"name": "d", "schemas": []any{}}},
			"statements": statements,
		},
	})
	if !strings.Contains(resp.Error, "E_LIMIT_STATEMENTS") {
		t.Fatalf("limit did not fail closed: %q", resp.Error)
	}
	if resp.Meta == nil || resp.Meta.BatchStatementsCount != 0 || resp.Meta.PlanSummaryBytes != 0 {
		t.Fatalf("a rejected batch must not report processed metrics: %+v", resp.Meta)
	}
}

func TestDetectDialectReturnsCues(t *testing.T) {
	resp := call(t, map[string]any{
		"id":     "dialect-1",
		"method": MethodDetectDialect,
		"params": map[string]any{
			"sql": "SELECT `id` FROM `orders` WHERE `status` = 'PAID'",
			"catalog": map[string]any{"tables": []any{map[string]any{
				"name": "orders", "rows": 100,
				"columns": []any{map[string]any{"name": "created_at", "type": "datetime"}},
			}}},
		},
	})
	if resp.Error != "" {
		t.Fatalf("unexpected error: %s", resp.Error)
	}
	b, _ := json.Marshal(resp.Result)
	var out struct {
		Dialect    string   `json:"dialect"`
		Confidence float64  `json:"confidence"`
		Cues       []string `json:"cues"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("result: %v", err)
	}
	if out.Dialect != "mysql" || out.Confidence <= 0 || len(out.Cues) == 0 {
		t.Fatalf("want mysql with cues, got %+v", out)
	}
}

func TestClassifyScriptReturnsSummary(t *testing.T) {
	resp := call(t, map[string]any{
		"id":     "classify-1",
		"method": MethodClassifyScript,
		"params": map[string]any{
			"sql": "CREATE TABLE t (id INT); INSERT INTO t VALUES (1); SELECT * FROM t; DROP TABLE t;",
		},
	})
	if resp.Error != "" {
		t.Fatalf("unexpected error: %s", resp.Error)
	}
	b, _ := json.Marshal(resp.Result)
	var out struct {
		Statements []struct {
			Kind   string `json:"kind"`
			Effect string `json:"effect_classification"`
		} `json:"statements"`
		Read        int `json:"read"`
		Write       int `json:"write"`
		Destructive int `json:"destructive"`
		Ignored     int `json:"ignored"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("result shape: %v", err)
	}
	if out.Read != 1 || out.Write != 2 || out.Destructive != 1 || out.Ignored != 2 {
		t.Fatalf("counts read=%d write=%d destructive=%d ignored=%d, want 1/2/1/2",
			out.Read, out.Write, out.Destructive, out.Ignored)
	}
	if len(out.Statements) != 4 || out.Statements[3].Kind != "ddl" || out.Statements[3].Effect != "destructive" {
		t.Fatalf("unexpected statements: %+v", out.Statements)
	}
}

func TestClassifyScriptPerStatementFields(t *testing.T) {
	cases := []struct {
		name string
		sql  string
		want string
		risk string
	}{
		{"insert on conflict", "INSERT INTO t (id) VALUES (1) ON CONFLICT (id) DO UPDATE SET id = 1", "write", ""},
		{"drop table", "DROP TABLE x", "destructive", "destructive: full table lock"},
		{"delete without where", "DELETE FROM t", "destructive", "destructive: full table lock"},
		{"select", "SELECT 1", "read", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp := call(t, map[string]any{
				"id":     "classify-fields",
				"method": MethodClassifyScript,
				"params": map[string]any{"sql": tc.sql},
			})
			if resp.Error != "" {
				t.Fatalf("unexpected error: %s", resp.Error)
			}
			b, _ := json.Marshal(resp.Result)
			var out struct {
				Statements []struct {
					Index          int    `json:"statement_index"`
					Kind           string `json:"kind"`
					Effect         string `json:"effect_classification"`
					Classification string `json:"classification"`
					Risk           string `json:"risk"`
				} `json:"statements"`
			}
			if err := json.Unmarshal(b, &out); err != nil {
				t.Fatalf("result shape: %v", err)
			}
			if len(out.Statements) != 1 {
				t.Fatalf("want one statement row, got %+v", out.Statements)
			}
			stmt := out.Statements[0]
			if stmt.Index != 0 || stmt.Classification != tc.want || stmt.Effect != tc.want {
				t.Fatalf("index=%d classification=%q effect=%q, want index 0 and %q",
					stmt.Index, stmt.Classification, stmt.Effect, tc.want)
			}
			if !strings.Contains(stmt.Risk, tc.risk) {
				t.Fatalf("risk %q, want it to contain %q", stmt.Risk, tc.risk)
			}
		})
	}
}

// TestUnknownParamsAreRejectedPerMethod is the trust-boundary guard from audit
// SA-2: an unknown key must fail closed instead of being silently dropped, and
// a valid payload of the same method must still run.
func TestUnknownParamsAreRejectedPerMethod(t *testing.T) {
	valid := map[string]map[string]any{
		MethodParseCatalog: {"format": "csv", "table": "t", "content": "a\n1\n2\n"},
		MethodCompileSQL: {
			"sql": "SELECT id FROM orders WHERE customer_id = 7",
			"catalog": map[string]any{"tables": []any{map[string]any{
				"name": "orders", "rows": 100,
				"columns": []any{map[string]any{"name": "id", "distinct": 100},
					map[string]any{"name": "customer_id", "distinct": 50}},
			}}},
		},
		MethodComputePlan: {
			"catalog": shopCatalog(),
			"query":   map[string]any{"table": "orders", "filterColumn": "customer_id", "selectivity": 0.001},
		},
		MethodAnalyzeBatch: {
			"databases": []any{map[string]any{
				"name": "shop", "dialect": "postgres",
				"schemas": []any{map[string]any{
					"name": "public",
					"tables": []any{map[string]any{
						"name": "orders", "rows": 1_000_000,
						"columns": []any{map[string]any{"name": "customer_id", "distinct": 250_000}},
					}},
				}},
			}},
			"statements": []any{map[string]any{"sql": "SELECT customer_id FROM shop.public.orders WHERE customer_id = 7"}},
		},
		MethodDetectDialect:  {"sql": "SELECT `id` FROM `orders`"},
		MethodClassifyScript: {"sql": "SELECT 1; DROP TABLE t;"},
	}
	for method, params := range valid {
		t.Run(method, func(t *testing.T) {
			ok := call(t, map[string]any{"id": "valid", "method": method, "params": params})
			if ok.Error != "" || ok.Result == nil {
				t.Fatalf("valid payload rejected: %s", ok.Error)
			}

			bad := map[string]any{"unexpected_field": true}
			for k, v := range params {
				bad[k] = v
			}
			resp := call(t, map[string]any{"id": "bad", "method": method, "params": bad})
			if !strings.Contains(resp.Error, "invalid params") ||
				!strings.Contains(resp.Error, `unknown field "unexpected_field"`) {
				t.Fatalf("unknown param not named: %q", resp.Error)
			}
			if resp.Result != nil {
				t.Fatal("a rejected payload must not execute")
			}
		})
	}
}

func TestComputePlanSurfacesDialectAndBottleneck(t *testing.T) {
	resp := call(t, map[string]any{
		"id":     "dialect-2",
		"method": MethodComputePlan,
		"params": map[string]any{
			"catalog": map[string]any{"tables": []any{map[string]any{
				"name": "shield", "rows": 2_000_000, "pageSize": 8192,
				"columns": []any{
					map[string]any{"name": "id", "distinct": 2_000_000, "type": "bigint"},
					map[string]any{"name": "note", "distinct": 2_000_000, "type": "nvarchar"},
					map[string]any{"name": "opened_at", "distinct": 1_000_000, "type": "date"},
				},
			}}},
			"sql":     "SELECT [id] FROM [shield] WHERE YEAR([opened_at]) = 2026",
			"dialect": "auto",
		},
	})
	if resp.Error != "" {
		t.Fatalf("unexpected error: %s", resp.Error)
	}
	b, _ := json.Marshal(resp.Result)
	var out struct {
		Dialect        string `json:"detected_dialect"`
		BottleneckKind string `json:"bottleneck_kind"`
		Detail         string `json:"bottleneck_detail"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("result: %v", err)
	}
	if out.Dialect != "tsql" {
		t.Fatalf("brackets and nvarchar should detect tsql, got %q", out.Dialect)
	}
	if out.BottleneckKind != "NON_SARGABLE_PREDICATE" || !strings.Contains(out.Detail, "2026-01-01") {
		t.Fatalf("non-sargable classification missing: %+v", out)
	}
}

func TestComputePlanAcceptsAggregateThroughTheDagPlanner(t *testing.T) {
	resp := call(t, map[string]any{
		"id":     "agg-1",
		"method": MethodComputePlan,
		"params": map[string]any{
			"catalog": map[string]any{"tables": []any{map[string]any{
				"name": "fact_events", "rows": 2_400_000_000, "pageSize": 8192,
				"columns": []any{
					map[string]any{"name": "event_id", "distinct": 2_400_000_000, "type": "hugeint"},
					map[string]any{"name": "region", "distinct": 40, "type": "varchar"},
					map[string]any{"name": "status", "distinct": 3, "type": "varchar"},
					map[string]any{"name": "amount_cents", "distinct": 900_000_000, "type": "bigint"},
				},
			}}},
			"sql":     "SELECT region, COUNT(*) AS n, SUM(amount_cents) AS gross FROM fact_events WHERE status = 'paid' GROUP BY region",
			"dialect": "auto",
		},
	})
	if resp.Error != "" {
		t.Fatalf("aggregate computePlan failed: %s", resp.Error)
	}
	b, _ := json.Marshal(resp.Result)
	var out struct {
		Before struct {
			Total float64 `json:"total"`
			Root  struct {
				Op string `json:"op"`
			} `json:"root"`
		} `json:"before"`
		Dialect        string `json:"detected_dialect"`
		BottleneckKind string `json:"bottleneck_kind"`
		Candidates     []any  `json:"candidates"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("result: %v", err)
	}
	if out.Before.Total <= 0 || out.Before.Root.Op == "" {
		t.Fatalf("planner plan missing: %+v", out.Before)
	}
	if out.Dialect != "duckdb" || out.BottleneckKind != "FULL_SCAN_OPTIMAL" {
		t.Fatalf("duckdb aggregate classification: %+v", out)
	}
	if len(out.Candidates) != 0 {
		t.Fatalf("DuckDB must not emit index candidates: %+v", out.Candidates)
	}
}

func TestComputePlanAcceptsAnalyticalOrderByLimit(t *testing.T) {
	resp := call(t, map[string]any{
		"id":     "agg-2",
		"method": MethodComputePlan,
		"params": map[string]any{
			"catalog": shopCatalog(),
			"sql":     "SELECT customer_id, COUNT(DISTINCT id) AS orders FROM orders GROUP BY customer_id ORDER BY orders DESC LIMIT 5",
			"dialect": "auto",
		},
	})
	if resp.Error != "" {
		t.Fatalf("analytical computePlan failed: %s", resp.Error)
	}
	b, _ := json.Marshal(resp.Result)
	var out struct {
		Before struct {
			Total float64 `json:"total"`
			Root  struct {
				Op       string `json:"op"`
				Children []struct {
					Op string `json:"op"`
				} `json:"children"`
			} `json:"root"`
		} `json:"before"`
		Features []string `json:"features"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("result: %v", err)
	}
	aggregate := strings.Contains(out.Before.Root.Op, "Aggregate")
	for _, child := range out.Before.Root.Children {
		// ORDER BY over an aggregate alias puts a Sort above the Aggregate.
		if strings.Contains(child.Op, "Aggregate") {
			aggregate = true
		}
	}
	if out.Before.Total <= 0 || !aggregate {
		t.Fatalf("aggregate plan missing: %+v", out.Before)
	}
	joined := strings.Join(out.Features, ",")
	if !strings.Contains(joined, "limit") || !strings.Contains(joined, "order_by") {
		t.Fatalf("order/limit features missing: %v", out.Features)
	}
}

func TestComputePlanReturnsAnalyzerErrorWhenBothFail(t *testing.T) {
	resp := call(t, map[string]any{
		"id":     "err-1",
		"method": MethodComputePlan,
		"params": map[string]any{
			"catalog": shopCatalog(),
			// Compile rejects COUNT( before FROM; the analyzer gets further and
			// fails on a predicate that starts with a literal.
			"sql": "SELECT COUNT(*) FROM orders WHERE 1 = 1",
		},
	})
	if resp.Error == "" {
		t.Fatal("expected an error")
	}
	if !strings.Contains(resp.Error, "expected a column name") {
		t.Fatalf("want the analyzer reason, got %q", resp.Error)
	}
	if strings.Contains(resp.Error, "expected FROM") {
		t.Fatalf("compile error leaked past a failed analysis: %q", resp.Error)
	}
}

func TestComputePlanSimulatesNonSelectStatements(t *testing.T) {
	cases := []struct {
		name string
		sql  string
		op   string
		dml  bool
		want string
	}{
		{"update with where", "UPDATE orders SET customer_id = 1 WHERE id = 7", "Update", true, "NONE"},
		{"update without where", "UPDATE orders SET customer_id = 1", "Update", true, "WRITE_AMPLIFICATION_REJECT"},
		{"delete", "DELETE FROM orders WHERE id = 7", "Delete", true, "NONE"},
		{"insert", "INSERT INTO orders (id) VALUES (7)", "Insert", true, "NONE"},
		{"merge", "MERGE INTO orders o USING orders s ON o.id = s.id WHEN MATCHED THEN UPDATE SET customer_id = 1", "Merge", true, "NONE"},
		{"replace", "REPLACE INTO orders (id) VALUES (7)", "Insert", true, "NONE"},
		{"upsert", "UPSERT INTO orders (id) VALUES (7)", "Insert", true, "NONE"},
		{"create view", "CREATE VIEW v AS SELECT id FROM orders", "DDL", false, "NONE"},
		{"create materialized view", "CREATE MATERIALIZED VIEW mv AS SELECT id FROM orders", "DDL", false, "NONE"},
		{"drop table", "DROP TABLE orders", "DDL", false, "NONE"},
		{"truncate", "TRUNCATE TABLE orders", "DDL", false, "NONE"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp := call(t, map[string]any{
				"id": "sim", "method": MethodComputePlan,
				"params": map[string]any{"catalog": shopCatalog(), "sql": tc.sql},
			})
			if resp.Error != "" {
				t.Fatalf("unexpected error: %s", resp.Error)
			}
			b, _ := json.Marshal(resp.Result)
			var out struct {
				Before struct {
					Total float64 `json:"total"`
					Root  struct {
						Op       string `json:"op"`
						Children []struct {
							Op string `json:"op"`
						} `json:"children"`
					} `json:"root"`
				} `json:"before"`
				After struct {
					Total float64 `json:"total"`
				} `json:"after"`
				DeltaPercent float64 `json:"deltaPercent"`
				PlanTree     *struct {
					Baseline struct {
						Op string `json:"op"`
					} `json:"baseline"`
				} `json:"planTree"`
				Spec struct {
					Table string `json:"table"`
				} `json:"spec"`
				BottleneckKind   string `json:"bottleneck_kind"`
				BottleneckDetail string `json:"bottleneck_detail"`
			}
			if err := json.Unmarshal(b, &out); err != nil {
				t.Fatalf("result shape: %v (%s)", err, b)
			}
			if out.Before.Root.Op != tc.op {
				t.Fatalf("root op = %q, want %q", out.Before.Root.Op, tc.op)
			}
			if out.Before.Total != out.After.Total || out.DeltaPercent != 0 {
				t.Fatalf("simulation must not change cost: before=%v after=%v delta=%v",
					out.Before.Total, out.After.Total, out.DeltaPercent)
			}
			if out.PlanTree == nil || out.PlanTree.Baseline.Op != tc.op {
				t.Fatalf("plan tree missing: %+v", out.PlanTree)
			}
			if out.BottleneckKind != tc.want || !strings.Contains(out.BottleneckDetail, "nothing executed") {
				t.Fatalf("simulation detail missing: %+v", out)
			}
			if tc.dml {
				if out.Before.Total <= 0 || len(out.Before.Root.Children) != 1 || out.Before.Root.Children[0].Op != "SeqScan" {
					t.Fatalf("DML plan shape wrong: %+v", out.Before)
				}
				if out.Spec.Table != "orders" {
					t.Fatalf("spec table = %q", out.Spec.Table)
				}
			} else if out.Before.Total != 0 {
				t.Fatalf("DDL must cost 0: %v", out.Before.Total)
			}
		})
	}
}

func TestSimulateClassifiesWrites(t *testing.T) {
	small := map[string]any{"tables": []any{map[string]any{
		"name": "orders", "rows": 100, "pageSize": 8192,
		"columns": []any{
			map[string]any{"name": "id", "distinct": 100, "indexed": true},
			map[string]any{"name": "customer_id", "distinct": 50},
		},
		"indexes": []any{},
	}}}
	large := map[string]any{"tables": []any{map[string]any{
		"name": "orders", "rows": 5_000_000, "pageSize": 8192,
		"columns": []any{
			map[string]any{"name": "id", "distinct": 5_000_000, "indexed": true},
			map[string]any{"name": "customer_id", "distinct": 250_000},
		},
		"indexes": []any{},
	}}}
	cases := []struct {
		name string
		cat  map[string]any
		sql  string
		want string
		in   string
	}{
		{"update unindexed where", shopCatalog(), "UPDATE orders SET customer_id = 1 WHERE customer_id = 7", "MISSING_INDEX", "customer_id"},
		{"update without where large", large, "UPDATE orders SET customer_id = 1", "WRITE_AMPLIFICATION_REJECT", "every row"},
		{"update by primary key", shopCatalog(), "UPDATE orders SET customer_id = 1 WHERE id = 7", "NONE", "nothing executed"},
		{"delete without where small", small, "DELETE FROM orders", "NONE", "nothing executed"},
		{"alter drop column", shopCatalog(), "ALTER TABLE orders DROP COLUMN customer_id", "WRITE_AMPLIFICATION_REJECT", "destructive"},
		{"truncate", shopCatalog(), "TRUNCATE TABLE orders", "NONE", "nothing executed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp := call(t, map[string]any{
				"id": "sim-class", "method": MethodComputePlan,
				"params": map[string]any{"catalog": tc.cat, "sql": tc.sql},
			})
			if resp.Error != "" {
				t.Fatalf("unexpected error: %s", resp.Error)
			}
			b, _ := json.Marshal(resp.Result)
			var out struct {
				BottleneckKind   string `json:"bottleneck_kind"`
				BottleneckDetail string `json:"bottleneck_detail"`
			}
			if err := json.Unmarshal(b, &out); err != nil {
				t.Fatalf("result shape: %v", err)
			}
			if out.BottleneckKind != tc.want || !strings.Contains(strings.ToLower(out.BottleneckDetail), tc.in) {
				t.Fatalf("kind=%q detail=%q, want %q containing %q", out.BottleneckKind, out.BottleneckDetail, tc.want, tc.in)
			}
		})
	}
}

func TestComputePlanHandlesTwelveRelationJoin(t *testing.T) {
	tables := make([]any, 12)
	for i := range tables {
		tables[i] = map[string]any{
			"name": fmt.Sprintf("t%d", i), "rows": 10_000, "pageSize": 8192,
			"columns": []any{map[string]any{"name": "id", "distinct": 10_000, "indexed": true}},
			"indexes": []any{},
		}
	}
	var sql strings.Builder
	sql.WriteString("SELECT * FROM t0")
	for i := 1; i < len(tables); i++ {
		fmt.Fprintf(&sql, " JOIN t%d ON t%d.id = t%d.id", i, i-1, i)
	}

	resp := call(t, map[string]any{
		"id": "twelve", "method": MethodComputePlan,
		"params": map[string]any{"catalog": map[string]any{"tables": tables}, "sql": sql.String()},
	})
	if resp.Error != "" {
		t.Fatalf("12-relation join failed: %s", resp.Error)
	}
	b, _ := json.Marshal(resp.Result)
	var out struct {
		Before struct {
			Total float64 `json:"total"`
			Root  struct {
				Op       string `json:"op"`
				Children []struct {
					Op string `json:"op"`
				} `json:"children"`
			} `json:"root"`
		} `json:"before"`
		PlanTree *struct {
			Baseline struct {
				Op string `json:"op"`
			} `json:"baseline"`
		} `json:"planTree"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("result shape: %v", err)
	}
	if out.Before.Total <= 0 || out.Before.Root.Op == "" ||
		len(out.Before.Root.Children) == 0 || out.PlanTree == nil || out.PlanTree.Baseline.Op == "" {
		t.Fatalf("12-relation plan tree is empty: %+v", out)
	}
}

func TestComputePlanPlansTheInnerSelectOfExplain(t *testing.T) {
	for _, sql := range []string{
		"EXPLAIN SELECT * FROM orders WHERE customer_id = 1",
		"EXPLAIN ANALYZE SELECT * FROM orders WHERE customer_id = 1",
		"EXPLAIN (ANALYZE, BUFFERS) SELECT * FROM orders WHERE customer_id = 1",
	} {
		resp := call(t, map[string]any{
			"id": "explain", "method": MethodComputePlan,
			"params": map[string]any{"catalog": shopCatalog(), "sql": sql},
		})
		if resp.Error != "" {
			t.Fatalf("%q: %s", sql, resp.Error)
		}
		b, _ := json.Marshal(resp.Result)
		var out struct {
			Before struct {
				Total float64 `json:"total"`
				Root  struct {
					Op string `json:"op"`
				} `json:"root"`
			} `json:"before"`
		}
		if err := json.Unmarshal(b, &out); err != nil {
			t.Fatalf("%q: %v", sql, err)
		}
		if out.Before.Total <= 0 || out.Before.Root.Op == "DDL" {
			t.Fatalf("%q was not planned as a SELECT: %+v", sql, out.Before)
		}
	}
}

func TestParseCatalogAcceptsViewsAndNonTableScripts(t *testing.T) {
	resp := call(t, map[string]any{
		"id": "cat-view", "method": MethodParseCatalog,
		"params": map[string]any{
			"format":  "sql",
			"content": "CREATE VIEW v AS SELECT id, name FROM t;\nUPDATE t SET id = 1;",
		},
	})
	if resp.Error != "" {
		t.Fatalf("view script rejected: %s", resp.Error)
	}
	b, _ := json.Marshal(resp.Result)
	var cat catalog.Catalog
	if err := json.Unmarshal(b, &cat); err != nil {
		t.Fatalf("catalog shape: %v", err)
	}
	if len(cat.Tables) != 1 || cat.Tables[0].Name != "v" || len(cat.Tables[0].Columns) != 2 {
		t.Fatalf("view columns not inferred: %+v", cat.Tables)
	}

	empty := call(t, map[string]any{
		"id": "cat-empty", "method": MethodParseCatalog,
		"params": map[string]any{"format": "sql", "content": "GRANT SELECT ON t TO u; VACUUM;"},
	})
	if empty.Error != "" {
		t.Fatalf("recognised script without tables rejected: %s", empty.Error)
	}
}
