package proxy

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gofiber/fiber/v2"
)

// The catalog shapes below exist only in the test: the handler passes the
// fixture bytes through untouched, so decoding here is what proves the fixture
// really has the 3-level database -> schema -> table shape the browser parses.
type fixtureColumn struct {
	Name     string `json:"name"`
	Distinct int    `json:"distinct"`
	Type     string `json:"type"`
}

type fixtureIndex struct {
	Name    string   `json:"name"`
	Columns []string `json:"columns"`
	Unique  bool     `json:"unique"`
}

type fixtureTable struct {
	Name       string          `json:"name"`
	Rows       int             `json:"rows"`
	PageSize   int             `json:"pageSize"`
	Columns    []fixtureColumn `json:"columns"`
	Indexes    []fixtureIndex  `json:"indexes"`
	Partitions []string        `json:"partitions"`
}

type fixtureSchema struct {
	Name   string         `json:"name"`
	Tables []fixtureTable `json:"tables"`
}

type fixtureDatabase struct {
	Name    string          `json:"name"`
	Dialect string          `json:"dialect"`
	Schemas []fixtureSchema `json:"schemas"`
}

type fixtureCatalog struct {
	Databases []fixtureDatabase `json:"databases"`
}

type rpcEnvelope struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *rpcError       `json:"error"`
}

type rpcCallResult struct {
	Content []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
	StructuredContent json.RawMessage `json:"structuredContent"`
}

func mcpPost(t *testing.T, app *fiber.App, body string, origin string) (*http.Response, string) {
	t.Helper()
	return call(t, app, http.MethodPost, "/api/mcp", body, map[string]string{
		"Origin":       origin,
		"Content-Type": "application/json",
	})
}

func decodeEnvelope(t *testing.T, body string) rpcEnvelope {
	t.Helper()
	var env rpcEnvelope
	if err := json.Unmarshal([]byte(body), &env); err != nil {
		t.Fatalf("response is not JSON-RPC: %v (%s)", err, body)
	}
	if env.JSONRPC != "2.0" {
		t.Fatalf("jsonrpc: %q (%s)", env.JSONRPC, body)
	}
	return env
}

// introspect runs one tools/call and returns the decoded catalog.
func introspect(t *testing.T, app *fiber.App, args string) fixtureCatalog {
	t.Helper()
	body := `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"introspect_catalog"`
	if args != "" {
		body += `,"arguments":` + args
	}
	body += `}}`
	resp, payload := mcpPost(t, app, body, testOrigin)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d: %s", resp.StatusCode, payload)
	}
	if got := resp.Header.Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
		t.Fatalf("content type %q", got)
	}
	env := decodeEnvelope(t, payload)
	if env.Error != nil {
		t.Fatalf("rpc error %d: %s", env.Error.Code, env.Error.Message)
	}
	var result rpcCallResult
	if err := json.Unmarshal(env.Result, &result); err != nil {
		t.Fatalf("result: %v (%s)", err, env.Result)
	}
	if len(result.Content) != 1 || result.Content[0].Type != "text" {
		t.Fatalf("content: %+v", result.Content)
	}
	var catalog fixtureCatalog
	if err := json.Unmarshal([]byte(result.Content[0].Text), &catalog); err != nil {
		t.Fatalf("content[0].text is not the catalog JSON: %v", err)
	}
	// structuredContent must carry the same catalog as the text block.
	var structured, text any
	if err := json.Unmarshal(result.StructuredContent, &structured); err != nil {
		t.Fatalf("structuredContent: %v", err)
	}
	if err := json.Unmarshal([]byte(result.Content[0].Text), &text); err != nil {
		t.Fatalf("text: %v", err)
	}
	if fmt.Sprint(structured) != fmt.Sprint(text) {
		t.Fatal("structuredContent and content[0].text disagree")
	}
	return catalog
}

