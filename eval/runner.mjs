#!/usr/bin/env node
/**
 * Alma container-benchmark runner.
 *
 * Drives Alma-the-agent (not the CLI) through its HTTP + WebSocket API against
 * containerized benchmark tasks, then scores each with the task's own upstream
 * verifier. Every task runs in its own Docker image; Alma reaches into that
 * container as a REMOTE WORKSPACE via an ssh→docker-exec shim (see
 * ssh-docker-shim.sh + ALMA_SSH_BIN), so the real agent loop — Bash tool, file
 * daemon over stdio, git — runs unmodified inside the task environment.
 *
 * This is harness-agnostic: point --manifest at a task list and it runs. Built
 * for Runta Eval (Terminal-Bench 2.1 + DeepSWE) but the verifier shapes are
 * pluggable per task ("family").
 *
 *   1. docker run the task image (network per the manifest; on the --docker-host)
 *   2. inject a static node (Alma's file daemon needs a runtime in the container)
 *   3. register the container to a headless Alma instance as a remote host
 *   4. create workspace + thread, send the instruction over /ws/threads
 *   5. poll until the turn ends (or stop it at the task's agent timeout)
 *   6. run the upstream verifier, record pass/fail + timing
 *
 * Prerequisites — a headless Alma instance launched with, at minimum:
 *   ALMA_SSH_BIN=<abs path to eval/ssh-docker-shim.sh>   (route ssh→docker exec)
 *   ALMA_HEADLESS=1 ALMA_TOOL_APPROVAL=allow             (no interactive approval)
 *   ALMA_START_HIDDEN=1                                  (dev builds: no window)
 * and a provider configured for the model under test. See eval/README.md.
 *
 * Node 20.10+ (uses the global WebSocket and fetch — no npm deps).
 *
 * Usage:
 *   node eval/runner.mjs --port <almaPort> --model <providerId:modelId> \
 *     --manifest <tasks.json> [--out results] [--workdir .work] \
 *     [--docker-host ssh://host] [--tasks id1,id2] [--only-family tb|swe] \
 *     [--concurrency N] [--prefix bench-] [--node-binary <path>] \
 *     [--expect-provider <id>]
 */
import { execFile } from 'node:child_process';
import { promisify } from 'node:util';
import fs from 'node:fs';
import path from 'node:path';
import os from 'node:os';
import { fileURLToPath } from 'node:url';

const execFileP = promisify(execFile);
const HERE = path.dirname(fileURLToPath(import.meta.url));
const args = process.argv.slice(2);
const arg = (name, def) => {
    const i = args.indexOf(`--${name}`);
    return i !== -1 && args[i + 1] !== undefined ? args[i + 1] : def;
};
const flag = name => args.includes(`--${name}`);

const PORT = arg('port');
const MODEL = arg('model');
const MANIFEST = arg('manifest');
if (!PORT || !MODEL || !MANIFEST) {
    console.error('required: --port <almaPort> --model <providerId:modelId> --manifest <tasks.json>');
    process.exit(1);
}
const BASE = `http://127.0.0.1:${PORT}`;
const WORKDIR = path.resolve(arg('workdir', path.join(process.cwd(), '.runta-work')));
// resolve, not join: an absolute --out must land where the caller said, not
// get appended under the work dir (which silently created a nested mirror).
const RESULTS_DIR = path.resolve(WORKDIR, arg('out', 'results'));
const DOCKER_HOST = arg('docker-host', process.env.DOCKER_HOST || '');
const PREFIX = arg('prefix', 'bench-');
const CONC = Math.max(1, parseInt(arg('concurrency', '3'), 10));
const ONLY = arg('tasks') ? arg('tasks').split(',') : null;
const FAMILY = arg('only-family', null);
const EXPECT_PROVIDER = arg('expect-provider', MODEL.split(':')[0]);
const NODE_BINARY_ARG = arg('node-binary', null);
fs.mkdirSync(RESULTS_DIR, { recursive: true });

const DOCKER_OP_TIMEOUT = 180_000; // docker-over-ssh can wedge on dial-stdio; fail fast
const DOCKER_ENV = { ...process.env, ...(DOCKER_HOST ? { DOCKER_HOST } : {}) };
const sleep = ms => new Promise(r => setTimeout(r, ms));
const log = (...a) => console.log(new Date().toISOString().slice(11, 19), ...a);

