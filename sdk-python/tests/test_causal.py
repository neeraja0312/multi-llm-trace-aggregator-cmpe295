from concurrent.futures import ThreadPoolExecutor

import pytest
from conftest import by_name

import clew
from clew import semconv as sc
from clew.clock import format_clock, parse_clock, precedes
from clew.conformance import check_payload
from clew.otlpjson import to_otlp_json


def clock_of(span):
    return parse_clock(span.attributes[sc.CAUSAL_CLOCK])


def edge_types(span):
    return [link.attributes[sc.CAUSAL_EDGE_TYPE] for link in span.links]


def run_fan_out(n_workers=2, pool_size=None):
    """planner -> N parallel 'researcher' runs -> summarize."""

    def search(i):
        with clew.agent("researcher"):
            with clew.step(f"search {i}", operation="execute_tool"):
                pass

    with clew.agent("planner"):
        with clew.step("plan", operation="chat"):
            pass
        with ThreadPoolExecutor(pool_size or n_workers) as pool:
            list(pool.map(clew.wrap(search), range(n_workers)))
        with clew.step("summarize", operation="chat"):
            pass


def test_same_agent_in_parallel_gets_different_instances(spans):
    # One thread: the second run always starts after the first ended. They were
    # still dispatched together, so their clocks must say concurrent.
    run_fan_out(2, pool_size=1)
    researchers = by_name(spans, "invoke_agent researcher")
    ids = {s.attributes[sc.AGENT_INSTANCE_ID] for s in researchers}
    assert len(ids) == 2, "two runs of one agent must not share an instance id"

    # And their clocks are concurrent: neither happened before the other.
    a, b = (clock_of(s) for s in researchers)
    assert not precedes(a, b) and not precedes(b, a)


def test_step_after_parallel_children_is_after_both(spans):
    run_fan_out(3)
    summarize = clock_of(by_name(spans, "summarize")[0])
    for i in range(3):
        search = clock_of(by_name(spans, f"search {i}")[0])
        assert precedes(search, summarize), f"search {i} should happen before summarize"


def test_all_spans_share_one_trace_across_threads(spans):
    run_fan_out()
    assert len({s.context.trace_id for s in spans.get_finished_spans()}) == 1


def test_after_links_are_typed(spans):
    with clew.agent("a"):
        with clew.step("x") as x:
            pass
        with clew.step("y") as y:
            pass
        with clew.step("one", after=[x]):
            pass
        with clew.step("two", after=[x, y]):
            pass
    assert edge_types(by_name(spans, "one")[0]) == [sc.EDGE_DATA_DEP]
    assert edge_types(by_name(spans, "two")[0]) == [sc.EDGE_FAN_IN, sc.EDGE_FAN_IN]


def test_retry(spans):
    with clew.agent("a"):
        with clew.step("call tool", operation="execute_tool") as first:
            clew.mark_error(first, "timeout")
        with clew.step("call tool", operation="execute_tool", retry_of=first, attempt=1):
            pass
    first_span, second = by_name(spans, "call tool")
    assert edge_types(second) == [sc.EDGE_RETRY]
    assert second.links[0].context.span_id == first_span.context.span_id
    assert second.attributes[sc.CAUSAL_ATTEMPT] == 1
    assert precedes(clock_of(first_span), clock_of(second))

    with pytest.raises(ValueError, match="attempt"):
        with clew.step("bad", retry_of=first):
            pass


def test_handoff(spans):
    with clew.agent("runner"):
        with clew.agent("triage"):
            with clew.step("classify") as c:
                pass
        with clew.agent("billing", handoff_from=c):
            pass
    billing = by_name(spans, "invoke_agent billing")[0]
    assert edge_types(billing) == [sc.EDGE_HANDOFF]


def test_decision_event_drops_rationale_by_default(spans):
    with clew.agent("a"):
        with clew.step("route"):
            clew.decision(
                "route", "search", candidates=["search", "answer"], confidence=0.7, rationale="secret"
            )
    ev = by_name(spans, "route")[0].events[0]
    assert ev.name == sc.DECISION_EVENT
    assert ev.attributes[sc.DECISION_SELECTED] == "search"
    assert sc.DECISION_RATIONALE not in ev.attributes

    with pytest.raises(ValueError):
        clew.decision("route", "x", confidence=1.5)


def test_everything_the_sdk_emits_conforms(spans):
    run_fan_out()
    with clew.agent("loop"):
        for i in range(2):
            with clew.step("draft", loop_id="l1", iteration=i):
                clew.decision("stop", "continue")
    assert check_payload(to_otlp_json(spans.get_finished_spans())) == []


def test_conformance_catches_bad_values():
    bad = {
        "resourceSpans": [
            {
                "scopeSpans": [
                    {
                        "spans": [
                            {
                                "spanId": "01",
                                "attributes": [
                                    {
                                        "key": "gen_ai.operation.name",
                                        "value": {"stringValue": "invoke_agent"},
                                    },
                                    {"key": "clew.causal.clock", "value": {"stringValue": "not a clock"}},
                                    {"key": "clew.made.up", "value": {"stringValue": "x"}},
                                ],
                                "links": [
                                    {
                                        "attributes": [
                                            {
                                                "key": "clew.causal.edge_type",
                                                "value": {"stringValue": "sideways"},
                                            }
                                        ]
                                    }
                                ],
                            }
                        ]
                    }
                ]
            }
        ]
    }
    errs = "\n".join(check_payload(bad))
    assert "instance-on-agent-spans" in errs
    assert "clew.causal.clock" in errs
    assert "unknown attribute clew.made.up" in errs
    assert "sideways" in errs


def test_clock_wire_format_matches_go():
    # Same string engine/causal/clock_test.go expects.
    assert format_clock({"b#2": 3, "a#1": 1}) == "a#1:1,b#2:3"
    assert parse_clock("a#1:1,b#2:3") == {"a#1": 1, "b#2": 3}
