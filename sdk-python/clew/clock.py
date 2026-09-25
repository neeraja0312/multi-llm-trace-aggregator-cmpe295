"""Vector clocks keyed by agent instance id. Same rules as engine/causal/clock.go."""

from __future__ import annotations

from collections.abc import Mapping

Clock = dict[str, int]


def merge(*clocks: Mapping[str, int]) -> Clock:
    """Component-wise max. Inputs are not changed."""
    out: Clock = {}
    for c in clocks:
        for k, v in c.items():
            if v > out.get(k, 0):
                out[k] = v
    return out


def tick(clock: Mapping[str, int], key: str) -> Clock:
    out = dict(clock)
    out[key] = out.get(key, 0) + 1
    return out


def precedes(a: Mapping[str, int], b: Mapping[str, int]) -> bool:
    """a happened before b."""
    strict = False
    for k in set(a) | set(b):
        av, bv = a.get(k, 0), b.get(k, 0)
        if av > bv:
            return False
        if av < bv:
            strict = True
    return strict


def format_clock(clock: Mapping[str, int]) -> str:
    """Wire form for clew.causal.clock: "id:n,id:n", keys sorted."""
    return ",".join(f"{k}:{clock[k]}" for k in sorted(clock))


def parse_clock(s: str) -> Clock:
    if not s:
        return {}
    out: Clock = {}
    for part in s.split(","):
        k, sep, v = part.partition(":")
        if not sep or not k:
            raise ValueError(f"bad clock entry {part!r}")
        out[k] = int(v)
    return out
