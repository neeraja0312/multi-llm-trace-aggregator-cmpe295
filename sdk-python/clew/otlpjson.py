"""Turn finished OTel spans into OTLP/JSON, the way the OTLP spec writes it.

Used for golden payloads and for running the conformance kit on your own spans.
OTLP/JSON differs from protobuf's default JSON in two ways we fix here:
ids are hex (not base64), and enums are integers.
"""

from __future__ import annotations

import base64
from collections.abc import Sequence
from typing import Any

from google.protobuf.json_format import MessageToDict
from opentelemetry.exporter.otlp.proto.common.trace_encoder import encode_spans
from opentelemetry.sdk.trace import ReadableSpan

_ID_KEYS = {"traceId", "spanId", "parentSpanId"}


def _hex_ids(node: Any) -> Any:
    if isinstance(node, dict):
        return {
            k: base64.b64decode(v).hex() if k in _ID_KEYS and isinstance(v, str) else _hex_ids(v)
            for k, v in node.items()
        }
    if isinstance(node, list):
        return [_hex_ids(x) for x in node]
    return node


def to_otlp_json(spans: Sequence[ReadableSpan]) -> dict[str, Any]:
    req = encode_spans(spans)
    return _hex_ids(MessageToDict(req, use_integers_for_enums=True))