const sh = async (cmd, cmdArgs, opts = {}) => {
    try {
        const env = cmd === 'docker' ? DOCKER_ENV : opts.env;
        const { stdout, stderr } = await execFileP(cmd, cmdArgs, { maxBuffer: 64 * 1024 * 1024, ...opts, env: env ?? opts.env });
        return { code: 0, stdout, stderr };
    } catch (e) {
        return { code: e.code ?? 1, stdout: e.stdout ?? '', stderr: e.stderr ?? String(e) };
    }
};
const api = async (method, p, body) => {
    const res = await fetch(`${BASE}${p}`, {
        method,
        headers: { 'Content-Type': 'application/json' },
        body: body === undefined ? undefined : JSON.stringify(body),
    });
    const text = await res.text();
    let json;
    try {
        json = JSON.parse(text);
    } catch {
        json = text;
    }
    if (!res.ok) throw new Error(`${method} ${p} → ${res.status}: ${text.slice(0, 300)}`);
    return json;
};

// ── static node for the in-container file daemon ─────────────────────────────
const NODE_VERSION = 'v22.14.0';
const nodeFetchInflight = new Map(); // tag → Promise<dest>, so concurrent workers share one download
function nodeBinaryFor(arch) {
    if (NODE_BINARY_ARG) return Promise.resolve(NODE_BINARY_ARG);
    const tag = arch === 'aarch64' || arch === 'arm64' ? 'arm64' : 'x64';
    if (nodeFetchInflight.has(tag)) return nodeFetchInflight.get(tag);
    const p = fetchNode(tag);
    nodeFetchInflight.set(tag, p);
    return p;
}
async function fetchNode(tag) {
    const cacheDir = path.join(WORKDIR, 'node-cache');
    fs.mkdirSync(cacheDir, { recursive: true });
    const dest = path.join(cacheDir, `node-linux-${tag}`);
    if (fs.existsSync(dest)) return dest;
    log(`fetching linux-${tag} node for the in-container daemon…`);
    const tarball = path.join(cacheDir, `node-${tag}.tar.xz`);
    const url = `https://nodejs.org/dist/${NODE_VERSION}/node-${NODE_VERSION}-linux-${tag}.tar.xz`;
    const r = await sh('bash', ['-c', `curl -fsSL -o ${JSON.stringify(tarball)} ${JSON.stringify(url)} && tar -xJf ${JSON.stringify(tarball)} -C ${JSON.stringify(cacheDir)} node-${NODE_VERSION}-linux-${tag}/bin/node && mv ${JSON.stringify(path.join(cacheDir, `node-${NODE_VERSION}-linux-${tag}`, 'bin', 'node'))} ${JSON.stringify(dest)} && rm -rf ${JSON.stringify(tarball)} ${JSON.stringify(path.join(cacheDir, `node-${NODE_VERSION}-linux-${tag}`))}`]);
    if (r.code !== 0 || !fs.existsSync(dest)) throw new Error(`node fetch failed: ${r.stderr.slice(-200)}`);
    return dest;
}

// ── docker lifecycle ─────────────────────────────────────────────────────────
function containerName(task) {
    return `${PREFIX}${task.id}`.slice(0, 60).replace(/[^a-zA-Z0-9_.-]/g, '-');
}
async function startContainer(task) {
    const name = containerName(task);
    await sh('docker', ['rm', '-f', name]);
    const envArgs = Object.entries(task.envVars || {}).flatMap(([k, v]) => ['-e', `${k}=${v}`]);
    const netArgs = task.agentNetworkOff ? ['--network', 'none'] : [];
    // Resource caps keep concurrent emulated containers from starving the host.
    const mem = task.memoryMb ? `${task.memoryMb}m` : task.family === 'deep-swe' ? '8g' : '2g';
    const resArgs = ['--memory', mem, '--cpus', String(task.cpus || 2)];
    const platform = task.platform ? ['--platform', task.platform] : ['--platform', 'linux/amd64'];
    const run = await sh('docker', ['run', '-d', ...platform, '--name', name, ...netArgs, ...resArgs, '--entrypoint', 'sh', task.image, '-c', 'sleep infinity'], { timeout: DOCKER_OP_TIMEOUT });
    if (run.code !== 0) throw new Error(`docker run failed: ${run.stderr.slice(0, 400)}`);
    const arch = (await sh('docker', ['exec', name, 'uname', '-m'], { timeout: DOCKER_OP_TIMEOUT })).stdout.trim();
    const nodeBin = await nodeBinaryFor(arch);
    if (fs.existsSync(nodeBin)) {
        await sh('docker', ['cp', nodeBin, `${name}:/usr/local/bin/node`], { timeout: DOCKER_OP_TIMEOUT });
        await sh('docker', ['exec', name, 'chmod', '+x', '/usr/local/bin/node']);
    }
    await sh('docker', ['exec', name, 'sh', '-c', `mkdir -p ${task.workdir || '/app'} /logs/verifier /logs/artifacts`]);
    return name;
}