func TestMCPInitialize(t *testing.T) {
	app := New(testConfig())
	resp, body := mcpPost(t, app, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"dalangs","version":"1.0.0"}}}`, testOrigin)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d: %s", resp.StatusCode, body)
	}
	env := decodeEnvelope(t, body)
	if env.Error != nil {
		t.Fatalf("rpc error: %+v", env.Error)
	}
	if string(env.ID) != "1" {
		t.Fatalf("id not echoed: %s", env.ID)
	}
	var result struct {
		ProtocolVersion string                     `json:"protocolVersion"`
		Capabilities    map[string]json.RawMessage `json:"capabilities"`
		ServerInfo      struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		} `json:"serverInfo"`
	}
	if err := json.Unmarshal(env.Result, &result); err != nil {
		t.Fatalf("result: %v", err)
	}
	if result.ProtocolVersion != "2025-06-18" {
		t.Fatalf("protocolVersion: %q", result.ProtocolVersion)
	}
	// capabilities.tools must be present even though it is an empty object.
	if _, ok := result.Capabilities["tools"]; !ok {
		t.Fatalf("capabilities lacks tools: %s", env.Result)
	}
	if result.ServerInfo.Name == "" || result.ServerInfo.Version == "" {
		t.Fatalf("serverInfo: %+v", result.ServerInfo)
	}
}

// Exactly two tools, each with a declared input schema. Both answer from the
// embedded fixture: the proxy has no SQL engine, so explain_plan returns only
// catalog-derived metadata and never a cost.
func TestMCPToolsListServesBothTools(t *testing.T) {
	app := New(testConfig())
	resp, body := mcpPost(t, app, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`, testOrigin)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d: %s", resp.StatusCode, body)
	}
	env := decodeEnvelope(t, body)
	if env.Error != nil {
		t.Fatalf("rpc error: %+v", env.Error)
	}
	var result struct {
		Tools []struct {
			Name        string          `json:"name"`
			Description string          `json:"description"`
			InputSchema json.RawMessage `json:"inputSchema"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(env.Result, &result); err != nil {
		t.Fatalf("result: %v", err)
	}
	if len(result.Tools) != 2 {
		t.Fatalf("tools: %d, want exactly 2", len(result.Tools))
	}
	for i, want := range []string{"introspect_catalog", "explain_plan"} {
		if result.Tools[i].Name != want {
			t.Fatalf("tool[%d] name: %q, want %q", i, result.Tools[i].Name, want)
		}
		if result.Tools[i].Description == "" {
			t.Fatalf("tool %q has no description", want)
		}
		if !json.Valid(result.Tools[i].InputSchema) || len(result.Tools[i].InputSchema) == 0 {
			t.Fatalf("tool %q has no valid inputSchema", want)
		}
	}
}

func TestMCPIntrospectReturnsThreeLevelCatalog(t *testing.T) {
	app := New(testConfig())

	warehouse := introspect(t, app, `{"preset":"warehouse_mesh"}`)
	if len(warehouse.Databases) != 3 {
		t.Fatalf("warehouse_mesh databases: %d", len(warehouse.Databases))
	}
	dialects := map[string]string{}
	schemas, tables := 0, 0
	for _, database := range warehouse.Databases {
		dialects[database.Name] = database.Dialect
		schemas += len(database.Schemas)
		for _, schema := range database.Schemas {
			tables += len(schema.Tables)
			for _, table := range schema.Tables {
				if table.Rows <= 0 || table.PageSize <= 0 || len(table.Columns) == 0 {
					t.Fatalf("%s.%s has no usable statistics: %+v", database.Name, table.Name, table)
				}
				for _, column := range table.Columns {
					if column.Name == "" || column.Distinct < 0 {
						t.Fatalf("%s.%s column: %+v", table.Name, column.Name, column)
					}
				}
			}
		}
	}
	if dialects["oltp_pg"] != "postgres" || dialects["dw_duckdb"] != "duckdb" || dialects["parquet_lake"] != "duckdb" {
		t.Fatalf("dialects: %v", dialects)
	}
	if schemas < 2 || tables < 5 {
		t.Fatalf("warehouse_mesh has %d schemas / %d tables, need >=2 / >=5", schemas, tables)
	}

	ecommerce := introspect(t, app, `{"preset":"ecommerce"}`)
	if len(ecommerce.Databases) != 1 {
		t.Fatalf("ecommerce databases: %d", len(ecommerce.Databases))
	}
	db := ecommerce.Databases[0]
	if db.Name != "ecommerce" || db.Dialect != "postgres" || len(db.Schemas) != 1 {
		t.Fatalf("ecommerce database: %+v", db)
	}
	names := map[string]bool{}
	for _, table := range db.Schemas[0].Tables {
		names[table.Name] = true
	}
	for _, want := range []string{"orders", "customers", "order_items", "products"} {
		if !names[want] {
			t.Fatalf("ecommerce is missing table %q: %v", want, names)
		}
	}
}

// No preset defaults to warehouse_mesh, so a caller that sends no arguments
// still gets a full catalog.
func TestMCPIntrospectDefaultsToWarehouseMesh(t *testing.T) {
	app := New(testConfig())
	catalog := introspect(t, app, "")
	if len(catalog.Databases) != 3 {
		t.Fatalf("default preset databases: %d", len(catalog.Databases))
	}
}

// explain runs one explain_plan tools/call and returns the structured payload
// plus the whole response body. MCP requires text and structuredContent to
// agree, so both are checked here for every explain_plan test.
func explain(t *testing.T, app *fiber.App, args string) (json.RawMessage, string) {
	t.Helper()
	body := `{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"explain_plan"`
	if args != "" {
		body += `,"arguments":` + args
	}
	body += `}}`
	resp, payload := mcpPost(t, app, body, testOrigin)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d: %s", resp.StatusCode, payload)
	}
	env := decodeEnvelope(t, payload)
	if env.Error != nil {
		t.Fatalf("rpc error %d: %s", env.Error.Code, env.Error.Message)
	}
	var result rpcCallResult
	if err := json.Unmarshal(env.Result, &result); err != nil {
		t.Fatalf("result: %v (%s)", err, env.Result)
	}
	if len(result.Content) != 1 || result.Content[0].Type != "text" {
		t.Fatalf("content: %+v", result.Content)
	}
	if result.Content[0].Text != string(result.StructuredContent) {
		t.Fatal("content[0].text and structuredContent disagree")
	}
	return result.StructuredContent, payload
}

func TestMCPExplainPlanReturnsCatalogMetadata(t *testing.T) {
	app := New(testConfig())
	raw, body := explain(t, app, `{"preset":"warehouse_mesh","table":"orders"}`)
	var plan struct {
		Database   string `json:"database"`
		Schema     string `json:"schema"`
		Table      string `json:"table"`
		Rows       int    `json:"rows"`
		PageSize   int    `json:"pageSize"`
		AccessPath string `json:"accessPath"`
		Indexes    []struct {
			Name string `json:"name"`
		} `json:"indexes"`
		Columns int    `json:"columns"`
		Note    string `json:"note"`
	}
	if err := json.Unmarshal(raw, &plan); err != nil {
		t.Fatalf("metadata: %v (%s)", err, raw)
	}
	want := map[string]any{
		"database": "oltp_pg", "schema": "public", "table": "orders",
		"rows": 25000000, "pageSize": 8192, "accessPath": "IndexScan", "columns": 5,
	}
	got := map[string]any{
		"database": plan.Database, "schema": plan.Schema, "table": plan.Table,
		"rows": plan.Rows, "pageSize": plan.PageSize, "accessPath": plan.AccessPath, "columns": plan.Columns,
	}
	for key, value := range want {
		if got[key] != value {
			t.Errorf("%s: got %v, want %v (%s)", key, got[key], value, raw)
		}
	}
	if len(plan.Indexes) != 2 || plan.Indexes[0].Name != "pk_orders" {
		t.Fatalf("indexes: %+v", plan.Indexes)
	}
	if !strings.Contains(plan.Note, "browser Wasm engine") {
		t.Fatalf("note must point at the Wasm engine as the cost authority: %q", plan.Note)
	}
	// No cost field anywhere: a number here would be invented by a proxy with no engine.
	for _, forbidden := range []string{`"cost"`, `"total_cost"`, `"startup_cost"`} {
		if strings.Contains(string(raw), forbidden) || strings.Contains(body, forbidden) {
			t.Fatalf("explain_plan emitted %s: %s", forbidden, raw)
		}
	}
}

// No arguments: warehouse_mesh's first table, which is what a caller that sends
// only {"name":"explain_plan"} should get.
func TestMCPExplainPlanDefaults(t *testing.T) {
	app := New(testConfig())
	raw, _ := explain(t, app, "")
	var plan struct {
		Database string `json:"database"`
		Table    string `json:"table"`
	}
	if err := json.Unmarshal(raw, &plan); err != nil {
		t.Fatalf("metadata: %v (%s)", err, raw)
	}
	if plan.Database != "oltp_pg" || plan.Table != "customers" {
		t.Fatalf("default table: %s.%s (%s)", plan.Database, plan.Table, raw)
	}
}

func TestMCPExplainPlanIsDeterministic(t *testing.T) {
	app := New(testConfig())
	firstRaw, firstBody := explain(t, app, `{"preset":"ecommerce","table":"customers"}`)
	secondRaw, secondBody := explain(t, app, `{"preset":"ecommerce","table":"customers"}`)
	if string(firstRaw) != string(secondRaw) || firstBody != secondBody {
		t.Fatalf("same input produced different bytes:\n%s\n%s", firstBody, secondBody)
	}
}

func TestAccessPathFallsBackToSeqScan(t *testing.T) {
	if got := accessPath(nil); got != "SeqScan" {
		t.Fatalf("no indexes: %q", got)
	}
	if got := accessPath([]mcpIndex{{Name: "pk"}}); got != "IndexScan" {
		t.Fatalf("one index: %q", got)
	}
}

func TestMCPUnknownMethodIsMethodNotFound(t *testing.T) {
	app := New(testConfig())
	resp, body := mcpPost(t, app, `{"jsonrpc":"2.0","id":3,"method":"resources/read","params":{}}`, testOrigin)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("an unknown method is not a transport fault: %d", resp.StatusCode)
	}
	env := decodeEnvelope(t, body)
	if env.Error == nil || env.Error.Code != -32601 {
		t.Fatalf("error: %+v", env.Error)
	}
}

func TestMCPUnknownToolAndPresetAreInvalidParams(t *testing.T) {
	app := New(testConfig())
	for name, body := range map[string]string{
		"unknown tool":         `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"drop_everything"}}`,
		"unknown preset":       `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"introspect_catalog","arguments":{"preset":"nope"}}}`,
		"unknown plan preset":  `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"explain_plan","arguments":{"preset":"nope"}}}`,
		"unknown plan table":   `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"explain_plan","arguments":{"table":"nope"}}}`,
		"bad arguments object": `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"explain_plan","arguments":"nope"}}`,
	} {
		resp, payload := mcpPost(t, app, body, testOrigin)
		if resp.StatusCode != http.StatusOK {
			t.Errorf("%s: status %d", name, resp.StatusCode)
			continue
		}
		env := decodeEnvelope(t, payload)
		if env.Error == nil || env.Error.Code != -32602 {
			t.Errorf("%s: error %+v", name, env.Error)
		}
		if len(env.Result) != 0 {
			t.Errorf("%s: an error reply must not carry a result: %s", name, env.Result)
		}
	}
}

func TestMCPMalformedBodyIsInvalidRequest(t *testing.T) {
	app := New(testConfig())
	for name, body := range map[string]string{
		"truncated":     `{"jsonrpc":"2.0","id":1,`,
		"array":         `[]`,
		"string":        `"initialize"`,
		"null":          `null`,
		"no method":     `{"jsonrpc":"2.0","id":1}`,
		"wrong version": `{"jsonrpc":"1.0","id":1,"method":"initialize"}`,
	} {
		resp, payload := mcpPost(t, app, body, testOrigin)
		if resp.StatusCode != http.StatusOK {
			t.Errorf("%s: status %d (%s)", name, resp.StatusCode, payload)
			continue
		}
		env := decodeEnvelope(t, payload)
		if env.Error == nil || env.Error.Code != -32600 {
			t.Errorf("%s: error %+v (%s)", name, env.Error, payload)
		}
	}
}

// notifications/initialized has no id: no reply body, just an accepted status.
func TestMCPNotificationGetsNoBody(t *testing.T) {
	app := New(testConfig())
	resp, body := mcpPost(t, app, `{"jsonrpc":"2.0","method":"notifications/initialized"}`, testOrigin)
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("status %d (%s)", resp.StatusCode, body)
	}
	if strings.TrimSpace(body) != "" {
		t.Fatalf("notification body: %q", body)
	}
}

// --- trust boundary -------------------------------------------------------

func TestMCPForeignOriginFailsClosed(t *testing.T) {
	app := New(testConfig())
	resp, body := mcpPost(t, app, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"introspect_catalog"}}`, "https://evil.example")
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status %d (%s)", resp.StatusCode, body)
	}
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("refused origin got allow-origin %q", got)
	}
	if strings.Contains(body, "oltp_pg") {
		t.Fatal("the refused request still received the catalog")
	}
}

