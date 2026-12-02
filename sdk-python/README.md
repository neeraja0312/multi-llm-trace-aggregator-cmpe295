# clew-sdk (Python)

OpenTelemetry tracing for multi-agent LLM apps, plus the causal bits OTel GenAI
can't express yet: fan-in, retries, handoffs, reflection loops, decisions.

Owner: S1 Surface (Saransh in block 1). Spec: [contract 1](../contracts/semconv/clew-causal.md).

## Install (dev)

```bash
cd sdk-python
python3 -m venv .venv && .venv/bin/pip install -e '.[dev]'
.venv/bin/pytest
```

## Use

```python
import clew
from concurrent.futures import ThreadPoolExecutor

clew.init(service_name="trip-planner", endpoint="localhost:4317", api_key="dev-key")

with clew.agent("planner"):
    with clew.step("plan", operation="chat"):
        clew.decision("route", "parallel_search", candidates=["parallel_search", "ask_user"], confidence=0.8)

    def search(kind):
        with clew.agent("researcher"):  # same name twice, two instances
            with clew.step(f"search {kind}", operation="execute_tool"):
                ...

    with ThreadPoolExecutor() as pool:
        list(pool.map(clew.wrap(search), ["flights", "hotels"]))

    with clew.step("summarize", operation="chat"):  # causally after BOTH searches
        ...

clew.shutdown()
```

## The rules

| You write | What it means |
|---|---|
| `agent(name)` | One agent run. New `clew.agent.instance_id` every time. |
| `step(name)` | One unit of work inside the current agent. |
| `after=[a, b]` | This waited on a and b. Two or more → `fan_in` links, one → `data_dep`. |
| `retry_of=prev, attempt=n` | Another try at prev's work. `retry` link. |
| `handoff_from=ref` (on `agent`) | Control came from ref. `handoff` link. |
| `loop_id=, iteration=` | Reflection loop bookkeeping. |
| `decision(type, selected, ...)` | A `clew.decision` event on the current span. |

When an agent finishes, its caller's clock absorbs it. So the caller's next step
is causally after it, even with no `after=`. That's how parallel children turn
into fan-in without extra code.

**Threads:** wrap the function: `pool.submit(clew.wrap(fn))`. asyncio needs nothing.

## Conformance kit v0

```bash
python -m clew.conformance ../contracts/semconv/golden/*.json
```