async function setupAlma(task, container) {
    // Idempotent: a host with this sshTarget may linger from an interrupted run.
    let host = await api('POST', '/api/remote-hosts', { name: `${PREFIX}${task.id}`, sshTarget: container, source: 'manual' }).catch(e => ({ __err: String(e) }));
    if (host.__err) {
        const hosts = await api('GET', '/api/remote-hosts').catch(() => []);
        const existing = Array.isArray(hosts) ? hosts.find(h => h.sshTarget === container) : null;
        if (!existing) throw new Error(host.__err);
        host = { host: existing };
    }
    const hostId = host.host?.id ?? host.id;
    // Idempotent for the same reason as the host above: an interrupted run can
    // leave the workspace behind, and POST then 409s.
    let ws = await api('POST', '/api/workspaces', { path: task.workdir || '/app', name: `${PREFIX}${task.id}`, remoteHostId: hostId }).catch(e => ({ __err: String(e) }));
    if (ws.__err) {
        const all = await api('GET', '/api/workspaces').catch(() => []);
        const existing = Array.isArray(all) ? all.find(w => w.remoteHostId === hostId && w.path === (task.workdir || '/app')) : null;
        if (!existing) throw new Error(ws.__err);
        ws = { workspace: existing };
    }
    const wsId = ws.workspace?.id ?? ws.id;
    const thread = await api('POST', '/api/threads', { title: `${PREFIX}${task.id}`, model: MODEL });
    await api('PUT', `/api/threads/${thread.id}`, { workspaceId: wsId });
    return { hostId, wsId, threadId: thread.id };
}

function ws(type, data) {
    return new Promise((resolve, reject) => {
        const sock = new WebSocket(`ws://127.0.0.1:${PORT}/ws/threads`);
        sock.addEventListener('open', () => {
            sock.send(JSON.stringify({ type, data }));
            setTimeout(() => {
                sock.close();
                resolve();
            }, 1200);
        });
        sock.addEventListener('error', e => reject(new Error('ws error: ' + (e.message || 'unknown'))));
    });
}
const sendInstruction = (threadId, text) =>
    ws('generate_response', { threadId, model: MODEL, userMessage: { role: 'user', parts: [{ type: 'text', text }] }, source: 'bench-eval' });
const stopGeneration = threadId => ws('stop_generation', { threadId }).catch(() => {});

// Pull whatever the thread recorded about a failed turn, so a configuration
// fault names itself instead of hiding behind a generic timeout.
function describeThreadError(t) {
    const msgs = t?.messages ?? t?.thread?.messages ?? [];
    for (const m of [...msgs].reverse()) {
        for (const p of m?.parts ?? []) {
            const txt = p?.errorText || p?.text || '';
            if (/error|unsupported|unauthorized|forbidden|not found|invalid/i.test(txt)) return txt.slice(0, 300);
        }
    }
    return null;
}

async function waitForTurn(threadId, timeoutSec) {
    const deadline = Date.now() + timeoutSec * 1000;
    // A turn that never *starts* is a configuration fault — wrong provider type,
    // unusable model, dead socket — not a slow agent, and the two are not
    // distinguishable from isGenerating alone. Polling until the task budget ran
    // out reported those faults as "TIMED OUT" and silently burned the agent
    // budget on every task in the suite. Give the turn a short window to begin,
    // then fail loudly with whatever the thread recorded.
    const startBy = Date.now() + Math.min(120_000, timeoutSec * 1000);
    let sawGenerating = false;
    while (Date.now() < deadline) {
        await sleep(5000);
        let t;
        try {
            t = await api('GET', `/api/threads/${threadId}`);
        } catch {
            continue; /* transient */
        }
        if (t.isGenerating) sawGenerating = true;
        else if (sawGenerating) return true;
        else if (Date.now() > startBy) {
            const why = describeThreadError(t) || 'no error recorded on the thread — check the Alma log and the provider config';
            throw new Error(`generation never started: ${why}`);
        }
    }
    return false;
}

