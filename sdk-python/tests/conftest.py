import pytest
from opentelemetry import trace
from opentelemetry.sdk.trace import TracerProvider
from opentelemetry.sdk.trace.export import SimpleSpanProcessor
from opentelemetry.sdk.trace.export.in_memory_span_exporter import InMemorySpanExporter

_exporter = InMemorySpanExporter()
_provider = TracerProvider()
_provider.add_span_processor(SimpleSpanProcessor(_exporter))
# OTel only lets you set the global provider once per process.
trace.set_tracer_provider(_provider)


@pytest.fixture
def spans():
    """Finished spans from this test, by name lookup helpers."""
    _exporter.clear()
    yield _exporter
    _exporter.clear()


def by_name(exporter, name):
    found = [s for s in exporter.get_finished_spans() if s.name == name]
    assert found, f"no span named {name!r}"
    return found
