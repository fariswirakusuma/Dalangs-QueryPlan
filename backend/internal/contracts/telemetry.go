package contracts

import (
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/fariswirakusuma/Dalangs-QueryPlan-Agentic/internal/rpc"
)

func checkTelemetry(staticDir string) []string {
	var problems []string
	path := filepath.Join(staticDir, "telemetry.json")
	var tm telemetry
	if err := decode(path, &tm); err != nil {
		return []string{err.Error()}
	}

	declared := map[string]bool{}
	for _, metric := range tm.Metrics {
		if declared[metric.Name] {
			problems = append(problems, fmt.Sprintf("telemetry.json duplicate metric %q", metric.Name))
		}
		declared[metric.Name] = true
		for field, value := range map[string]string{
			"name": metric.Name, "unit": metric.Unit, "emitted_by": metric.EmittedBy, "phase": metric.Phase,
		} {
			if value == "" {
				problems = append(problems, fmt.Sprintf("telemetry.json metric %q missing %s", metric.Name, field))
			}
		}
		if !emitters[metric.EmittedBy] {
			problems = append(problems, fmt.Sprintf("telemetry.json metric %q has unknown emitter %q", metric.Name, metric.EmittedBy))
		}
		lower := strings.ToLower(metric.Name)
		for _, word := range credentialWords {
			if strings.Contains(lower, word) {
				problems = append(problems, fmt.Sprintf("telemetry.json metric %q names a credential; telemetry must not carry secrets", metric.Name))
				break
			}
		}
	}
	for _, core := range coreMetrics {
		if !declared[core] {
			problems = append(problems, fmt.Sprintf("telemetry.json missing core metric %s", core))
		}
	}
	if tm.Rules.Credentials == "" {
		problems = append(problems, "telemetry.json must state the credential rule")
	}
	return append(problems, checkTelemetryBridge(tm)...)
}

// checkTelemetryBridge keeps web/static/telemetry.json and rpc.Meta from drifting:
// every wasm_worker metric must exist on Meta, and a live response must carry a
// finite, non-negative value for each declared field.

func checkTelemetryBridge(tm telemetry) []string {
	var problems []string

	declared := map[string]bool{}
	typ := reflect.TypeOf(rpc.Meta{})
	for i := 0; i < typ.NumField(); i++ {
		name := strings.Split(typ.Field(i).Tag.Get("json"), ",")[0]
		declared[name] = true
	}
	for _, metric := range tm.Metrics {
		if metric.EmittedBy == "wasm_worker" && !declared[metric.Name] {
			problems = append(problems, fmt.Sprintf(
				"telemetry.json metric %s is emitted_by wasm_worker but rpc.Meta has no field for it", metric.Name))
		}
	}

	probe := rpc.Handle(`{"id":"contract-probe","method":"parseCatalog","params":{"format":"csv","table":"probe","content":"a\n1\n"}}`)
	var resp rpc.Response
	if err := json.Unmarshal([]byte(probe), &resp); err != nil {
		return append(problems, fmt.Sprintf("rpc meta probe: %v", err))
	}
	if resp.Meta == nil {
		return append(problems, "rpc responses carry no meta block")
	}
	body, err := json.Marshal(resp.Meta)
	if err != nil {
		return append(problems, fmt.Sprintf("rpc meta encode: %v", err))
	}
	var values map[string]float64
	if err := json.Unmarshal(body, &values); err != nil {
		return append(problems, fmt.Sprintf("rpc meta decode: %v", err))
	}
	for name := range declared {
		value, ok := values[name]
		if !ok {
			problems = append(problems, fmt.Sprintf("rpc.Meta field %s is missing from the response", name))
			continue
		}
		if math.IsNaN(value) || math.IsInf(value, 0) || value < 0 {
			problems = append(problems, fmt.Sprintf("rpc.Meta field %s is not a valid metric: %v", name, value))
		}
	}
	return problems
}
