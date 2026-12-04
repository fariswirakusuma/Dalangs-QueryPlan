package proxy

import (
	_ "embed"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/gofiber/fiber/v2"
)

// mcp_fixture.json is a demo fixture, not a data source for the UI:
// web/static/presets/*.json stays the UI's source of truth. It exists so a judge
// can click MCP -> consent -> load a catalog and read plan metadata against this
// same origin. The endpoint is deliberately not an MCP client: it answers from
// these bytes, reads no URL from the request or the environment, dials nothing,
// and holds no credential.
//
//go:embed mcp_fixture.json
var mcpFixture []byte

const (
	mcpProtocolVersion = "2025-06-18"
	mcpDefaultPreset   = "warehouse_mesh"
	mcpToolName        = "introspect_catalog"
	mcpExplainToolName = "explain_plan"
	mcpCostNote        = "cost is computed by the browser Wasm engine; this endpoint returns catalog-derived plan metadata only"
)

// JSON-RPC 2.0 envelope. ID is kept raw so a string or numeric id is echoed
// unchanged; an absent id makes the message a notification.
type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type mcpServerInfo struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type mcpInitializeResult struct {
	ProtocolVersion string `json:"protocolVersion"`
	Capabilities    struct {
		Tools struct{} `json:"tools"`
	} `json:"capabilities"`
	ServerInfo mcpServerInfo `json:"serverInfo"`
}

type mcpTool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
}

type mcpToolList struct {
	Tools []mcpTool `json:"tools"`
}

type mcpContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type mcpCallResult struct {
	Content           []mcpContent    `json:"content"`
	StructuredContent json.RawMessage `json:"structuredContent"`
}

const introspectSchema = `{
	"type": "object",
	"additionalProperties": false,
	"properties": {
		"preset": {
			"type": "string",
			"enum": ["warehouse_mesh", "ecommerce"],
			"default": "warehouse_mesh",
			"description": "Fixture catalog to return. Defaults to warehouse_mesh."
		}
	}
}`

func introspectTool() mcpTool {
	return mcpTool{
		Name:        mcpToolName,
		Description: "Read-only demo catalog fixture. Never executes SQL and never forwards to an upstream server.",
		InputSchema: json.RawMessage(introspectSchema),
	}
}

const explainSchema = `{
	"type": "object",
	"additionalProperties": false,
	"properties": {
		"preset": {
			"type": "string",
			"enum": ["warehouse_mesh", "ecommerce"],
			"default": "warehouse_mesh",
			"description": "Fixture catalog to read. Defaults to warehouse_mesh."
		},
		"table": {
			"type": "string",
			"description": "Table name within the preset. Defaults to the preset's first table."
		}
	}
}`

func explainTool() mcpTool {
	return mcpTool{
		Name:        mcpExplainToolName,
		Description: "Catalog-derived plan metadata for one table (access path, indexes, row count). Never executes SQL, never computes a cost, never forwards to an upstream server.",
		InputSchema: json.RawMessage(explainSchema),
	}
}

// mcpIndex and mcpPlanMetadata are the honest subset of a plan: everything here
// comes from the fixture, and no cost field exists to be invented.
type mcpIndex struct {
	Name    string   `json:"name"`
	Columns []string `json:"columns"`
	Unique  bool     `json:"unique"`
}

type mcpPlanMetadata struct {
	Database   string     `json:"database"`
	Schema     string     `json:"schema"`
	Table      string     `json:"table"`
	Rows       int        `json:"rows"`
	PageSize   int        `json:"pageSize"`
	AccessPath string     `json:"accessPath"`
	Indexes    []mcpIndex `json:"indexes"`
	Columns    int        `json:"columns"`
	Note       string     `json:"note"`
}