func TestMCPPreflightFromAllowedOrigin(t *testing.T) {
	app := New(testConfig())
	resp, body := call(t, app, http.MethodOptions, "/api/mcp", "", map[string]string{
		"Origin":                         testOrigin,
		"Access-Control-Request-Method":  "POST",
		"Access-Control-Request-Headers": "content-type",
	})
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("status %d (%s)", resp.StatusCode, body)
	}
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != testOrigin {
		t.Fatalf("allow-origin %q", got)
	}
	if got := resp.Header.Get("Access-Control-Allow-Methods"); !strings.Contains(got, "POST") {
		t.Fatalf("allow-methods %q", got)
	}
}

func TestMCPOversizedBodyIsRefused(t *testing.T) {
	cfg := testConfig()
	cfg.MaxBodyBytes = 512
	// app.Test rejects an oversized body in memory, before Fiber can answer, so
	// the 413 is observed over a real socket like a browser would see it.
	base := serve(t, New(cfg))
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"introspect_catalog","arguments":{"preset":"` + strings.Repeat("a", 1024) + `"}}}`
	resp, payload := do(t, http.MethodPost, base+"/api/mcp", body, map[string]string{
		"Origin":       testOrigin,
		"Content-Type": "application/json",
	})
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("status %d (%s)", resp.StatusCode, payload)
	}
}

func TestMCPIsRateLimited(t *testing.T) {
	cfg := testConfig()
	cfg.RateLimitRPM = 1
	app := New(cfg)
	first, _ := mcpPost(t, app, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, testOrigin)
	if first.StatusCode != http.StatusOK {
		t.Fatalf("first: %d", first.StatusCode)
	}
	second, body := mcpPost(t, app, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`, testOrigin)
	if second.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("second: %d (%s)", second.StatusCode, body)
	}
}

