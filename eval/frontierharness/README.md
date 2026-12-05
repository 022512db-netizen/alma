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
| `alma-drive.mjs` | REST/WS driver: `ensure-server`, `configure` (provider, model, context window), `run` (explicit tool list, mid-turn time-check steer), `stop-server`. |
| `fw-proxy.mjs` | usage-logging proxy in front of the provider. |
| `alma_fh_common.py` | container discovery, driver subprocess, cost, `summarize` (flattens the runner's nested `result.json` into `00-summary/alma-summary.json`, a human-readable digest only — see deviation 22). |
| `alma_harbor_agent.py` | Harbor `BaseAgent` (`-a alma_harbor_agent:AlmaAgent`). |
| `alma_pier_agent.py` | Pier `BaseAgent` (`--agent-import-path alma_pier_agent:AlmaAgent`). |
| `run-task.sh` | the `--cmd` template for `run-trials.sh`: dispatches to Harbor or Pier with the adapter, then summarizes. |
| `eval-deviations.patch` | the complete diff between the official pipeline at upstream `e837a70` and the pipeline these runs used — two files, nothing else: `provision-golden-checkpoint.sh` gains `--repo-bundle` (deviation 23) and `usage_details.py` gains an `alma` entry (deviation 22). `git apply` it in a clone of `frontier-harness-eval/eval` at `e837a70` and the result is byte-identical to what was run. |
| `control-pi/` | the Pi control run (results below): `run-task-pi.sh` (`--cmd` template: Harbor's built-in `pi` agent for Terminal-Bench, Pier + `pi_pier_agent.py` for DeepSWE), `pi_pier_agent.py` (Pier twin of Harbor's `pi.py`, deviation 14), `fh_summarize.py` (flattens the runner's `result.json` for the official extractor, deviation 16), `make-install-pi.sh` (emits the `--install-script` that unpacks the three files to `/work/pi-control` on the checkpoint). |
| `results/<run-id>/` | what a full run leaves behind: `REPORT.md` + `chart.svg` from the official `build-report.mjs`/`generate-chart.mjs`, `candidate.json` from `normalize-results.mjs`, `run.json`, and per trial the official `trial.json`, the `00-summary/result.json` the extractor read, the verifier's `reward.json` and any `exception.txt`. |

## Running it

Upstream PR #11 (merged 2026-09-08 as `e837a70`) absorbed most of what this
directory used to patch: the fixed wildcard egress allowlist, pulling the task
image before the allowlist is applied, `restore-system-runc.sh` baked into the
checkpoint, `--harness-topology`, and `retry_transport` around every `runta cp`.
`providers.patch` and `run-trials.patch` are therefore gone; two deviations are
left, both in `eval-deviations.patch`.

```sh
# operator machine, in a clone of github.com/frontier-harness-eval/eval at e837a70
git apply $ALMA/eval/frontierharness/eval-deviations.patch   # deviations 22, 23
export FIREWORKS_API_KEY=...            # stored as a Runta secret stub only
git -C $ALMA bundle create /tmp/alma.bundle main

skills/frontierharness-eval/scripts/provision-golden-checkpoint.sh \
  --runtime alma-build --checkpoint alma-golden --harness alma \
  --repo https://github.com/yetone/alma --commit $(git -C $ALMA rev-parse HEAD) \
  --repo-bundle /tmp/alma.bundle \
  --install-script $ALMA/eval/frontierharness/install-alma.sh \
  --harness-topology runtime-service \
  --deep-swe-ref 435ee89 \
  --cpus 4 --memory 8192 --disk-size-gib 100 --provider fireworks \
  --keep-runtime   # no --prepull-tasks, see deviation 8; keep the build runtime until the checkpoint is ready, see deviation 18

skills/frontierharness-eval/scripts/run-trials.sh \
  --checkpoint alma-golden --harness alma --run-id alma-$(date +%Y%m%d) \
  --provider fireworks \
  --cmd '/work/harness/eval/frontierharness/run-task.sh {suite} {task} {model} {jobs}'

node skills/frontierharness-eval/scripts/normalize-results.mjs --run runs/alma-<date> --label Alma
node skills/frontierharness-eval/scripts/generate-chart.mjs   --run runs/alma-<date>
node skills/frontierharness-eval/scripts/build-report.mjs     --run runs/alma-<date>
```

`run.json` records `methodology_comparable: false` for any run made after the
merge, because the published baselines did not record the egress policy they
ran under. A new run is unranked until a control harness is re-run through the
same pipeline on the same policy; that is what the Pi control below is for.

### Pi control run

Same operator checkout, same patches, same `FH_EXTRA_EGRESS`. The checkpoint is
provisioned from the Pi repository at the published version (`v0.84.2`,
`914cf1472e715297caa30db4b9535d534a9eb718`) with the generated install script;
Pi itself is still installed inside each task container at trial time, exactly
as Harbor's built-in agent does it.

```sh
$ALMA/eval/frontierharness/control-pi/make-install-pi.sh > /tmp/install-pi.sh
skills/frontierharness-eval/scripts/provision-golden-checkpoint.sh \
  --runtime pi-build --checkpoint pi-golden --harness pi-responses \
  --repo https://github.com/earendil-works/pi-mono --commit 914cf1472e715297caa30db4b9535d534a9eb718 \
  --install-egress <same list as above> --install-script /tmp/install-pi.sh \
  --deep-swe-ref 435ee89 --cpus 4 --memory 8192 --disk-size-gib 100 --provider fireworks --keep-runtime

skills/frontierharness-eval/scripts/run-trials.sh \
  --checkpoint pi-golden --harness pi-responses --run-id pi-$(date +%Y%m%d) \
  --tasks tasks --provider fireworks \
  --cmd "sh -c 'ln -sfn /usr/bin/runc /usr/local/sbin/runc && exec /work/pi-control/run-task-pi.sh {suite} {task} {model} {jobs}'"

node skills/frontierharness-eval/scripts/normalize-results.mjs --run runs/pi-<date> --label "Pi (control run)" --name pi-control
node skills/frontierharness-eval/scripts/generate-chart.mjs   --run runs/pi-<date>
node skills/frontierharness-eval/scripts/build-report.mjs     --run runs/pi-<date>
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
6. Under Runta's `allowlist` egress mode every host not listed answers 403, and an
   entry does not cover its subdomains (`astral.sh` does not admit
   `releases.astral.sh`, `github.com` does not admit `api.github.com`; checked
   2026-09-04). The official script allows only the provider host and `astral.sh`,
   which is not enough for its own steps: the uv installer redirects to
   `releases.astral.sh`, `uv tool install` needs `pypi.org`/`files.pythonhosted.org`,
   the runtime image ships apt sources for `download.docker.com`/`dl.google.com`,
   and the image pre-pull needs Docker Hub, public ECR and their CDNs
   (`production.cloudfront.docker.com`, `d5l0dvt14r5h8.cloudfront.net`,
   `d2glxqk2uabbnd.cloudfront.net`). The
   `--install-egress` list above is the empirically complete set, and the patched
   script restores the provider-only allowlist after the pre-pull and warm-up
   (step 8b) instead of before them (6b), since those pulls are 403 otherwise.
7. Trial-time egress allowlist. This is no longer a deviation, and the change
   matters when comparing runs across dates. The merged pipeline ships a fixed
   15-host allowlist (`*.astral.sh, *.cloudfront.net, *.debian.org, *.ecr.aws,
   *.github.com, *.githubusercontent.com, *.npmjs.org, *.pythonhosted.org,
   *.pytorch.org, *.supabase.co, *.ubuntu.com, api.fireworks.ai, astral.sh,
   github.com, pypi.org`), which covers every host the Terminal-Bench registry
   and verifiers need, so `FH_EXTRA_EGRESS` is gone and this run uses the
   official list verbatim.

   Runs before 2026-09-09 used our own, wider list. Both the agent and the
   verifiers could reach it, and the Pi control's trajectories show Pi using it
   to `pip` and `apt` mid-task. Any number from those runs -- Alma's and Pi's
   alike -- was obtained under looser network access than the current list
   allows and is not comparable to a run on the merged pipeline.
8. The golden checkpoint carries no pre-pulled task images. Runta's checkpoint
   creation never completes once the runtime's disk delta is large: measured on
   2026-09-05, a clean runtime checkpoints in ~30 s, +5 GiB in ~90 s, and +10 GiB or
   +20 GiB (the 30 pre-pulled images are ~22 GiB) never leave `creating`, with the
   page cache dropped or not. Provisioning therefore skips `--prepull-tasks` (golden
   delta ~6 GiB, ready in ~2 min) and every trial pulls its task image from Docker
   Hub / public ECR during Harbor's or Pier's environment setup, ahead of the agent
   timeout. That is why the registry hosts and their CDNs are in `FH_EXTRA_EGRESS`.
9. The runtime cannot reach `models.dev`, Alma's model-capability catalog, so a
   custom-provider model resolves to no capabilities and Alma would wrap it in its
   text-based tool protocol (the smoke run scored 0/2 that way: one step, no tool
   calls). The eval profile declares `functionCalling` for the benchmark model
   through the per-model `capabilityOverrides`, exactly what a user does in
   Settings for an unknown model; the tool-wrap decision honors that override
   since Alma commit `a23eb43c`.
10. Runta wraps the container runtime (`/usr/local/sbin/runc -> /opt/runta/runta-runc`)
    so that every container gets `/run/runta/runta-container-init` as PID 1, and that
    init does not exit once its child has (checked 2026-09-05 on a restored trial
    runtime: `docker run --rm <image> true` never returns, the container stays `Up`
    with the init alone in it). Every Dockerfile `RUN` step therefore hangs, under
    BuildKit and the classic builder alike, and the first DeepSWE trial spent
    2 x 1800 s in that hang scoring no reward.

    The fix is now upstream: the merged pipeline ships
    `scripts/restore-system-runc.sh` and applies it during provisioning. What
    remains ours is that `run-task.sh` re-points the daemon's `runc` at
    `/usr/bin/runc` at trial time as well, because the symlink is host state that
    a checkpoint restore does not carry. Nothing in the task corpus or in
    Pier/Harbor is changed.
11. `runta cp` out of a runtime sporadically fails (`probe failed (exit -1)`, no
    retry inside the CLI), which used to score the trial `failure` for want of a
    `result.json` and then delete the runtime with the evidence in it. The first
    `httpx-multipart-response-parsing` trial of the 2026-09-05 run was lost that
    way with the verifier already at reward 1.0 (F2P 122/122, P2P 1272/1272,
    61 steps, seen live in the runtime before deletion); the reported number for
    that task is the re-run's (F2P 117/122, failure), not the lost pass.

    No longer a deviation: the merged pipeline wraps every transport call in
    `retry_transport` (`scripts/transport.sh`) and retains the runtime for
    recovery instead of deleting it. This run relies on the upstream behaviour.
12. A long-lived `runta exec` session can drop after some minutes (exit 1, no
    output) while the process it started is still running, and the guest agent kills
    every process of the session when it ends, so `nohup`/`setsid` do not help. The
    first `scc-bounded-memory-spilling` trial was lost that way 1042 s in, with Pier
    still reporting one running trial.

    No longer a deviation: the merged pipeline launches the trial as a transient
    systemd unit (`systemd-run --unit=fh-<slug>`) that survives the exec session
    and polls an exit-code file, which is the same shape as the patch we carried.
    This run relies on the upstream behaviour.
13. `arktype-json-schema-refs-dependencies` and
    `meriyah-explicit-resource-declarations` hit the official script's outer
    `timeout 5400` (exit 124, status `timeout`). That timer starts before the
    checkpoint restore and the environment build, so it fires before Pier's own
    `agent_timeout_sec = 5400` (the published configurations contain no `timeout`
    status at all; their agents stopped earlier). Pier was killed before
    `alma_fh_common` could write `00-summary/result.json`, so `cost_first_cold_usd`,
    `turns` and `cache_hit_rate_normalized` for those two trials were filled in
    afterwards from the final `[alma-drive] done:` line of the agent's own
    `alma-drive.log` (the same fw-proxy counters and prices as every other trial);
    the trial.json files carry a `cost_backfilled_from` field saying so. Both count
    as non-passes either way; the backfill only keeps the cost columns complete.

The Pi control run (results below) shares deviations 4 to 13 and adds these:

14. `datacurve-pier==0.3.1` ships no Pi agent, so DeepSWE trials use
    `control-pi/pi_pier_agent.py`, a line-for-line Pier port of Harbor 0.22.0's
    built-in `pi.py` (same nvm + Node 22 install, same `models.json` custom
    provider `harbor-endpoint`, same `pi --print --mode json` command, same usage
    parser). Terminal-Bench trials use Harbor's built-in `pi` agent unchanged.
    How the published DeepSWE numbers for Pi were produced is not recorded in the
    eval repo (no Pier agent is published for it), so this is a reconstruction.
15. Pier bakes the agent's install steps into the task image at `docker build`
    time, so the Runta egress CA cannot be mounted the way `runta-ca-overlay.yaml`
    does it for Harbor; the root install step of `pi_pier_agent.py` carries the
    CA PEM inline and installs it into the system trust store, and the agent runs
    with `NODE_EXTRA_CA_CERTS` pointing at it. DeepSWE tasks are air-gapped, so
    inference goes through Pier's own squid egress sidecar (`network_allowlist`:
    the three install hosts plus `api.fireworks.ai`), which needs
    `NODE_USE_ENV_PROXY=1` for Node's global `fetch` to honour `HTTPS_PROXY`, and
    needs the Ubuntu apt mirrors on the runtime allowlist to build the sidecar
    image (already in `FH_EXTRA_EGRESS`).
16. Pi prices a run from its model catalog; a `models.json` custom provider
    carries no prices, so Pi reports `cost: 0` and Harbor/Pier store
    `cost_usd: null`. The official extractor has no token fallback and would
    record every trial at $0, so `control-pi/fh_summarize.py` prices the runner's
    own token counts at the same Kimi K3 list prices as Alma's runs
    (`FH_PRICES`, default `3,0.30,15`) and marks each summary with
    `cost_source: "tokens x list price"`. Turns and cache hit rate are Pi's own
    `message_end` usage events, as in the published extractor. Whether the
    published Pi costs were computed the same way is not documented.
17. Pi has no turn cap; the only bounds are the task's `agent_timeout_sec`
    (Harbor, 900 s on `gcode-to-text` and `largest-eigenval`, both hit; the
    first failed, the second still passed the verifier, both carry
    `AgentTimeoutError` in `exception_info`) and the official 5400 s trial
    timeout, which no trial reached. The control run took 9 h 11 m of wall clock
    on one runtime (2026-09-05 12:10 to 2026-09-05 21:21 UTC).
18. The golden checkpoint is provisioned with `--keep-runtime`. The official
    script deletes the build runtime right after `runta checkpoint create`; on
    Runta a checkpoint whose source runtime disappears before it reaches
    `ready` never leaves `creating` (observed twice on 2026-09-07, 90 min
    each). With the runtime kept the checkpoint is ready in about two minutes,
    after which the build runtime is removed by hand (`runta rm`). The
    checkpoint contents are unchanged.
19. Runta stopped restoring checkpoints for about four hours during the
    2026-09-07 runs (19:50 to 23:41 CST). Every `runta checkpoint restore`,
    for every checkpoint on the account, answered `[FAILED_PRECONDITION]
    checkpoint access snapshot is missing; repair it before restoring, or
    supply explicit non-empty secret and repository configurations`; the CLI
    (0.2.0) has no repair command and `checkpoint restore` takes no secret or
    repository flags. The Alma runner was stopped before it could mark the
    remaining tasks `infra_invalid`, and both runs were resumed into the same
    run ids when restores started working again. No trial in either scored run
    carries a restore failure, and the pause changes nothing inside a trial:
    each trial is one fresh restore of the same checkpoint.
20. Three trials were run a second time into the same run id because the first
    attempt never reached the agent. Pi's
    `datacurve/arktype-json-schema-refs-dependencies` and
    `terminal-bench/vulnerable-secret` died while Pier was building its squid
    egress sidecar (`apt-get install squid` got `502 Bad Gateway` from
    `archive.ubuntu.com` for two `.deb` files). Alma's
    `terminal-bench/extract-elf` died on the first inference request:
    Fireworks answered HTTP 400 `invalid_request_error` with "Floating point
    NaN (not-a-number) is detected in generation. It's likely a model issue
    leading to overflow.", which Alma did not retry, so the trial ended after
    16 s with 0 steps and $0 spent. All three retries used the same checkpoint
    and therefore the same build; the scored trial is the retry in each case.
    The discarded first attempts are not in `results/` (the Alma one is quoted
    in full in the next section). Retrying a trial whose agent never ran is the
    same rule the official script applies with `-r 2` (deviation 3); the
    difference is that these failures surfaced after the thread existed, so the
    script did not retry them itself.

21. Every trial before run `alma-full-20260909-*` gave Alma one flat agent
    budget (`ALMA_FH_TIMEOUT_SEC = 5000`) and a wrap-up steer message 600 s
    before that deadline. The published task set does not declare one budget:
    `tasks/<task>/task.toml` carries a per-task `[agent] timeout_sec` (600, 900,
    1200, 1800 or 5400). `run-task.sh` now carries those 30 declared values
    verbatim from upstream and exports the task's own `timeout_sec`, and
    `ALMA_FH_STEER_LEAD_SEC=0` turns the steer message off. An unlisted task id
    is refused rather than guessed. Neither change moves the score: Harbor
    enforces the declared `timeout_sec` itself (`harbor/trial/trial.py`
    `_run_agent_phase`), so the old 5000 s value was never the effective bound
    for the 21 terminal-bench tasks; across the 30 trials of
    `alma-full-20260907-1339` no trial used more than 79 % of its declared
    budget (median 29 %), and the steer message never fired in any run.

    A per-task host-side CPU/memory cap was tried in this round and then
    dropped. `task.toml` also declares `[environment] cpus` / `memory_mb`, and
    Harbor 0.22.0 reads neither key — nothing in the installed package
    references them — so an unconstrained run gives every task the whole
    4 vCPU / 8 GiB runtime. Holding Alma's process tree to the declared numbers
    with a transient systemd scope (`CPUQuota` / `MemoryMax` /
    `MemorySwapMax=0`) looked like the more faithful choice, but the official
    pipeline does not do it either: `run-trials.sh` and
    `run-trials-shared-runtime.sh` set one flat runner timeout and
    `provision-golden-checkpoint.sh` sizes every runtime at 4 vCPU / 8 GiB.
    A cap applied to the candidate alone is therefore a deviation *from* the
    reference pipeline, not toward it, and it is not free: with it,
    `anko-typed-variable-bindings` fell from pass (976 s / 1281 s in the two
    earlier full runs) to fail at 1703 s with per-turn time up 47 %. The cap
    code stays in `alma-drive.mjs` behind `ALMA_FH_CAP_CPUS` /
    `ALMA_FH_CAP_MEMORY_MB`, unset and inert, and the declared pair stays in the
    `run-task.sh` table for audit only.

22. The official per-call extractor (`usage_details.py`) has a fixed registry of
    harness name -> (log file, parser). Every published harness drops a per-call
    usage log into the trial's `agent/` directory (`pi.txt`, `opencode.txt`,
    `hermes-calls.jsonl`, Codex's rollout JSONL, ...) and `calculate-cost.py`
    reads it for `turns`, `first_turn_cached_tokens`, `cost_first_cold_usd` and
    `cache_hit_rate_normalized`. A harness with no registry entry silently
    scores `turns: null` and `cost_first_cold_usd: null` — blank in exactly the
    efficiency columns the report ranks on. Alma already logged the same data
    (`fw-proxy.mjs` records every upstream `chat/completions` response's usage
    block), so the fix is two additive lines and no change to any existing
    harness: `alma-drive.mjs` writes this trial's slice of that log to the
    agent directory as `fw-usage.jsonl`, and `eval-deviations.patch` adds
    `"alma": ("fw-usage.jsonl", _alma)` to the registry with a parser of the
    same shape as the registered `exo` one (OpenAI semantics: `prompt` includes
    `cached`; a call that returned no usage block is not a turn). The repricing
    it enables charges the first call's cached prefix at the fresh rate, so it
    can only raise Alma's reported cost, never lower it.

    The digest `run-task.sh` writes for human readers is named
    `00-summary/alma-summary.json`, not `result.json`: `calculate-cost.py` globs
    every `result.json` under `{jobs}` and scores the trial `infra_invalid` when
    more than one leaf turns up. The Pi control's digest is renamed the same way
    (`pi-summary.json`). The scorer reads the runner's own leaf `result.json`
    in both cases; nothing here re-judges a task.

23. `--repo-bundle`: Alma's repository is private, and the official script clones
    `--repo` over the network from inside the runtime. Rather than put a GitHub
    credential inside the runtime, the harness is uploaded as a `git bundle` of
    `main` with `runta cp` and cloned from the local file; `--repo` and
    `--commit` are still recorded in the manifest as the harness identity, and
    the manifest gains a `harness_source` field saying which of the two was
    used. Runtimes are also provisioned with `--disk-size-gib 100` rather than
    the script's default of 50, because the Alma build plus the DeepSWE corpus
    and per-trial task images do not fit in 50 GiB.

24. The Pi control's install script pre-pulls `ubuntu:24.04` into the runtime's
    local image store (`control-pi/make-install-pi.sh`, step "pre-pulling the
    pier egress-proxy base image"). This is a control-side deviation only; Alma
    needs nothing of the kind.

    The two harnesses sit on opposite sides of the container boundary, and Pier
    reads that placement. Alma is provisioned with `--harness-topology
    runtime-service`: it runs on the runtime host, so `alma_pier_agent.py`
    leaves the task container on `network_mode: none` and Pier builds no egress
    sidecar at all. Pi is provisioned with `--harness-topology container-cli`:
    it runs *inside* the task container, so `pi_pier_agent.py`'s
    `network_allowlist()` returns a populated `NetworkAllowlist`, and Pier
    answers that by standing up a squid CONNECT proxy sidecar whose Dockerfile
    begins `FROM ubuntu:24.04`.

    `docker.io` is not one of the 15 hosts on the trial egress allowlist, so at
    trial time that `FROM` can only resolve out of the local image store. Without
    the pre-pull every datacurve trial died in about 4 s with

        target pier-egress-proxy: failed to solve: ubuntu:24.04: failed to
        resolve source metadata for docker.io/library/ubuntu:24.04 ...
        registry-1.docker.io ... EOF

    The pull runs inside the install script, i.e. during provisioning step 6,
    which is before `apply_provider_egress` locks egress down at the end of step
    8 — the same window the official `provision-golden-checkpoint.sh` uses to
    pre-pull task images in step 8. The script additionally does a best-effort
    `docker build` of the sidecar image to warm its apt layer; that part is a
    speed optimisation only, since the apt hosts (`*.ubuntu.com`) are on the
    allowlist and a cold build would also succeed at trial time.

    This deviation makes the control stronger, not weaker: without it Pi scores
    0 on every datacurve task for a reason that has nothing to do with Pi.

25. `nodejs.org` is added to the trial egress allowlist
    (`eval-deviations.patch`, `providers.sh`). This is the one deviation that
    gives the Pi control something Alma's run did not have, and it is declared
    that way on purpose.

    Both runners bake a Node-based agent's install into the task image at
    `docker build` time (deviation 15), and that install is
    `nvm install 22`, which fetches the Node tarball from `nodejs.org`. The
    official 15-host allowlist does not list it, so Pi cannot install itself at
    all: every datacurve trial died in ~7 s with

        Version '22' not found - try `nvm ls-remote` to browse available versions.
        ... RuntimeError: Docker compose command failed ... target main: failed
        to solve ... exit code: 3

    Probed on a restored trial runtime with the official 15-host policy applied
    verbatim:

        https://nodejs.org/dist/index.json                 000
        https://nodejs.org/dist/v22.14.0/...linux-x64.tar.xz  000
        https://registry.npmjs.org/react                   206
        https://raw.githubusercontent.com/nvm-sh/nvm/...   206

    With `nodejs.org` added, the exact Pier-generated agent Dockerfile (taken
    from the failed trial's `agent-build-context/`, `FROM` swapped for an image
    already in the store) builds clean: `Now using node v22.23.2 (npm v10.9.8)`,
    then `pi --version` -> `0.84.2`.

    The gap is upstream's, not the control's: `providers.sh` states that the
    policy "also permits agent downloads", `benchmark.json` lists `pi-responses`
    as a harness, and `pi_pier_agent.py` already names `nodejs.org` in
    `_INSTALL_DOMAINS` -- but that list only configures the squid sidecar for
    the running container, not the runtime host egress the image build goes
    through.

    Two consequences, both stated rather than buried. First, Alma's
    `alma-full-20260909-0437` run was scored under the 15-host list and the Pi
    control under 16; the runs' `run.json` files record their own policies, so
    the difference is auditable. Second, on the 21 Terminal-Bench tasks Pi's
    agent reads the runtime host allowlist directly, so during those trials Pi
    can also reach `nodejs.org` mid-task. Both effects favour the control.
    Handicapping the control would make a rank-1 claim worthless, so the choice
    was to let Pi run.

26. `"pi": ("pi.txt", _pi_style)` is added to the `usage_details.py` registry
    (`eval-deviations.patch`), an alias of the registered `pi-responses` entry
    pointing at the same file and the same parser. This is the deviation 22
    problem again, hitting the control this time.

    `calculate-cost.py` takes the CLI `--harness` label only as a fallback: at
    line 64 it prefers the identity the runner recorded, `agent_info.name` in
    the leaf `result.json`. The control is launched as `--harness pi-responses`,
    but `pi_pier_agent.py`'s `name()` returns `"pi"`, and `"pi"` was not a
    registry key, so `extract_usage_details` fell through to `_empty()` and the
    trial scored `turns: null`, `first_turn_cached_tokens: null`,
    `cost_first_cold_usd: null` and `cache_hit_rate_normalized: null` — while
    Alma's adapter reports `"alma"`, which deviation 22 did register, so Alma's
    trials scored all four. Leaving it unfixed would have handed Alma full
    coverage of the efficiency columns and the control blanks, which is exactly
    the kind of asymmetry this file exists to prevent.

    The evidence itself was never missing: the control's `pi.txt` for
    `datacurve/anko-typed-variable-bindings` is 2,192,644 bytes with 135
    `message_end` events, and calling the upstream extractor on it directly
    returns `{'calls': 63, 'first_input': 1707, 'first_cached': 0}` under either
    key. Re-scoring that trial through `calculate-cost.py` after the alias turns
    `turns: null` into `turns: 63` and `cache_hit_rate_normalized: null` into
    `0.975`; `status`, `success`, `reward` and `cost_usd` ($2.0862405) are
    unchanged, because the alias feeds only the per-call detail fields.

    This did not show up in the 2026-09-07 Pi run because that run predates the
    upstream merge: the old `run-trials.sh` read `turns` straight out of the
    runner's `result.json` (`.n_steps // .num_turns // ...`, line 318) and had
    no `calculate-cost.py` at all. Its `trial.json` has no `cost_usd`,
    `input_tokens` or `raw_result_path` fields either. The 2026-09-07 numbers
    and the current ones come from two different scorers and are not
    interchangeable.

## Upstream status (checked 2026-09-09)

PR #11 (`fix/eval-pipeline-reliability`) was merged on 2026-09-08 as e837a70,
"Improve evaluation recovery, cost accounting, and comparison reports". It is a
large rewrite of the skill (+3366 / -574 across 32 files) and it lands, in the
official pipeline, most of what this directory had to carry as local
deviations: a `restore-system-runc.sh` for the runc wrapper (deviation 10), a
519-line `run-trials-shared-runtime.sh` that reuses one runtime instead of
restoring per trial (11, 12), pinned DeepSWE (4), Pier `--jobs-dir` (5),
per-trial image pulls (8), and a token-priced cost accounting layer
(`pricing.json`, `cost_accounting.py`, `usage_details.py`) that supersedes the
local token fallback (deviation 13).

Two things in it change what this directory should claim.

**The egress question is settled in favour of the broad list.** The merged
`providers.sh` ships one shared `provider_egress_policy()` used by provisioning
and both runners: the provider host plus `astral.sh`, `*.astral.sh`,
`github.com`, `*.github.com`, `*.githubusercontent.com`, `*.supabase.co`,
`pypi.org`, `*.pythonhosted.org`, `*.npmjs.org`, `*.ubuntu.com`,
`*.debian.org`, `*.pytorch.org`, `*.ecr.aws`, `*.cloudfront.net` — with the
comment "This runtime policy also permits agent downloads, subject to
runner-level isolation." That is the `FH_EXTRA_EGRESS` list of deviation 7,
now official and wildcarded; the earlier 5-host draft policy, which this
directory probed and found would 403 all 21 Terminal-Bench verifiers on Runta,
did not survive to the merge.

**Ranking against the published table is now explicitly disallowed.** The
merged reproducibility rules add "Exact trial egress policy recorded and held
fixed for candidate and control — the published baselines' applied allowlist is
unknown; new reproduction runs default to unranked", and close with "New runs
remain unranked by default." A third-party number is therefore comparable only
against a control run on the same pipeline, which is what the Pi control here
is. Every claim in this directory that reads "rank 1 of 13" is a claim about
the *published* table and must be stated as such.

Still not in the official pipeline: any enforcement of `[environment] cpus` /
`memory_mb` (see deviation 21), and any account of how the published Pi
DeepSWE numbers were produced.

## Changes after the 2026-09-05 runs

Reviewing the 30 Alma trajectories against the 30 Pi control trajectories
turned up four harness-side problems that cost trials without any bearing on
the model. They are fixed in the driver and in two places in Alma's core.
Both runs of 2026-09-07 below were made with these changes, from a golden
checkpoint rebuilt at the new commit (`alma-golden-v3d`); the checkpoint
restore rules of the official scripts make an in-place update impossible, so
`electron/` changes always cost a rebuild.

A two-task validation (2026-09-07, Alma `b3c7aada`, checkpoint
`alma-golden-v3c`, same pipeline, one trial each of the two worst 2026-09-05
DeepSWE trials) confirmed the fixes work end to end but did not flip either
verdict: `expr` F2P 78/79 in 93 steps / 34 min / $3.58 (was 38/79, 411 turns,
62 min, $7.46), `arktype` F2P 23/25 in 137 steps / 41 min / $4.43 (was a
5400 s timeout at 283 turns, $8.22); P2P all green in both; both turns ended on
their own well inside the budget, so the steer message never fired. The file
tools were used (`Read` 12, `Edit` 25, `Write` 2 next to 56 `Bash` calls in
`expr`), no zero-byte writes, and the prompt size grew monotonically across the
whole turn including after an AutoContinue. Those two trials are not part of
any scored result. The validation also exposed one more problem, fixed below.

- **Explicit tool list.** The driver used to leave the thread's tool set unset
  (`tools: null` in all 30 trial threads); the model never got a file tool and
  did everything through `Bash` (922 of the 925 tool calls in the run, the rest
  `ToolSearch` and `AskUserQuestion`): files read with `cat`/`sed`, written
  with heredocs and `python -c` inside `docker exec`. `alma-drive.mjs run` now passes `--tools` (default
  `Bash,BashOutput,KillShell,Read,Write,Edit,Glob,Grep`, env `ALMA_FH_TOOLS`);
  the file tools reach the container through Alma's remote daemon over the
  same `docker exec` shim.
- **Remote `Write` could leave an empty file** (Alma core,
  `electron/fileWatcher.ts` + `electron/remote/alma-remote-daemon.mjs`). While a
  `Write` tool call streams, the server touches the target path so the UI can
  show it; on a remote host that touch was "exists? then write empty", and the
  exists check raced the real write over the daemon RPC, so the placeholder's
  empty write landed *after* the file's content and truncated it to 0 bytes
  while the tool reported success. The daemon now supports an exclusive
  create (`wx`, the same semantics the local path already had) and the touch
  uses it. Reproduced and verified on a local docker container with a scripted
  mock model.
- **AutoContinue dropped the turn's history** (Alma core,
  `electron/server.ts`). When a turn stops at the step cap and the server
  continues it with a nudge, the messages folded back into the thread came from
  `result.response`, which under AI SDK 7 is the *last step's* response only;
  the continued turn saw the system prompt, the task, the last tool exchange
  and the nudge (5 messages instead of ~200). The same accessor served the
  steer fold-in and the AttemptCompletion retry. All three now use the SDK's
  accumulated `responseMessages`. Verified with a 105-step scripted turn:
  request 101 carries 203 messages.
- **Time budget.** *(Superseded by deviation 21: the flat budget and the steer
  message described here applied to runs up to `alma-full-20260908-2207`; the
  budget is now the task's own declared `timeout_sec` and the steer message is
  off.)* `alma_fh_common.AGENT_TIMEOUT_SEC` defaulted to 5000 s (env
  `ALMA_FH_TIMEOUT_SEC`) instead of 5400 s, so the agent stops before the
  official `timeout 5400` wrapper, which also covers the checkpoint restore
  and environment build (observed non-agent overhead 84 to 175 s; deviation
  13 shows what happens otherwise). `--steer-lead-sec` (default 600, env
  `ALMA_FH_STEER_LEAD_SEC`) makes the driver send one mid-turn steer message
  when that much of the budget is left, a `<system-reminder>` time check
  telling the agent to stop investigating, run the tests once, clean up and
  finish. The message is a user-role message in the thread and is visible in
  the trajectory.
- **Context window.** `configure` now sets
  `capabilityOverrides.contextWindow` (default 1048576, `--context-window` /
  `ALMA_FH_CONTEXT_WINDOW`; Fireworks reports `context_length: 1048576` for
  `kimi-k3`, read 2026-09-06). Without it Alma assumed 128k and started
  compacting at 80% of that.
- **Continued turns overwrote the persisted trajectory** (Alma core,
  `electron/server.ts`; evidence only, no effect on scoring). An AutoContinue
  (and the AttemptCompletion reminder retry) streams into the same assistant
  message, but the SDK's `readUIMessageStream` started from an empty message,
  so the throttled DB writes of the continued iteration replaced every part
  the earlier iteration had persisted: the `arktype` validation thread holds
  the last 24 of its 91 `Bash` calls (the server log has all 91). The
  continuation now seeds the stream with the persisted message
  (`readUIMessageStream({ message })`) and the SDK appends to it. Verified
  with the 105-step scripted turn: 105 of 105 tool parts persisted, all
  `output-available`, no duplicate tool-call ids (before: 5 of 105).
- **Provisioning: `--keep-runtime`.** `provision-golden-checkpoint.sh` runs
  `runta rm` on the build runtime right after `runta checkpoint create`, and a
  checkpoint whose source runtime is deleted before it is ready stays in
  `creating` forever (`alma-golden-v3` and `-v3b`, 90 min each, ~6 GiB delta).
  With `--keep-runtime` the same checkpoint was ready in ~2 min; the runtime
  is removed by hand afterwards (deviation 18). Deviation 8's size
  measurements were taken before this was understood and have not been
  repeated with the runtime kept.

Nothing in the task images, verifiers, extractor, model, prices or egress
policy changed; the 2026-09-07 runs are directly comparable to the 2026-09-05
runs above except for these harness fixes.

## Changes after the 2026-09-07 runs

Two of Alma's eight failures in the 2026-09-07 run were caused by Alma's own
error handling rather than by the model's work on the task. Both are fixed in
Alma's core (`f6ce7477`); the 2026-09-07 results describe the code as it was
(`8e16a5cf`). Both fixes, and everything listed under "What changed between
the runs" in the 2026-09-11 results below, are in the scored 2026-09-11 run.

- **A provider-side generation fault was treated as a client error**
  (`electron/server.ts`, `isRetryableError`). Fireworks answers HTTP 400
  `invalid_request_error` with "Floating point NaN (not-a-number) is detected
  in generation. It's likely a model issue leading to overflow. Please contact
  Fireworks if it's a Fireworks-hosted model or check your model weights if
  it's a custom model." That is a transient fault in the serving stack, not a
  malformed request, but the status code put it on the terminal path
  (`isRetryable: false`) and the turn ended there. On `extract-elf` it landed on
  the very first request, so the trial finished after 16 s with 0 steps, $0
  spent and one proxy request (`status 400`) recorded. That message is now
  matched by text and retried with the normal backoff; the status code alone is
  deliberately not enough, since blanket-retrying 400 would spin on requests
  that really are malformed. The trial was re-run on the same checkpoint and
  passed in 13 steps / 156 s / $0.20 (deviation 20).
- **Auto-compaction was off in every headless run**
  (`shared/lib/autoCompactDefaults.ts`, new). `chat.autoCompact` defaults to
  enabled at 80 % in the renderer's `defaultSettings`, and the renderer writes
  that to the database the first time it saves settings. The Express server
  reads `settingsData` straight out of SQLite with no defaults layer, so a
  server that has never had a UI attached, which is exactly what the harness
  drives, saw `chat.autoCompact === undefined` and ran with compaction
  disabled. `gcode-to-text` failed on it: the agent read a large file, the
  prompt went from 13.5 k to 481 k to 1.35 M tokens, Fireworks rejected it
  ("prompt is too long: 1348453 tokens exceeds maximum context length of
  1048575"), and the recovery path logged "Auto compact is disabled, cannot
  recover from token limit error" and gave up at 11 steps. Both the renderer
  default and the server's three read sites now resolve through one
  `resolveAutoCompactSettings` helper, which fills in only what is absent, so
  an explicit `enabled: false` is still honoured. This is a product bug that
  the benchmark surfaced, not a harness setting: the driver deliberately leaves
  everything except the eval profile at Alma's shipped defaults, and the
  shipped default was not reaching it. `gcode-to-text` was **not** re-run: the
  agent did run, so the failure is scored as it stands.

## Results

### Full run of 2026-09-11

`results/alma-full-20260911-2300/`: Alma `e80a5ec8` (v0.4.36) on golden
checkpoint `alma-golden-v10`, Kimi K3 via Fireworks, 4 vCPU / 8 GiB, upstream
pipeline `e837a70` plus the two hunks in `eval-deviations.patch`, the official
15-host runtime allowlist, one trial per task from a fresh checkpoint restore,
scored by the unmodified official verifiers and extractor.

| | Alma (2026-09-11) | Alma (2026-09-07) | best published (Codex) |
| --- | --- | --- | --- |
| Pass rate | **83.3 % (25/30)** | 73.3 % (22/30) | 66.7 % (20/30) |
| Terminal-Bench (21 tasks) | 17 pass / 4 fail | 17 pass / 4 fail | 15 pass / 6 fail |
| DeepSWE (9 tasks) | 8 pass / 1 fail | 5 pass / 4 fail | 5 pass / 4 fail |
| Cost per pass (`effective_cost_per_pass`) | $2.40 | $2.40 | $3.47 |
| Total API cost | $60.01 | $52.88 | n/a |
| Median cost per passed task | $0.31 | $0.20 | $0.12 |
| Median time per passed task | 4 m 32 s | 4 m 26 s | 6 m 43 s |
| Median cache hit rate | 89.7 % | 90.3 % | 88.0 % |
| Mean turns | 39.8 | 31.7 | n/a |
| Infra-invalid trials | 0 | 0 | n/a |
| Wall clock (agent time, sum) | 6 h 28 m | n/a | n/a |

Per-task results, costs, turns and links to the evidence are in
[`results/alma-full-20260911-2300/REPORT.md`](results/alma-full-20260911-2300/REPORT.md).
Against the twelve published configurations Alma ranks 1 of 13 on pass rate.
The two third-party submissions open upstream at the time of writing, mcode
(PR #13, 23/30 on the Moonshot API, costs repriced) and KOT (PR #9, 23/30 on the
Moonshot API), are also below 25/30; neither was run through this pipeline, so
that is a comparison of recorded numbers, not of environments.

The five failures: `meriyah-explicit-resource-declarations` (F2P near miss,
fails in every Alma run so far), `chess-best-move` (never wrote the answer
file), `code-from-image` (wrong transcription), `gcode-to-text` (wrong
transcription of its own rendering), and `sanitize-git-repo`, which passed on
2026-09-07 and fails here on `test_no_other_files_changed`: the secret was
removed and replaced correctly (2 of 3 tests pass) but the history rewrite
dropped a commit object the verifier resolves by SHA. Three tasks no published
configuration passes were solved: `scc-bounded-memory-spilling`,
`kv-store-grpc` and `largest-eigenval`.

**What changed between the runs.** `git diff 8e16a5cf e80a5ec8 -- eval/`
is the driver work already described in the Files table and the deviation
list (explicit tool list, mid-turn time-check steer, per-call usage log,
honest turn status: `695f937a`, `e407f374`, `f6b4378a`, `97990653`,
`3ab6793d`, `c41d9afe`). In Alma's core, the commits that came out of reading
the 2026-09-07 trajectories are `f6ce7477` (retry Fireworks NaN faults;
auto-compact defaults reach a headless server), `8d83b4b0` / `3b105ff2`
(workspace hygiene: no stray build products; verify the criterion as written),
`25a0c981` / `1ea60b48` (write the task's named output file before the first
expensive step and improve it in place), `8cd88e3b` (redacted secrets get a
reference the agent can hand back to local tools), `d4a4befc` (an explicit
Bash timeout is honoured instead of auto-backgrounding at 60 s), `68e6afbe`
(a PNG under the size caps is no longer re-encoded to JPEG before the model
sees it), `6443cfda` (a retried generation resumes from the persisted partial
turn instead of re-sending the bare prompt) and `e80a5ec8` (Bash output is
clipped to 30 k characters per stream, head and tail kept). `e80a5ec8` also
carries unrelated product work merged in the same window (presentations,
image-context budgeting, DeepSeek routing, the v0.4.36 release); none of it
touches the tool loop, the prompt or the driver.

**Between the two recorded runs.** Two further full runs were made on
2026-09-10 (checkpoints `alma-golden-v8` on Alma `49a834cc` and `alma-golden-v9`
on `25a0c981`: 22/30 and 23/30) and a first attempt at this run reached 8/30 on 2026-09-11. The
operator machine rebooted that evening and its temporary directory, which held
all three runs' evidence, was cleared. Only the per-task console tables
survive, so those runs are not recorded here and no number from them is used
above; the run recorded here was started from scratch on the same checkpoint
afterwards and its evidence lives outside any temporary directory.

**How the run was driven.** The official `run-trials.sh` was invoked
repeatedly by a small supervisor loop, unmodified, relying on its own resume
semantics: a trial marked `success`/`failure` is kept, a trial whose runtime
was retained (`recovery: true`) is reconnected and its evidence collected, a
trial whose restore or image pull failed is restored afresh. That was needed
because the Runta API was unreachable from the operator for about six hours
on the night of 2026-09-12 (26 trials failed at `checkpoint restore` before
any agent started; those attempts are archived under `attempts/` in the run
directory), because two trials (`fastapi-deprecation-response-headers`,
`extract-elf`) had their evidence transfer interrupted after the agent had
finished and were reclaimed from the retained runtime, and because
`scc-bounded-memory-spilling` hit one `task image pull failed` before
starting. No task's agent ran more than once: every archived attempt is an
`infra_invalid` that ended before the runner was launched. Midway, the
controller was moved from a laptop to an always-on machine with the same
`runta` CLI and the same eval checkout; the runtime in flight (`httpx`)
was reconnected, not restarted, and no harness file changed.

### Full runs of 2026-09-07

Full runs of 2026-09-07 (`results/alma-full-20260907-1339/` and
`results/pi-control-20260907-1339/`, Alma `8e16a5cf` on golden checkpoint
`alma-golden-v3d`, Pi `0.84.2` on `pi-golden-v2`, Kimi K3 via Fireworks,
4 vCPU / 8 GiB, one trial per task from a fresh checkpoint restore, scored by
the unmodified official verifiers and extractor). Both ran the same day on the
same pipeline with the same egress policy and the same model route, so this is
the like-for-like comparison; the numbers against the published table follow it.

| | Alma | Pi, control run | Pi, published (2026-08-22) |
| --- | --- | --- | --- |
| Pass rate | **73.3 % (22/30)** | 70.0 % (21/30) | 60.0 % (18/30) |
| Terminal-Bench (21 tasks) | 17 pass / 4 fail | 17 pass / 4 fail | 16 pass |
| DeepSWE (9 tasks) | 5 pass / 4 fail | 4 pass / 5 fail | 2 pass |
| Cost per pass (`effective_cost_per_pass`) | $2.40 | $1.06 | $2.43 |
| Total API cost | $52.88 | $22.28 | $43.79 |
| Median cost per passed task | $0.20 | $0.14 | n/a |
| Median time per passed task | 4 m 26 s | 4 m 49 s | 7 m 33 s |
| Median cache hit rate | 90.3 % | 83.8 % | 79.4 % |
| Mean turns | 31.7 | 20.9 | 18.7 |
| Infra-invalid trials | 0 | 0 | n/a |

Alma is ahead of the control by one task, and ranks 1 of 13 on pass rate
against the twelve published configurations. One task is inside single-trial
noise: nothing here says Alma is reliably better than Pi, only that on this
run, in this environment, it scored higher. Alma spends 2.3 times as much to
get there.

Head to head, Alma passes `arktype-json-schema-refs-dependencies`,
`python-statemachine-state-data-scoping` and `code-from-image` where Pi fails;
Pi passes `scc-bounded-memory-spilling` and `dna-insert` where Alma fails. Six
tasks defeat both: `expr-try-catch-errors`, `katex-multicolumn-array-spans`,
`meriyah-explicit-resource-declarations`, `gcode-to-text`, `largest-eigenval`
and `polyglot-c-py`. Alma's four DeepSWE failures are all near misses on the
fail-to-pass set (`expr` 78/79, `katex` 92/94, `meriyah` 46/49, `scc` 28/31)
with every pass-to-pass test still green.

Every Alma trial finished inside the task's own `agent_timeout_sec`, so the
5000 s inner cap of the time-budget change never granted Alma time the
official per-task limit would have denied it (deviation 2 applies both limits
to both agents; Pi hit the per-task limit on `code-from-image` at 1200 s and
`gcode-to-text` at 900 s, and both count as failures). Per-task results, costs,
turns and links to the evidence are in
[`results/alma-full-20260907-1339/REPORT.md`](results/alma-full-20260907-1339/REPORT.md)
and
[`results/pi-control-20260907-1339/REPORT.md`](results/pi-control-20260907-1339/REPORT.md).

The environment caveat from the 2026-09-05 control run is unchanged and still
governs any comparison with the published table: the trial-time egress
allowlist (deviation 7) lets the agent install packages, and the published runs'
egress is not recorded. It applies equally to both 2026-09-07 runs.

### The two runs of 2026-09-05

Full run of 2026-09-05 (`results/alma-full-20260905-0431/`, Alma `a23eb43c`,
golden checkpoint `alma-golden-v2`, Kimi K3 via Fireworks, 4 vCPU / 8 GiB, one
trial per task from a fresh checkpoint restore, scored by the unmodified official
verifiers and extractor):

| | Alma | best published (Codex) |
| --- | --- | --- |
| Pass rate | **70.0 % (21/30)** | 66.7 % (20/30) |
| Terminal-Bench (21 tasks) | 17 pass / 4 fail | 15 pass / 6 fail |
| DeepSWE (9 tasks) | 4 pass / 3 fail / 2 timeout | 5 pass / 4 fail |
| Cost per pass (`effective_cost_per_pass`) | $2.26 | $3.47 |
| Median cost per passed task | $0.20 | $0.12 |
| Median time per passed task | 3 m 26 s | 6 m 43 s |
| Median cache hit rate | 85.8 % | 88.0 % |

Alma ranks 1 of 13 on pass rate against the twelve published configurations.
Per-task results, costs, turns and links to the evidence are in
[`results/alma-full-20260905-0431/REPORT.md`](results/alma-full-20260905-0431/REPORT.md).
Failures worth knowing about: `polyglot-c-py` (correct program, left a stray build
binary next to it), `gcode-to-text` (the task's own 900 s agent timeout),
`dna-insert`, `build-cython-ext` (10/11 tests), `katex` (F2P 92/94), `httpx`
(F2P 117/122 on the re-run, see deviation 11), `expr` (F2P 38/79), and the two
5400 s timeouts of deviation 13.

#### Pi control run: the published baseline through the same pipeline

To check that the environment built here is comparable with the one behind the
published table, the published `pi-responses` configuration (Pi `0.84.2`, the
version in the eval repo's `metadata/harness-versions.json`) was re-run on
2026-09-05 through the identical patched pipeline: same checkpoint recipe
(`pi-golden-v2`, manifest in the results directory), same 4 vCPU / 8 GiB, same
egress policy, same model route, same official verifiers, extractor and
aggregation scripts (`results/pi-control-20260905-2010/`). Published Pi scored
18/30; the control run scored 23/30.

| | Pi, published (2026-08-22) | Pi, control run (2026-09-05) | Alma (2026-09-05) |
| --- | --- | --- | --- |
| Pass rate | 60.0 % (18/30) | **76.7 % (23/30)** | 70.0 % (21/30) |
| Terminal-Bench (21 tasks) | 16 pass | 18 pass | 17 pass |
| DeepSWE (9 tasks) | 2 pass | 5 pass | 4 pass |
| Cost per pass | $2.43 | $1.98 | $2.26 |
| Total cost | $43.79 | $45.50 | $47.37 |
| Median time per passed task | 7 m 33 s | 3 m 44 s | 3 m 26 s |
| Median cache hit rate | 79.4 % | 84.1 % | 85.8 % |
| Mean turns | 18.7 | 40.2 | 31.9 |

Per task, the control run passes seven tasks the published run failed
(`chess-best-move`, `code-from-image`, `kv-store-grpc`, `largest-eigenval`,
`fastapi-deprecation-response-headers`, `expr-try-catch-errors`,
`katex-multicolumn-array-spans`) and fails two it passed (`dna-insert`,
`extract-elf`). The published `expr` attempt gave up after 12 turns and $0.56;
the control attempt passed after 262 turns and $8.81. The published
`kv-store-grpc` attempt failed after 72 turns; the control attempt passed in 9.

What this means for the table above:

- The environment is not the explanation for Alma's number. The published Pi
  gains five tasks in it, more than the three Alma has over the published Pi.
- The most likely cause is deviation 7, the trial-time egress allowlist, and
  it acts on the agent, not only on the verifiers. The trajectories show it: in
  the control run Pi passes `kv-store-grpc` after `pip install grpcio` succeeds,
  `code-from-image` after `apt-get install tesseract-ocr`, `largest-eigenval`
  after `apt-get install gcc`; Alma's passes on `kv-store-grpc`,
  `code-from-image` and `chess-best-move` rest on the same kind of install.
  The published `kv-store-grpc` attempt failed after 72 turns where the control
  passed in 9, which is what an agent that cannot reach PyPI looks like. What
  egress the published runs actually had is not recorded (the policy in the
  official script would block their own verifiers, so it was not that one
  either). Model-side drift between the two dates and single-attempt variance
  remain on the list, but behind this one.
- Because the allowlist is the same for both 2026-09-05 runs, it does not
  favour Alma over Pi or the reverse; it only breaks the comparison with the
  published table.
- The like-for-like comparison is therefore the one within 2026-09-05, and on
  it Alma is second to Pi: 21 versus 23, at $2.26 versus $1.98 per pass, with a
  faster median. Pi passes `polyglot-c-py`, `build-cython-ext`, `expr` and
  `katex` where Alma fails; Alma passes `extract-elf` and
  `scc-bounded-memory-spilling` where Pi fails. On this pair of runs "rank 1 of
  13" holds only against the published numbers, and should be read that way.
  The 2026-09-07 pair above, made after the harness fixes, reverses the order
  (22 versus 21), and the same caution applies to it in the other direction: a
  one-task lead is not a durable one.

Per-task results and evidence for the control are in
[`results/pi-control-20260905-2010/REPORT.md`](results/pi-control-20260905-2010/REPORT.md).