// mcpFixtureTable is the slice of the fixture explain_plan needs; column names
// and fixture partitions carry no plan metadata here, only the count does.
type mcpFixtureTable struct {
	Name     string            `json:"name"`
	Rows     int               `json:"rows"`
	PageSize int               `json:"pageSize"`
	Columns  []json.RawMessage `json:"columns"`
	Indexes  []mcpIndex        `json:"indexes"`
}

type mcpFixtureCatalog struct {
	Databases []struct {
		Name    string `json:"name"`
		Schemas []struct {
			Name   string            `json:"name"`
			Tables []mcpFixtureTable `json:"tables"`
		} `json:"schemas"`
	} `json:"databases"`
}

// explainPlan answers from the embedded fixture only: same input, same bytes.
// The access path is catalog-derived (an index exists or it does not); no cost
// is estimated and no SQL is parsed.
func explainPlan(preset, table string) (mcpPlanMetadata, *rpcError) {
	raw, ok := mcpCatalog(preset)
	if !ok {
		return mcpPlanMetadata{}, &rpcError{Code: -32602, Message: "unknown preset; choose one of " + strings.Join(mcpPresets(), ", ")}
	}
	var catalog mcpFixtureCatalog
	if err := json.Unmarshal(raw, &catalog); err != nil {
		return mcpPlanMetadata{}, &rpcError{Code: -32603, Message: "embedded catalog fixture is unreadable"}
	}
	var plans []mcpPlanMetadata
	var names []string
	for _, database := range catalog.Databases {
		for _, schema := range database.Schemas {
			for _, entry := range schema.Tables {
				plans = append(plans, mcpPlanMetadata{
					Database:   database.Name,
					Schema:     schema.Name,
					Table:      entry.Name,
					Rows:       entry.Rows,
					PageSize:   entry.PageSize,
					AccessPath: accessPath(entry.Indexes),
					Indexes:    append([]mcpIndex{}, entry.Indexes...),
					Columns:    len(entry.Columns),
					Note:       mcpCostNote,
				})
				names = append(names, entry.Name)
			}
		}
	}
	if len(plans) == 0 {
		return mcpPlanMetadata{}, &rpcError{Code: -32603, Message: "embedded catalog fixture has no tables"}
	}
	if table == "" {
		return plans[0], nil
	}
	for _, plan := range plans {
		if plan.Table == table {
			return plan, nil
		}
	}
	return mcpPlanMetadata{}, &rpcError{Code: -32602, Message: "unknown table " + quote(table) + "; choose one of " + strings.Join(names, ", ")}
}

func accessPath(indexes []mcpIndex) string {
	if len(indexes) > 0 {
		return "IndexScan"
	}
	return "SeqScan"
}

// mcp serves JSON-RPC 2.0 over HTTP POST. Per MCP convention every JSON-RPC
// error is HTTP 200 with an error envelope, so a caller never mistakes a bad
// envelope for a transport fault. The origin guard, CORS, the rate limiter, and
// MAX_BODY_BYTES wrap it in New exactly as they wrap /api/chat.
func mcp() fiber.Handler {
	return func(c *fiber.Ctx) error {
		req, err := parseRPCRequest(c.Body())
		if err != nil {
			return mcpReply(c, json.RawMessage("null"), nil, &rpcError{Code: -32600, Message: err.Error()})
		}
		// A notification (no id) gets no body by spec; the browser client sends
		// notifications/initialized after initialize and only checks the status.
		if len(req.ID) == 0 {
			return c.Status(fiber.StatusAccepted).Send(nil)
		}
		result, rpcErr := mcpDispatch(req)
		return mcpReply(c, req.ID, result, rpcErr)
	}
}

func mcpReply(c *fiber.Ctx, id json.RawMessage, result any, rpcErr *rpcError) error {
	return c.Status(fiber.StatusOK).JSON(rpcResponse{JSONRPC: "2.0", ID: id, Result: result, Error: rpcErr})
}

