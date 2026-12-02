"""Agent and step spans with causal identity.

The model, in short:

- ``agent(name)`` opens one agent *instance*. Every call gets a fresh
  instance id, even for the same agent name. That fixes the 273 bug where two
  parallel runs of one agent shared a vector clock.
- ``step(name)`` is one unit of work inside the current instance (an LLM call,
  a tool call, a join). It ticks the instance's clock.
- When an agent instance finishes, its caller's clock absorbs the child's
  clock. So the caller's next step "knows" the child finished. If two
  children ran in parallel, that next step is causally after both: the engine
  sees fan-in without you saying anything.
- You can also say it out loud with ``after=``, ``retry_of=`` and
  ``handoff_from=``. Those become typed span links that any OTel backend keeps.

Threads: OTel and this module both use contextvars. ThreadPoolExecutor does
not copy them, so submit ``clew.wrap(fn)`` instead of ``fn``. asyncio tasks
copy context on their own.
"""

from __future__ import annotations

import contextvars
import secrets
import threading
from collections.abc import Callable, Iterator, Sequence
from contextlib import contextmanager
from dataclasses import dataclass, field
from typing import Any, TypeVar

from opentelemetry import trace
from opentelemetry.trace import Link, Span, SpanKind, Status, StatusCode

from . import semconv as sc
from .clock import Clock, format_clock, merge, tick

_TRACER_NAME = "clew"


@dataclass
class _Instance:
    id: str
    name: str
    caller: _Instance | None
    clock: Clock = field(default_factory=dict)
    lock: threading.Lock = field(default_factory=threading.Lock)

    def advance(self, *extra: Clock) -> Clock:
        """Merge in extra clocks, tick our own counter, return the new clock."""
        with self.lock:
            self.clock = tick(merge(self.clock, *extra), self.id)
            return dict(self.clock)

    def absorb(self, other: Clock) -> None:
        with self.lock:
            self.clock = merge(self.clock, other)

    def snapshot(self) -> Clock:
        with self.lock:
            return dict(self.clock)


_current: contextvars.ContextVar[_Instance | None] = contextvars.ContextVar("clew_instance", default=None)
# Set by wrap(): the caller and its clock at the moment work was handed to another thread.
_dispatched: contextvars.ContextVar[tuple[_Instance, Clock] | None] = contextvars.ContextVar(
    "clew_dispatched", default=None
)


@dataclass(frozen=True)
class SpanRef:
    """A finished or running span you can point at later (after=, retry_of=, handoff_from=)."""

    span: Span
    clock: Clock
    instance_id: str

    @property
    def context(self) -> trace.SpanContext:
        return self.span.get_span_context()


def _new_instance_id() -> str:
    return secrets.token_hex(8)


def _links(after: Sequence[SpanRef], retry_of: SpanRef | None, handoff_from: SpanRef | None) -> list[Link]:
    links = []
    # One predecessor is a data dependency. Two or more are parallel branches joining.
    after_type = sc.EDGE_FAN_IN if len(after) >= 2 else sc.EDGE_DATA_DEP
    for ref in after:
        links.append(Link(ref.context, {sc.CAUSAL_EDGE_TYPE: after_type}))
    if retry_of is not None:
        links.append(Link(retry_of.context, {sc.CAUSAL_EDGE_TYPE: sc.EDGE_RETRY}))
    if handoff_from is not None:
        links.append(Link(handoff_from.context, {sc.CAUSAL_EDGE_TYPE: sc.EDGE_HANDOFF}))
    return links


def _extra_clocks(
    after: Sequence[SpanRef], retry_of: SpanRef | None, handoff_from: SpanRef | None
) -> list[Clock]:
    refs = [*after, *(r for r in (retry_of, handoff_from) if r is not None)]
    return [r.clock for r in refs]


@contextmanager
def agent(
    name: str,
    *,
    after: Sequence[SpanRef] = (),
    handoff_from: SpanRef | None = None,
    attributes: dict[str, Any] | None = None,
) -> Iterator[SpanRef]:
    """Run one agent invocation. Yields a SpanRef for its invoke_agent span."""
    caller = _current.get()
    inst = _Instance(id=_new_instance_id(), name=name, caller=caller)
    start = [_start_clock(caller)] if caller is not None else []
    clock = inst.advance(*start, *_extra_clocks(after, None, handoff_from))

    attrs: dict[str, Any] = {
        sc.GEN_AI_OPERATION_NAME: sc.OP_INVOKE_AGENT,
        sc.GEN_AI_AGENT_NAME: name,
        sc.AGENT_INSTANCE_ID: inst.id,
        sc.CAUSAL_CLOCK: format_clock(clock),
    }
    attrs.update(attributes or {})
    tracer = trace.get_tracer(_TRACER_NAME)
    token = _current.set(inst)
    dispatch_token = _dispatched.set(None)  # only the first agent in a wrapped call uses it
    try:
        with tracer.start_as_current_span(
            f"{sc.OP_INVOKE_AGENT} {name}",
            kind=SpanKind.INTERNAL,
            attributes=attrs,
            links=_links(after, None, handoff_from),
            record_exception=True,
            set_status_on_exception=True,
        ) as span:
            yield SpanRef(span=span, clock=clock, instance_id=inst.id)
    finally:
        _dispatched.reset(dispatch_token)
        _current.reset(token)
        if caller is not None:
            # The caller has now seen everything this instance did.
            caller.absorb(inst.clock)


