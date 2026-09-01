# Alma container-benchmark harness

Run **Alma-the-agent** against containerized coding benchmarks and score each
task with its own upstream verifier. Alma drives its real agent loop (Bash
tool, file daemon, git) *inside* each task's Docker container — the harness
only orchestrates and grades, so the number reflects Alma itself, not a
wrapper.

Built for [Runta Eval](https://github.com/runta-dev/runta-eval-results)
(Terminal-Bench 2.1 + DeepSWE, one model across many harnesses), but the task
manifest is generic — point it at any set of container tasks with verifiers.

## How it works

Per task, `runner.mjs`:

1. `docker run` the task's pinned image (on `--docker-host`; keep heavy compute
   off your laptop by pointing at a beefier box, e.g. `ssh://macmini`),
2. injects a static `node` (Alma's remote file daemon needs a runtime),
3. registers the container to a **headless Alma instance** as a remote host via
   the `ssh → docker exec` shim (`ssh-docker-shim.sh` + `ALMA_SSH_BIN`),
4. creates a workspace + thread and sends the task instruction over
   `/ws/threads` (the same channel Alma's own client uses),
5. polls until the turn ends, stopping it at the task's agent timeout,
6. runs the upstream verifier (Terminal-Bench `tests/test.sh` in-container;
   DeepSWE `model.patch` against a separate verifier image) and records
   pass/fail + timing.

Results are one JSON per task under the work dir (resumable — re-running skips
finished tasks) plus a `summary.json`.

## Prerequisites

- Docker (local, or remote via `DOCKER_HOST=ssh://<host>` — amd64 emulation is
  fine).
- A headless Alma instance (dev: `pnpm dev`-style launch) started with:
  ```bash
  ALMA_SSH_BIN="$PWD/eval/ssh-docker-shim.sh" \
  ALMA_HEADLESS=1 ALMA_TOOL_APPROVAL=allow ALMA_START_HIDDEN=1 \
  ALMA_USER_DATA_DIR=/tmp/alma-eval \
  <launch electron>
  ```
  Then configure a provider for the model under test and (recommended for eval
  fidelity) disable programmatic tool calling so the agent uses only
  in-container shell:
  `settings.advanced.programmaticToolCalling = false`.
- Node 20.10+ to run the harness (uses global `fetch`/`WebSocket`; no deps).

## Use

```bash
# 1. get the public task repos
git clone --depth 1 https://github.com/runta-dev/runta-eval-results
git clone --depth 1 https://github.com/harbor-framework/terminal-bench-2-1
git clone --depth 1 https://github.com/datacurve-ai/deep-swe

# 2. build a manifest
node eval/build-manifest.mjs --runta runta-eval-results --tb terminal-bench-2-1 \
  --swe deep-swe --out tasks.json

# 3. run (Terminal-Bench family first, 3 in parallel; then DeepSWE, 1 at a time)
node eval/runner.mjs --port <almaPort> --model <providerId:modelId> \
  --manifest tasks.json --docker-host ssh://macmini \
  --only-family tb --concurrency 3
node eval/runner.mjs --port <almaPort> --model <providerId:modelId> \
  --manifest tasks.json --docker-host ssh://macmini \
  --only-family swe --concurrency 1
```

Key flags: `--tasks id1,id2` (subset), `--out <dir>` (separate result sets, e.g.
per provider), `--prefix` (container-name prefix — must match `BENCH_PREFIX` for
the shim), `--expect-provider` (identity-guard: the runner refuses to start
unless the port is an isolated eval instance with only this provider and no real
history, so a task can never leak into your day-to-day Alma).

## A note on cost

Agentic loops re-send a growing context every step, so **prompt caching**
dominates cost. A route that caches the stable system prefix (e.g. Fireworks,
which reports `prompt_tokens_details.cached_tokens`) is far cheaper than one
that does not. Alma sends cache-control markers and keeps its system prefix
stable; whether they take effect is a property of the serving route.