// ── verifiers ────────────────────────────────────────────────────────────────
async function grantVerifierNetwork(task, container) {
    if (!task.agentNetworkOff) return;
    // A container started with --network none has an empty resolv.conf and cannot
    // be `network connect`ed while on the private "none" net — disconnect first.
    await sh('docker', ['network', 'disconnect', 'none', container]);
    await sh('docker', ['network', 'connect', 'bridge', container]);
    await sh('docker', ['exec', container, 'sh', '-c', 'echo "nameserver 8.8.8.8" > /etc/resolv.conf']);
}
async function verifyInContainer(task, container) {
    // Terminal-Bench shape: copy tests/ in, run test.sh, read /logs/verifier/reward.txt.
    await sh('docker', ['cp', path.resolve(task.testsDir), `${container}:/tests`]);
    await grantVerifierNetwork(task, container);
    const res = await sh('docker', ['exec', '-w', task.workdir || '/app', container, 'bash', '/tests/test.sh'], { timeout: task.verifierTimeoutSec * 1000 });
    const reward = (await sh('docker', ['exec', container, 'sh', '-c', 'cat /logs/verifier/reward.txt 2>/dev/null'])).stdout.trim();
    return { passed: reward === '1', reward: reward || null, verifierLog: (res.stdout + res.stderr).slice(-4000) };
}
async function verifyWithPatch(task, container) {
    // DeepSWE shape: collect model.patch from the agent container, then run a
    // separate verifier image (pinned base + hidden tests) against it.
    for (const cmd of task.collect || []) await sh('docker', ['exec', container, 'sh', '-c', cmd], { timeout: 300_000 });
    const patchLocal = path.join(RESULTS_DIR, `${task.id}.model.patch`);
    await sh('docker', ['cp', `${container}:/logs/artifacts/model.patch`, patchLocal]);
    if (!fs.existsSync(patchLocal)) fs.writeFileSync(patchLocal, '');
    const img = `${PREFIX}verify-${task.id}`.toLowerCase();
    const build = await sh('docker', ['build', '--platform', 'linux/amd64', '-t', img, path.resolve(task.testsDir)], { timeout: 1800_000 });
    if (build.code !== 0) return { passed: false, reward: null, verifierLog: `verifier build failed: ${build.stderr.slice(-2000)}` };
    const vname = `${PREFIX}verifier-${task.id}`.slice(0, 60);
    await sh('docker', ['rm', '-f', vname]);
    const run = await sh('docker', ['run', '-d', '--platform', 'linux/amd64', '--name', vname, '--network', 'none', '--entrypoint', 'sh', img, '-c', 'sleep infinity'], { timeout: DOCKER_OP_TIMEOUT });
    if (run.code !== 0) return { passed: false, reward: null, verifierLog: `verifier run failed: ${run.stderr.slice(-2000)}` };
    try {
        await sh('docker', ['exec', vname, 'mkdir', '-p', '/logs/artifacts', '/logs/verifier']);
        await sh('docker', ['cp', patchLocal, `${vname}:/logs/artifacts/model.patch`]);
        const res = await sh('docker', ['exec', '-w', '/app', vname, 'bash', '/tests/test.sh'], { timeout: task.verifierTimeoutSec * 1000 });
        const rtxt = (await sh('docker', ['exec', vname, 'sh', '-c', 'cat /logs/verifier/reward.txt 2>/dev/null'])).stdout.trim();
        const rjson = (await sh('docker', ['exec', vname, 'sh', '-c', 'cat /logs/verifier/reward.json 2>/dev/null'])).stdout.trim();
        let passed = rtxt === '1';
        let reward = rtxt || null;
        if (rjson) {
            try {
                const rj = JSON.parse(rjson);
                reward = JSON.stringify(rj);
                passed = rj.reward === 1 || rj.reward === 1.0;
            } catch {
                /* keep txt */
            }
        }
        return { passed, reward, verifierLog: (res.stdout + res.stderr).slice(-4000) };
    } finally {
        await sh('docker', ['rm', '-f', vname]);
    }
}
const verify = (task, container) => (task.verifier === 'patch' || task.family === 'deep-swe' ? verifyWithPatch : verifyInContainer)(task, container);

async function cleanup({ hostId, wsId, threadId }, container) {
    for (const [kind, id] of [['threads', threadId], ['workspaces', wsId], ['remote-hosts', hostId]]) {
        if (id) await api('DELETE', `/api/${kind}/${id}`).catch(() => {});
    }
    await sh('docker', ['rm', '-f', container]);
}

async function pull(task) {
    let r = { code: 1, stderr: '' };
    for (let a = 0; a < 6; a++) {
        r = await sh('docker', ['pull', '--platform', task.platform || 'linux/amd64', task.image], { timeout: 1800_000 });
        if (r.code === 0) break;
        if (!/toomanyrequests|rate exceeded|429/i.test(r.stderr)) break;
        const w = 30_000 * (a + 1);
        log(`pull rate-limited for ${task.id}, waiting ${w / 1000}s (${a + 1}/6)`);
        await sleep(w);
    }
    if (r.code !== 0) throw new Error(`image pull failed: ${r.stderr.slice(-300)}`);
}