@contextmanager
def step(
    name: str,
    *,
    operation: str | None = None,
    after: Sequence[SpanRef] = (),
    retry_of: SpanRef | None = None,
    attempt: int | None = None,
    loop_id: str | None = None,
    iteration: int | None = None,
    attributes: dict[str, Any] | None = None,
) -> Iterator[SpanRef]:
    """One unit of work inside the current agent: an LLM call, a tool call, a join.

    Outside any agent it still works; it just gets its own one-off instance.
    """
    if retry_of is not None and attempt is None:
        raise ValueError("retry_of needs attempt= (1 for the first retry)")
    if iteration is not None and loop_id is None:
        raise ValueError("iteration needs loop_id=")

    inst = _current.get()
    in_agent = inst is not None
    if inst is None:
        inst = _Instance(id=_new_instance_id(), name=name, caller=None)
    clock = inst.advance(*_extra_clocks(after, retry_of, None))

    attrs: dict[str, Any] = {
        sc.AGENT_INSTANCE_ID: inst.id,
        sc.CAUSAL_CLOCK: format_clock(clock),
    }
    if in_agent:
        attrs[sc.GEN_AI_AGENT_NAME] = inst.name
    if operation:
        attrs[sc.GEN_AI_OPERATION_NAME] = operation
    if attempt is not None:
        attrs[sc.CAUSAL_ATTEMPT] = attempt
    if loop_id is not None:
        attrs[sc.CAUSAL_LOOP_ID] = loop_id
    if iteration is not None:
        attrs[sc.CAUSAL_LOOP_ITERATION] = iteration
    attrs.update(attributes or {})

    tracer = trace.get_tracer(_TRACER_NAME)
    with tracer.start_as_current_span(
        name,
        kind=SpanKind.INTERNAL,
        attributes=attrs,
        links=_links(after, retry_of, None),
        record_exception=True,
        set_status_on_exception=True,
    ) as span:
        yield SpanRef(span=span, clock=clock, instance_id=inst.id)


def decision(
    type: str,  # noqa: A002 - matches the attribute name
    selected: str,
    *,
    candidates: Sequence[str] | None = None,
    confidence: float | None = None,
    rationale: str | None = None,
    record_rationale: bool = False,
) -> None:
    """Record a decision on the current span as a clew.decision event.

    The rationale can hold model output, so it is dropped unless record_rationale=True.
    """
    if confidence is not None and not 0.0 <= confidence <= 1.0:
        raise ValueError("confidence must be between 0 and 1")
    attrs: dict[str, Any] = {sc.DECISION_TYPE: type, sc.DECISION_SELECTED: selected}
    if candidates is not None:
        attrs[sc.DECISION_CANDIDATES] = list(candidates)
    if confidence is not None:
        attrs[sc.DECISION_CONFIDENCE] = float(confidence)
    if rationale is not None and record_rationale:
        attrs[sc.DECISION_RATIONALE] = rationale
    trace.get_current_span().add_event(sc.DECISION_EVENT, attrs)


def mark_error(ref: SpanRef, message: str) -> None:
    """Mark a span failed without raising (e.g. a tool returned an error payload)."""
    ref.span.set_status(Status(StatusCode.ERROR, message))


T = TypeVar("T")


def _start_clock(caller: _Instance) -> Clock:
    """Where a new child agent starts from.

    If this thread was handed work through wrap(), use the caller's clock from
    that moment. Reading it now would be wrong: a sibling may have finished in
    the meantime, and we'd record the two as sequential when they were dispatched
    together.
    """
    d = _dispatched.get()
    if d is not None and d[0] is caller:
        return d[1]
    return caller.snapshot()


def wrap(fn: Callable[..., T]) -> Callable[..., T]:
    """Carry the current context into another thread: pool.submit(clew.wrap(fn), ...).

    Call it when you hand the work off, not earlier: it records the caller's
    clock at that moment.
    """
    ctx = contextvars.copy_context()
    inst = _current.get()
    snap = inst.snapshot() if inst is not None else None

    def run(*args: Any, **kwargs: Any) -> T:
        # A fresh copy per call, so the same wrapped fn can run in two threads at once.
        c = ctx.copy()
        if inst is not None:
            c.run(_dispatched.set, (inst, snap))
        return c.run(fn, *args, **kwargs)

    return run
