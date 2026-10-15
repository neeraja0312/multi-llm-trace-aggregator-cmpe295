"""Wire OpenTelemetry to a Clew receiver."""

from __future__ import annotations

import os

from opentelemetry import trace
from opentelemetry.sdk.resources import Resource
from opentelemetry.sdk.trace import TracerProvider
from opentelemetry.sdk.trace.export import BatchSpanProcessor, SpanExporter

from . import semconv as sc

_provider: TracerProvider | None = None


def init(
    *,
    service_name: str,
    endpoint: str | None = None,
    api_key: str | None = None,
    protocol: str = "grpc",
    insecure: bool = True,
    exporter: SpanExporter | None = None,
) -> TracerProvider:
    """Set up tracing. Call once at startup.

    endpoint: host:port for grpc (default localhost:4317), or a full URL for
    http (default http://localhost:4318/v1/traces). CLEW_ENDPOINT overrides.
    api_key: sent as "Authorization: Bearer <key>". CLEW_API_KEY overrides.
    exporter: pass your own (tests use InMemorySpanExporter).
    """
    global _provider
    api_key = os.environ.get("CLEW_API_KEY", api_key)
    endpoint = os.environ.get("CLEW_ENDPOINT", endpoint)
    headers = {"authorization": f"Bearer {api_key}"} if api_key else {}

    if exporter is None:
        if protocol == "grpc":
            from opentelemetry.exporter.otlp.proto.grpc.trace_exporter import OTLPSpanExporter as GrpcExporter

            exporter = GrpcExporter(endpoint=endpoint or "localhost:4317", insecure=insecure, headers=headers)
        elif protocol == "http":
            from opentelemetry.exporter.otlp.proto.http.trace_exporter import OTLPSpanExporter as HttpExporter

            exporter = HttpExporter(endpoint=endpoint or "http://localhost:4318/v1/traces", headers=headers)
        else:
            raise ValueError("protocol must be 'grpc' or 'http'")

    resource = Resource.create({"service.name": service_name, "clew.semconv.version": sc.SEMCONV_VERSION})
    provider = TracerProvider(resource=resource)
    provider.add_span_processor(BatchSpanProcessor(exporter))
    trace.set_tracer_provider(provider)
    _provider = provider
    return provider


def shutdown() -> None:
    """Flush and stop. Call before the process exits or spans are lost."""
    if _provider is not None:
        _provider.shutdown()
