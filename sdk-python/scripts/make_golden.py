"""Regenerate contracts/semconv/golden/*.json from the SDK.

    .venv/bin/python scripts/make_golden.py

Run it when contract 1 changes, and commit the result in the same PR.
Ids and timestamps are random each run; reviewers should diff the shape, not the ids.
"""

from __future__ import annotations

import json
from pathlib import Path

from opentelemetry import trace
from opentelemetry.sdk.resources import Resource
from opentelemetry.sdk.trace import TracerProvider
from opentelemetry.sdk.trace.export import SimpleSpanProcessor
from opentelemetry.sdk.trace.export.in_memory_span_exporter import InMemorySpanExporter

import clew
from clew.otlpjson import to_otlp_json

OUT = Path(__file__).resolve().parents[2] / "contracts" / "semconv" / "golden"


def fan_in():
    with clew.agent("planner"):
        with clew.agent("researcher"):
            with clew.step("search flights", operation="execute_tool") as a:
                pass
        with clew.agent("researcher"):
            with clew.step("search hotels", operation="execute_tool") as b:
                pass
        with clew.step("summarize", operation="chat", after=[a, b]):
            pass


def retry():
    with clew.agent("booker"):
        with clew.step("book", operation="execute_tool") as first:
            clew.mark_error(first, "HTTP 503")
        with clew.step("book", operation="execute_tool", retry_of=first, attempt=1):
            pass


def handoff():
    with clew.agent("runner"):
        with clew.agent("triage"):
            with clew.step("classify", operation="chat") as c:
                clew.decision("handoff", "billing", candidates=["billing", "tech"], confidence=0.92)
        with clew.agent("billing", handoff_from=c):
            with clew.step("refund", operation="execute_tool"):
                pass


def reflection():
    with clew.agent("orchestrator"):
        critique = None
        for i in range(3):
            with clew.agent("writer", after=[critique] if critique else ()):
                with clew.step("draft", operation="chat", loop_id="essay", iteration=i) as d:
                    pass
            with clew.agent("critic"):
                with clew.step("review", operation="chat", loop_id="essay", iteration=i) as critique:
                    clew.decision("stop", "stop" if i == 2 else "revise", candidates=["stop", "revise"])
            _ = d


def main() -> None:
    exporter = InMemorySpanExporter()
    provider = TracerProvider(resource=Resource.create({"service.name": "golden"}))
    provider.add_span_processor(SimpleSpanProcessor(exporter))
    trace.set_tracer_provider(provider)

    OUT.mkdir(parents=True, exist_ok=True)
    for fn in (fan_in, retry, handoff, reflection):
        exporter.clear()
        fn()
        path = OUT / f"{fn.__name__}.json"
        path.write_text(json.dumps(to_otlp_json(exporter.get_finished_spans()), indent=2) + "\n")
        print("wrote", path)


if __name__ == "__main__":
    main()
