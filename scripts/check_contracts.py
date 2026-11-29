#!/usr/bin/env python3
"""Structural checks for the published contracts.

Shortcut: this validates shape and hygiene, not JSON Schema conformance; swap in
a real validator once the contracts start carrying conditional rules.
"""

import json
import pathlib
import sys

ROOT = pathlib.Path(__file__).resolve().parent.parent
STATIC = ROOT / "static"
errors: list[str] = []


def load(path: pathlib.Path):
    try:
        return json.loads(path.read_text())
    except Exception as exc:  # noqa: BLE001 - reported as a contract error
        errors.append(f"{path.relative_to(ROOT)}: {exc}")
        return None


def check_manifest() -> None:
    data = load(STATIC / "agent-manifest.json")
    if not data:
        return
    for key in ("manifest_version", "network", "execution", "peers"):
        if key not in data:
            errors.append(f"agent-manifest.json missing {key}")
    network = data.get("network", {})
    for key in ("front_agent", "network_definition"):
        if key not in network:
            errors.append(f"agent-manifest.json missing network.{key}")
    if data.get("cors", {}).get("access_control_allow_origin") != "*":
        errors.append("agent-manifest.json must publish access_control_allow_origin=*")


def check_network() -> None:
    data = load(STATIC / "dalangs_network.json")
    if not data:
        return
    agents = data.get("agents", [])
    names = [agent.get("name") for agent in agents]
    if data.get("front_agent") not in names:
        errors.append("dalangs_network.json front_agent is not a declared agent")
    if len(names) != len(set(names)):
        errors.append("dalangs_network.json has duplicate agent names")
    if data.get("resolution", {}).get("includes"):
        errors.append("dalangs_network.json must stay resolved (no includes)")
    for agent in agents:
        for key in ("name", "instructions", "input_schema", "output_schema"):
            if key not in agent:
                errors.append(f"agent {agent.get('name')} missing {key}")
    if not data.get("tools"):
        errors.append("dalangs_network.json declares no tools")


def check_presets() -> None:
    for preset in sorted((STATIC / "presets").glob("*.json")):
        data = load(preset)
        if not data:
            continue
        if not data.get("tables"):
            errors.append(f"{preset.name}: no tables")
        for table in data.get("tables", []):
            rows = table.get("rows", 0)
            if rows <= 0 or not table.get("columns"):
                errors.append(f"{preset.name}: table {table.get('name')} has no stats")
            if rows > 100_000_000:
                errors.append(f"{preset.name}: table {table.get('name')} row count implausible")


CORE_METRICS = (
    "wasm_exec_duration_ms",
    "js_wasm_bridge_overhead_ms",
    "wasm_linear_memory_pages",
    "agent_loop_total_ms",
    "operation_outcome_status",
)
EMITTERS = {"wasm_worker", "runtime", "ui"}
CREDENTIAL_WORDS = ("key", "secret", "password", "credential", "apikey")


def check_telemetry() -> None:
    data = load(STATIC / "telemetry.json")
    if not data:
        return
    metrics = data.get("metrics", [])
    names = [m.get("name") for m in metrics]
    for core in CORE_METRICS:
        if core not in names:
            errors.append(f"telemetry.json missing core metric {core}")
    if len(names) != len(set(names)):
        errors.append("telemetry.json has duplicate metric names")
    for metric in metrics:
        name = metric.get("name", "")
        for field in ("name", "unit", "emitted_by", "phase"):
            if not metric.get(field):
                errors.append(f"telemetry.json metric {name or '<unnamed>'} missing {field}")
        if metric.get("emitted_by") not in EMITTERS:
            errors.append(f"telemetry.json metric {name} has unknown emitter {metric.get('emitted_by')}")
        if any(word in name for word in CREDENTIAL_WORDS):
            errors.append(f"telemetry.json metric {name} names a credential; telemetry must not carry secrets")
    if not data.get("rules", {}).get("credentials"):
        errors.append("telemetry.json must state the credential rule")


def check_hygiene() -> None:
    for path in STATIC.rglob("*.json"):
        text = path.read_text()
        if "/home/" in text or "file://" in text:
            errors.append(f"{path.relative_to(ROOT)}: absolute local path leaked")


def main() -> int:
    if not STATIC.is_dir():
        print("  skip: no static/ directory")
        return 0
    check_manifest()
    check_network()
    check_presets()
    check_telemetry()
    check_hygiene()
    for error in errors:
        print(f"  {error}")
    return 1 if errors else 0


if __name__ == "__main__":
    sys.exit(main())
