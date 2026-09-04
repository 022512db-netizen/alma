# Alma on the FrontierHarness Eval (official Runta environment)

This directory makes Alma runnable as a harness under the official
[FrontierHarness Eval](https://github.com/frontier-harness-eval/eval#evaluate-your-own-harness)
workflow: golden checkpoint on Runta, one fresh runtime per task, the official
`run-trials.sh` / `normalize-results.mjs` scripts, Kimi K3 on Fireworks.

## Why Alma cannot be installed the way the published harnesses are

The published harnesses are CLIs that Harbor/Pier install inside the task
container. Alma is a server application with a remote-workspace stack, so it
runs the other way round: the headless server (`bin/server.mjs`) lives on the
Runta runtime host next to Harbor/Pier, and the task container is attached as an
Alma **remote host**. Alma's ssh transport is pointed at
`eval/ssh-docker-shim.sh`, which turns `ssh <container> <cmd>` into
`docker exec -i <container> sh -c <cmd>`. Every file read, edit and command Alma
performs on the task therefore happens inside the container, through the same
code path Alma uses for a real ssh host. DeepSWE tasks run with
`network_mode: none`; `docker exec` is unaffected.

Model traffic goes Alma → `fw-proxy.mjs` (127.0.0.1, logs every response's
`usage` block as independent evidence) → `https://api.fireworks.ai`, where
Runta's egress proxy terminates TLS and swaps the `runta-secret-stub` for the
real key. The key never enters the runtime or the checkpoint.

## Files

| file | role |
| --- | --- |
| `install-alma.sh` | `--install-script` for `provision-golden-checkpoint.sh`. Installs Node 22 + pnpm, builds `bin/server.mjs` with node-native `better-sqlite3`/`node-pty`, starts Alma once to write the provider + eval settings into `/work/alma-data`, stops it, writes `/work/alma/alma-manifest.json`. |
| `alma-drive.mjs` | REST/WS driver: `ensure-server`, `configure`, `run`, `stop-server`. |
| `fw-proxy.mjs` | usage-logging proxy in front of the provider. |
| `alma_fh_common.py` | container discovery, driver subprocess, cost, `summarize` (flattens the runner's nested `result.json` into `00-summary/result.json` with the top-level keys the official extractor reads). |
| `alma_harbor_agent.py` | Harbor `BaseAgent` (`-a alma_harbor_agent:AlmaAgent`). |
| `alma_pier_agent.py` | Pier `BaseAgent` (`--agent-import-path alma_pier_agent:AlmaAgent`). |
| `run-task.sh` | the `--cmd` template for `run-trials.sh`: dispatches to Harbor or Pier with the adapter, then summarizes. |
| `provision-golden-checkpoint.patch` | adds `--repo-bundle` (private repo → git bundle uploaded with `runta cp`) and `--install-egress` (wider allowlist only during install) to the official provisioning script. |

## Running it

```sh
# operator machine, in a clone of github.com/frontier-harness-eval/eval
patch -p1 < $ALMA/eval/frontierharness/provision-golden-checkpoint.patch
export FIREWORKS_API_KEY=...            # stored as a Runta secret stub only
git -C $ALMA bundle create /tmp/alma.bundle main

skills/frontierharness-eval/scripts/provision-golden-checkpoint.sh \
  --runtime alma-build --checkpoint alma-golden --harness alma \
  --repo https://github.com/yetone/alma --commit $(git -C $ALMA rev-parse HEAD) \
  --repo-bundle /tmp/alma.bundle \
  --install-egress registry.npmjs.org,nodejs.org,github.com,objects.githubusercontent.com,deb.debian.org,archive.ubuntu.com,security.ubuntu.com \
  --install-script $ALMA/eval/frontierharness/install-alma.sh \
  --deep-swe-ref 435ee89 \
  --prepull-tasks tasks --cpus 4 --memory 8192 --disk-size-gib 100 --provider fireworks

skills/frontierharness-eval/scripts/run-trials.sh \
  --checkpoint alma-golden --harness alma --run-id alma-$(date +%Y%m%d) \
  --tasks tasks --provider fireworks \
  --cmd '/work/harness/eval/frontierharness/run-task.sh {suite} {task} {model} {jobs}'

node skills/frontierharness-eval/scripts/normalize-results.mjs results/alma-*/
```

## What the numbers mean

- `success` / `reward` come straight from the official verifier; nothing here
  re-judges a task.
- Tokens come from Alma's per-step trace ledger (`/api/messages/:id/trace`),
  falling back to message usage metadata. The proxy log is copied into every
  job (`00-summary/fw-usage.jsonl`) so the two can be cross-checked.
- `cost_usd` is computed from those tokens with the Fireworks Kimi K3 list price
  (`ALMA_FH_PRICES`, default `3,0.30,15` USD per million input/cached/output
  tokens); the prices used are echoed into each result. Runta's own
  `*_normalized` cost fields cannot be reproduced outside the official tenant.
- Settings profile: tool calls auto-approved, programmatic tool calling off,
  analytics off, everything else at Alma's shipped defaults (`ALMA_FH_LEAN=1`
  at provisioning time also disables memory, skill extraction and suggestions).

## Declared deviations from the published harness runs

1. Alma runs on the runtime host as an external agent and drives the container
   through `docker exec`; the published harnesses are installed in-container.
2. The timeout is enforced twice: Harbor/Pier's `agent_timeout_sec` cancels the
   adapter, which stops the Alma generation and still exports usage.
3. A retry (`-r 2`) only happens when the driver fails before a thread exists
   (provider/config/infra); an agent that simply gets the task wrong is not retried.
4. `--deep-swe-ref 435ee89`: the official script checks out `v1.1` of
   `datacurve-ai/deep-swe`, but that repository only carries a `v1.0.0` tag
   (checked 2026-09-04), so step 5 of provisioning cannot succeed as written.
   `435ee89` (2026-08-06) is the last commit before the agent timeout was raised
   to 10800 s and is the commit whose task definitions match the ones shipped in
   the eval repo's `tasks/` (the DeepSWE images are tagged `-v1.1` either way).
5. The official DeepSWE command template passes `--output-dir` to Pier, but
   `datacurve-pier==0.3.1` (the pinned version) only knows `--jobs-dir`;
   `run-task.sh` uses `--jobs-dir`.