// A tool argument that names a URL is data, never a destination. Both the
// configured upstream and the injected client must stay untouched, and the
// answer must be the embedded fixture.
func TestMCPNeverForwards(t *testing.T) {
	var upstreamCalls, clientCalls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamCalls.Add(1)
		_, _ = w.Write([]byte("data: nope\n\n"))
	}))
	defer upstream.Close()

	cfg := testConfig()
	cfg.UpstreamURL = upstream.URL + "/v1/chat/completions"
	cfg.Client = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		clientCalls.Add(1)
		return nil, fmt.Errorf("no outbound call is allowed from /api/mcp")
	})}
	app := New(cfg)

	evil := `{"server":"https://evil.example/mcp","url":"http://169.254.169.254/latest/meta-data","preset":"warehouse_mesh"}`
	catalog := introspect(t, app, evil)
	if len(catalog.Databases) != 3 || catalog.Databases[0].Name != "oltp_pg" {
		t.Fatalf("crafted argument changed the answer: %+v", catalog)
	}
	// explain_plan takes the same argument object and must ignore it the same way.
	plan, _ := explain(t, app, evil)
	if !strings.Contains(string(plan), `"table":"customers"`) {
		t.Fatalf("crafted argument changed the plan answer: %s", plan)
	}
	if upstreamCalls.Load() != 0 || clientCalls.Load() != 0 {
		t.Fatalf("outbound calls: upstream=%d client=%d", upstreamCalls.Load(), clientCalls.Load())
	}

	// Identical to the answer for a request that carries no arguments at all.
	plain := introspect(t, app, "")
	if fmt.Sprint(plain) != fmt.Sprint(catalog) {
		t.Fatal("the crafted argument altered the served catalog")
	}
	plainPlan, _ := explain(t, app, "")
	if string(plainPlan) != string(plan) {
		t.Fatal("the crafted argument altered the served plan metadata")
	}
}

