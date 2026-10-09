"""Run the 273 parent inference on a JSON corpus and print the parent lists.

Input: {"scenario name": [span, ...], ...} where each span has the dag.Span fields.
Output: {"scenario name": {"span_id": [parent ids in order], ...}, ...}

Called by engine/causal/oracle_test.go. Standard library only.
"""
import json
import os
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from dag import Span, reconstruct_dag  # noqa: E402


def main(src: str, dst: str) -> None:
    with open(src) as f:
        corpus = json.load(f)
    out = {}
    for name, spans in corpus.items():
        nodes = reconstruct_dag([Span(**s) for s in spans])
        out[name] = {sid: n.parent_ids for sid, n in nodes.items()}
    with open(dst, "w") as f:
        json.dump(out, f)


if __name__ == "__main__":
    main(sys.argv[1], sys.argv[2])