async function runTask(task) {
    const resultPath = path.join(RESULTS_DIR, `${task.id}.json`);
    if (fs.existsSync(resultPath)) {
        log(`SKIP ${task.id} (already done)`);
        return JSON.parse(fs.readFileSync(resultPath, 'utf8'));
    }
    log(`=== ${task.id} [${task.family}] ${task.image}`);
    const started = Date.now();
    let container = null;
    let ids = {};
    const rec = { task: task.id, family: task.family, model: MODEL, passed: false, reward: null, error: null, agentSeconds: null, finished: false };
    try {
        await pull(task);
        container = await startContainer(task);
        ids = await setupAlma(task, container);
        const instruction = fs.readFileSync(path.resolve(task.instruction), 'utf8');
        const agentStart = Date.now();
        await sendInstruction(ids.threadId, instruction);
        rec.finished = await waitForTurn(ids.threadId, task.agentTimeoutSec);
        rec.agentSeconds = Math.round((Date.now() - agentStart) / 1000);
        log(`agent ${rec.finished ? 'finished' : 'TIMED OUT'} after ${rec.agentSeconds}s [${task.id}]`);
        if (!rec.finished) {
            await stopGeneration(ids.threadId);
            await sleep(3000);
        }
        const v = await verify(task, container);
        rec.passed = v.passed;
        rec.reward = v.reward;
        fs.writeFileSync(path.join(RESULTS_DIR, `${task.id}.verifier.log`), v.verifierLog ?? '');
    } catch (err) {
        rec.error = String(err).slice(0, 500);
        log(`ERROR ${task.id}: ${rec.error}`);
    } finally {
        if (container) await cleanup(ids, container);
    }
    rec.totalSeconds = Math.round((Date.now() - started) / 1000);
    fs.writeFileSync(resultPath, JSON.stringify(rec, null, 1));
    log(`${rec.passed ? 'PASS ✅' : 'FAIL ❌'} ${task.id} (${rec.totalSeconds}s)`);
    return rec;
}

// ── main ─────────────────────────────────────────────────────────────────────
const MANIFEST_DIR = path.dirname(path.resolve(MANIFEST));
// Manifest paths (instruction, testsDir) may be relative — resolve them against
// the manifest's own directory so the runner works from any CWD.
const resolveRel = p => (p && !path.isAbsolute(p) ? path.join(MANIFEST_DIR, p) : p);
const tasks = JSON.parse(fs.readFileSync(path.resolve(MANIFEST), 'utf8'))
    .map(t => ({ ...t, instruction: resolveRel(t.instruction), testsDir: resolveRel(t.testsDir) }))
    .filter(t => {
    if (ONLY) return ONLY.includes(t.id);
    if (FAMILY) return t.family === FAMILY || (FAMILY === 'tb' && t.family === 'terminal-bench') || (FAMILY === 'swe' && t.family === 'deep-swe');
    return true;
});

// Instance-identity guard: refuse unless :PORT is an ISOLATED eval instance
// (a dead eval instance's port can be taken over by a real one — tasks would
// then leak into it). Expect only the model's provider and no real history.
{
    const provs = await api('GET', '/api/providers').catch(() => []);
    const ids = (Array.isArray(provs) ? provs : []).filter(p => p.type !== 'plugin').map(p => p.id);
    const threads = await api('GET', '/api/threads').catch(() => []);
    const real = (Array.isArray(threads) ? threads : []).filter(t => !String(t.title || '').startsWith(PREFIX));
    if (!(ids.length <= 2 && ids.includes(EXPECT_PROVIDER)) || real.length > 5) {
        console.error(`REFUSING: :${PORT} is not an isolated eval instance (providers=${JSON.stringify(ids)}, expect=${EXPECT_PROVIDER}, non-bench threads=${real.length}).`);
        process.exit(2);
    }
}

log(`${tasks.length} task(s) · model ${MODEL} · Alma :${PORT} · docker ${DOCKER_HOST || 'local'} · concurrency ${CONC}`);
const queue = [...tasks];
const all = [];
await Promise.all(
    Array.from({ length: Math.min(CONC, queue.length) }, async () => {
        while (queue.length) all.push(await runTask(queue.shift()));
    })
);
const passed = all.filter(r => r.passed).length;
log(`DONE: ${passed}/${all.length} passed`);
fs.writeFileSync(path.join(RESULTS_DIR, 'summary.json'), JSON.stringify({ model: MODEL, passed, total: all.length, results: all }, null, 1));
