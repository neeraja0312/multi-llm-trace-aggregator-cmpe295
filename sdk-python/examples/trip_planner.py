"""A fake multi-agent run with every causal shape in it. No LLM calls.

    CLEW_ENDPOINT=localhost:4317 CLEW_API_KEY=dev-key python examples/trip_planner.py [--runs N]

Planner fans out to three researchers in parallel (two of them the SAME agent),
one tool call fails and is retried, a writer/critic loop runs twice, then the
planner joins everything. Prints each trace id.
"""

import argparse
import random
import time
from concurrent.futures import ThreadPoolExecutor

import clew


def think(lo=0.005, hi=0.03):
    time.sleep(random.uniform(lo, hi))


def research(topic: str) -> None:
    with clew.agent("researcher"):
        with clew.step(f"search {topic}", operation="execute_tool") as first:
            think()
            failed = random.random() < 0.4
            if failed:
                clew.mark_error(first, "search API timed out")
        if failed:
            with clew.step(f"search {topic}", operation="execute_tool", retry_of=first, attempt=1):
                think()
        with clew.step(f"summarize {topic}", operation="chat"):
            think()


def one_run() -> str:
    with clew.agent("planner") as root:
        with clew.step("plan", operation="chat"):
            clew.decision(
                "route", "parallel_research", candidates=["parallel_research", "ask_user"], confidence=0.86
            )
            think()

        with ThreadPoolExecutor(3) as pool:
            list(pool.map(clew.wrap(research), ["flights", "hotels", "budget"]))

        critique = None
        for i in range(2):
            with clew.agent("writer", after=[critique] if critique else ()):
                with clew.step("draft itinerary", operation="chat", loop_id="itinerary", iteration=i):
                    think()
            with clew.agent("critic"):
                with clew.step(
                    "review itinerary", operation="chat", loop_id="itinerary", iteration=i
                ) as critique:
                    clew.decision("stop", "stop" if i == 1 else "revise", candidates=["stop", "revise"])
                    think()

        with clew.step("final answer", operation="chat"):
            think()
        return format(root.span.get_span_context().trace_id, "032x")


def main() -> None:
    ap = argparse.ArgumentParser()
    ap.add_argument("--runs", type=int, default=1)
    args = ap.parse_args()
    clew.init(service_name="trip-planner")
    for _ in range(args.runs):
        print(one_run())
    clew.shutdown()


if __name__ == "__main__":
    main()
