#!/usr/bin/env python3
"""Flatten a Harbor/Pier job directory into {jobs}/00-summary/pi-summary.json,
a readable digest carrying the keys a human wants at a glance (reward, cost_usd,
n_steps, cache_hit_rate, exception_info). Nothing here re-judges a task: reward
comes from the runner's verifier_result, tokens from the runner's agent_result.
The official scorer reads the runner's own leaf result.json, and treats a second
result.json anywhere under {jobs} as an ambiguous trial, so this digest must NOT
be written under that name (see the writer below).

Cost: Pi prices a run from its model catalog, and a ``models.json`` custom
provider (Harbor's ``harbor-endpoint``) carries no prices, so Pi reports 0 and
Harbor stores ``cost_usd: null``. In that case the cost is computed from the
runner's own token counts at Kimi K3's Fireworks list prices
(input $3 / cached input $0.30 / output $15 per million tokens, the same prices
Pi's built-in ``fireworks`` catalog entry for kimi-k3 carries) and the summary
says so in ``cost_source``.

Turns: the number of assistant ``message_end`` events in the agent's pi.txt.
"""

from __future__ import annotations

import json
import os
import sys
from pathlib import Path
from typing import Any

PRICES = tuple(float(x) for x in os.environ.get("FH_PRICES", "3,0.30,15").split(","))
PRICE_INPUT, PRICE_CACHED, PRICE_OUTPUT = PRICES


def _reward_of(verifier_result: dict[str, Any] | None) -> float | None:
    rewards = (verifier_result or {}).get("rewards") or {}
    if not rewards:
        return None
    if "reward" in rewards:
        return float(rewards["reward"])
    if "resolved" in rewards:
        return float(rewards["resolved"])
    return float(next(iter(rewards.values())))


def _assistant_turns(pi_txt: Path) -> int | None:
    if not pi_txt.is_file():
        return None
    n = 0
    for line in pi_txt.read_text(errors="replace").splitlines():
        line = line.strip()
        if not line.startswith("{"):
            continue
        try:
            event = json.loads(line)
        except json.JSONDecodeError:
            continue
        if event.get("type") == "message_end" and (event.get("message") or {}).get("role") == "assistant":
            n += 1
    return n


def summarize(jobs_dir: Path, harness: str) -> dict[str, Any]:
    results = [p for p in jobs_dir.rglob("result.json") if "00-summary" not in p.parts]
    results.sort(key=lambda p: p.stat().st_mtime)
    summary: dict[str, Any] = {"source": None, "reward": None, "harness": harness}
    for p in results:
        try:
            doc = json.loads(p.read_text())
        except Exception:
            continue
        if not isinstance(doc, dict) or ("agent_result" not in doc and "verifier_result" not in doc):
            continue
        agent = doc.get("agent_result") or {}
        n_in = int(agent.get("n_input_tokens") or 0)
        n_cached = int(agent.get("n_cache_tokens") or 0)
        n_out = int(agent.get("n_output_tokens") or 0)
        runner_cost = agent.get("cost_usd")
        if isinstance(runner_cost, (int, float)) and runner_cost > 0:
            cost, cost_source = float(runner_cost), "runner"
        elif n_in or n_out:
            cost = ((n_in - n_cached) * PRICE_INPUT + n_cached * PRICE_CACHED + n_out * PRICE_OUTPUT) / 1e6
            cost_source = "tokens x list price"
        else:
            cost, cost_source = None, None
        turns = _assistant_turns(p.parent / "agent" / "pi.txt")
        if turns is None:
            turns = agent.get("n_agent_steps")
        summary = {
            "source": str(p.relative_to(jobs_dir)),
            "harness": harness,
            "agent_info": doc.get("agent_info"),
            "reward": _reward_of(doc.get("verifier_result")),
            "cost_usd": cost,
            "cost_source": cost_source,
            "prices_per_million": {"input": PRICE_INPUT, "cached": PRICE_CACHED, "output": PRICE_OUTPUT},
            "n_steps": turns,
            "n_input_tokens": n_in,
            "n_cache_tokens": n_cached,
            "n_output_tokens": n_out,
            "cache_hit_rate": (n_cached / n_in) if n_in else None,
            "agent_execution": doc.get("agent_execution"),
        }
        if doc.get("exception_info"):
            summary["exception_info"] = doc["exception_info"]
    return summary


if __name__ == "__main__":
    if len(sys.argv) < 2:
        print("usage: fh_summarize.py <jobs-dir> [harness]", file=sys.stderr)
        sys.exit(2)
    jobs = Path(sys.argv[1])
    harness = sys.argv[2] if len(sys.argv) > 2 else "pi-responses"
    out_dir = jobs / "00-summary"
    out_dir.mkdir(parents=True, exist_ok=True)
    s = summarize(jobs, harness)
    # Deliberately not "result.json": calculate-cost.py globs every result.json
    # under {jobs} and scores the trial infra_invalid when more than one leaf
    # turns up.
    (out_dir / "pi-summary.json").write_text(json.dumps(s, indent=1))
    print(json.dumps(s, indent=1))