// The endpoint holds no credential: the server key and a visitor Authorization
// header must not appear in the body or in any response header.
func TestMCPNeverEchoesCredentials(t *testing.T) {
	cfg := testConfig()
	app := New(cfg)
	resp, body := call(t, app, http.MethodPost, "/api/mcp",
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"introspect_catalog"}}`,
		map[string]string{"Origin": testOrigin, "Authorization": "Bearer visitor-secret"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d: %s", resp.StatusCode, body)
	}
	// The fixture must be served; it is the only content.
	if !strings.Contains(body, "oltp_pg") {
		t.Fatal("catalog was not served")
	}
	for name, values := range resp.Header {
		for _, value := range values {
			if strings.Contains(value, cfg.UpstreamKey) || strings.Contains(value, "visitor-secret") {
				t.Fatalf("response header %s leaked a credential", name)
			}
		}
	}
	for _, secret := range []string{cfg.UpstreamKey, "visitor-secret"} {
		if strings.Contains(body, secret) {
			t.Fatalf("response body leaked %q", secret)
		}
	}
}

// The browser client sends MCP-Protocol-Version on every call after initialize
// and Mcp-Session-Id when the server returns one. Both must survive the strict
// inbound allowlist, or discovery dies at the second hop with "Failed to fetch".
func TestMCPProtocolHeadersAreAccepted(t *testing.T) {
	app := New(testConfig())

	resp, body := call(t, app, http.MethodPost, "/api/mcp",
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		map[string]string{
			"Origin":                        testOrigin,
			"Content-Type":                  "application/json",
			"MCP-Protocol-Version":          "2025-06-18",
			"Mcp-Session-Id":                "abc123",
			"Access-Control-Request-Method": "POST",
		})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d: %s", resp.StatusCode, body)
	}
	if !strings.Contains(body, "introspect_catalog") {
		t.Fatalf("tools/list did not answer: %s", body)
	}
}

// A preflight that asks for those headers must be allowed, or the browser never
// sends the real request.
func TestMCPPreflightAllowsProtocolHeaders(t *testing.T) {
	app := New(testConfig())
	resp, _ := call(t, app, http.MethodOptions, "/api/mcp", "", map[string]string{
		"Origin":                         testOrigin,
		"Access-Control-Request-Method":  "POST",
		"Access-Control-Request-Headers": "content-type,mcp-protocol-version,mcp-session-id",
	})
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("preflight status %d", resp.StatusCode)
	}
	allow := strings.ToLower(resp.Header.Get("Access-Control-Allow-Headers"))
	for _, header := range []string{"mcp-protocol-version", "mcp-session-id"} {
		if !strings.Contains(allow, header) {
			t.Fatalf("allow-headers %q is missing %s", allow, header)
		}
	}
}