func parseRPCRequest(body []byte) (rpcRequest, error) {
	var req rpcRequest
	if err := json.Unmarshal(body, &req); err != nil {
		return rpcRequest{}, errors.New("body is not a JSON-RPC 2.0 object")
	}
	if req.JSONRPC != "2.0" {
		return rpcRequest{}, errors.New(`jsonrpc must be "2.0"`)
	}
	if strings.TrimSpace(req.Method) == "" {
		return rpcRequest{}, errors.New("method is required")
	}
	return req, nil
}

func mcpDispatch(req rpcRequest) (any, *rpcError) {
	switch req.Method {
	case "initialize":
		out := mcpInitializeResult{
			ProtocolVersion: mcpProtocolVersion,
			ServerInfo:      mcpServerInfo{Name: "dalangs-demo-mcp", Version: "1.0.0"},
		}
		// Answer with the client's version when it sent one: a browser that
		// speaks a newer revision should not be told it spoke an older one.
		var params struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		if len(req.Params) > 0 && json.Unmarshal(req.Params, &params) == nil && params.ProtocolVersion != "" {
			out.ProtocolVersion = params.ProtocolVersion
		}
		return out, nil

	case "tools/list":
		return mcpToolList{Tools: []mcpTool{introspectTool(), explainTool()}}, nil

	case "tools/call":
		var params struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			return nil, &rpcError{Code: -32602, Message: "tools/call expects {name, arguments}"}
		}
		var args struct {
			Preset string `json:"preset"`
			Table  string `json:"table"`
		}
		if len(params.Arguments) > 0 {
			if err := json.Unmarshal(params.Arguments, &args); err != nil {
				return nil, &rpcError{Code: -32602, Message: "arguments must be an object"}
			}
		}
		switch params.Name {
		case mcpToolName:
			catalog, ok := mcpCatalog(strings.TrimSpace(args.Preset))
			if !ok {
				return nil, &rpcError{Code: -32602, Message: "unknown preset; choose one of " + strings.Join(mcpPresets(), ", ")}
			}
			return mcpCallResult{
				Content:           []mcpContent{{Type: "text", Text: string(catalog)}},
				StructuredContent: catalog,
			}, nil

		case mcpExplainToolName:
			plan, rpcErr := explainPlan(strings.TrimSpace(args.Preset), strings.TrimSpace(args.Table))
			if rpcErr != nil {
				return nil, rpcErr
			}
			encoded, err := json.Marshal(plan)
			if err != nil {
				return nil, &rpcError{Code: -32603, Message: "could not encode plan metadata"}
			}
			return mcpCallResult{
				Content:           []mcpContent{{Type: "text", Text: string(encoded)}},
				StructuredContent: encoded,
			}, nil
		}
		return nil, &rpcError{Code: -32602, Message: "unknown tool " + quote(params.Name) + ": this server serves only " + mcpToolName + " and " + mcpExplainToolName}
	}

	return nil, &rpcError{Code: -32601, Message: "method not found: " + quote(req.Method)}
}

// mcpCatalog returns one embedded catalog verbatim. Parsing keeps only the two
// preset keys; the value bytes are served as-is, so a field the fixture does not
// have cannot be invented at runtime.
func mcpCatalog(preset string) (json.RawMessage, bool) {
	if preset == "" {
		preset = mcpDefaultPreset
	}
	var catalogs map[string]json.RawMessage
	if err := json.Unmarshal(mcpFixture, &catalogs); err != nil {
		return nil, false
	}
	catalog, ok := catalogs[preset]
	return catalog, ok
}

func mcpPresets() []string {
	var catalogs map[string]json.RawMessage
	_ = json.Unmarshal(mcpFixture, &catalogs)
	return slices.Sorted(maps.Keys(catalogs))
}

// quote renders an untrusted method or tool name as a JSON string, so it cannot
// break the JSON-RPC error message it is embedded in.
func quote(s string) string {
	encoded, err := json.Marshal(s)
	if err != nil {
		return `""`
	}
	return string(encoded)
}
