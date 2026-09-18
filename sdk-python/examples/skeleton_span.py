"""Walking skeleton (sprint S0): send ONE hardcoded span to the receiver.

    CLEW_ENDPOINT=localhost:4317 CLEW_API_KEY=dev-key python examples/skeleton_span.py

Prints the trace id so you can find it in the console.
"""

from opentelemetry import trace

import clew

clew.init(service_name="skeleton")
tracer = trace.get_tracer("skeleton")
with tracer.start_as_current_span("hello from the walking skeleton") as span:
    span.set_attribute("skeleton.hardcoded", True)
    trace_id = format(span.get_span_context().trace_id, "032x")
clew.shutdown()
print(trace_id)
