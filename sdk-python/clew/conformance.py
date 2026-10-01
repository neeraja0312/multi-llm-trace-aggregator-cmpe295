"""Conformance kit v0: checks clew.* attributes in OTLP/JSON against contract 1.

    python -m clew.conformance file.json [file.json ...]

Exit code 0 means every file passed. Only clew.* keys and the contract's
rules are checked; everything else in the payload is left alone.
"""

from __future__ import annotations

import json
import re
import sys
from importlib import resources
from pathlib import Path
from typing import Any


def load_registry() -> dict[str, Any]:
    # Inside an installed wheel the file is packaged; in the repo, read the contract directly.
    packaged = resources.files("clew").joinpath("_attributes.json")
    if packaged.is_file():
        return json.loads(packaged.read_text())
    repo = Path(__file__).resolve().parents[2] / "contracts" / "semconv" / "attributes.json"
    return json.loads(repo.read_text())


def _value(v: dict[str, Any]) -> tuple[str, Any]:
    """OTLP/JSON AnyValue -> (type name, python value)."""
    if "stringValue" in v:
        return "string", v["stringValue"]
    if "intValue" in v:
        return "int", int(v["intValue"])  # OTLP/JSON sends int64 as a string
    if "doubleValue" in v:
        return "double", float(v["doubleValue"])
    if "boolValue" in v:
        return "bool", v["boolValue"]
    if "arrayValue" in v:
        items = [_value(x) for x in v["arrayValue"].get("values", [])]
        if all(t == "string" for t, _ in items):
            return "string[]", [x for _, x in items]
        return "array", [x for _, x in items]
    return "unknown", None


def _attrs(kvs: list[dict[str, Any]] | None) -> dict[str, tuple[str, Any]]:
    return {kv["key"]: _value(kv.get("value", {})) for kv in kvs or []}


def _check(key: str, typ: str, val: Any, rule: dict[str, Any]) -> str | None:
    want = rule["type"]
    if want == "double" and typ == "int":
        typ, val = "double", float(val)
    if typ != want:
        return f"{key}: type {typ}, want {want}"
    if "enum" in rule and val not in rule["enum"]:
        return f"{key}: {val!r} not in {rule['enum']}"
    if "minLength" in rule and len(val) < rule["minLength"]:
        return f"{key}: empty"
    if "pattern" in rule and not re.fullmatch(rule["pattern"], val):
        return f"{key}: {val!r} does not match {rule['pattern']}"
    if "minimum" in rule and val < rule["minimum"]:
        return f"{key}: {val} < {rule['minimum']}"
    if "maximum" in rule and val > rule["maximum"]:
        return f"{key}: {val} > {rule['maximum']}"
    return None


def check_span(span: dict[str, Any], reg: dict[str, Any]) -> list[str]:
    errs: list[str] = []
    sid = span.get("spanId", "?")
    attrs = _attrs(span.get("attributes"))

    for key, (typ, val) in attrs.items():
        if not key.startswith("clew."):
            continue
        rule = reg["span"].get(key)
        if rule is None:
            errs.append(f"span {sid}: unknown attribute {key}")
        elif (e := _check(key, typ, val, rule)) is not None:
            errs.append(f"span {sid}: {e}")

    link_attrs = [_attrs(link.get("attributes")) for link in span.get("links", [])]
    for la in link_attrs:
        for key, (typ, val) in la.items():
            if not key.startswith("clew."):
                continue
            rule = reg["link"].get(key)
            if rule is None:
                errs.append(f"span {sid} link: unknown attribute {key}")
            elif (e := _check(key, typ, val, rule)) is not None:
                errs.append(f"span {sid} link: {e}")

    for ev in span.get("events", []):
        name = ev.get("name", "")
        spec = reg["events"].get(name)
        if spec is None:
            continue
        ea = _attrs(ev.get("attributes"))
        for req in spec["required"]:
            if req not in ea:
                errs.append(f"span {sid} event {name}: missing {req}")
        for key, (typ, val) in ea.items():
            rule = spec["attributes"].get(key)
            if rule is None:
                errs.append(f"span {sid} event {name}: unknown attribute {key}")
            elif (e := _check(key, typ, val, rule)) is not None:
                errs.append(f"span {sid} event {name}: {e}")

    for r in reg["rules"]:
        w = r["when"]
        hit = False
        if "span_attribute" in w:
            hit = attrs.get(w["span_attribute"], (None, None))[1] == w["equals"]
        elif "span_attribute_present" in w:
            hit = w["span_attribute_present"] in attrs
        elif "link_attribute" in w:
            hit = any(la.get(w["link_attribute"], (None, None))[1] == w["equals"] for la in link_attrs)
        if hit and r["require_span_attribute"] not in attrs:
            errs.append(f"span {sid}: rule {r['id']}: missing {r['require_span_attribute']}")
    return errs


def check_payload(payload: dict[str, Any], reg: dict[str, Any] | None = None) -> list[str]:
    """Check one OTLP/JSON ExportTraceServiceRequest / TracesData."""
    reg = reg or load_registry()
    errs: list[str] = []
    for rs in payload.get("resourceSpans", []):
        for ss in rs.get("scopeSpans", []):
            for span in ss.get("spans", []):
                errs.extend(check_span(span, reg))
    return errs


def main(argv: list[str] | None = None) -> int:
    argv = sys.argv[1:] if argv is None else argv
    if not argv:
        print(__doc__)
        return 2
    reg = load_registry()
    failed = 0
    for path in argv:
        errs = check_payload(json.loads(Path(path).read_text()), reg)
        if errs:
            failed += 1
            print(f"FAIL {path}")
            for e in errs:
                print(f"  {e}")
        else:
            print(f"ok   {path}")
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main())
