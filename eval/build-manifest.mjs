#!/usr/bin/env node
/**
 * Build a runner manifest (tasks.json) for Runta Eval from local checkouts of
 * the public task repos. No TOML dependency — extracts only the handful of
 * fields the runner needs via targeted parsing.
 *
 *   runta-eval-results  (github.com/runta-dev/runta-eval-results) — task list,
 *                        instruction.md, and each task.toml (image, timeouts).
 *   terminal-bench-2.1  (github.com/harbor-framework/terminal-bench-2-1) — the
 *                        TB verifier tests/ dir per task.
 *   deep-swe            (github.com/datacurve-ai/deep-swe) — the DeepSWE
 *                        verifier tests/ dir per task.
 *
 * Usage:
 *   node eval/build-manifest.mjs --runta <dir> --tb <dir> --swe <dir> --out tasks.json
 */
import fs from 'node:fs';
import path from 'node:path';

const args = process.argv.slice(2);
const arg = (n, d) => {
    const i = args.indexOf(`--${n}`);
    return i !== -1 ? args[i + 1] : d;
};
const RUNTA = arg('runta');
const TB = arg('tb');
const SWE = arg('swe');
const OUT = arg('out', 'tasks.json');
if (!RUNTA || !TB || !SWE) {
    console.error('required: --runta <dir> --tb <dir> --swe <dir> [--out tasks.json]');
    process.exit(1);
}

// Minimal TOML field readers (flat keys + a couple of nested sections we need).
const str = (toml, key) => (toml.match(new RegExp(`${key}\\s*=\\s*"([^"]*)"`)) || [])[1];
const num = (toml, key) => {
    const m = toml.match(new RegExp(`${key}\\s*=\\s*([\\d.]+)`));
    return m ? Number(m[1]) : undefined;
};
const bool = (toml, key) => {
    const m = toml.match(new RegExp(`${key}\\s*=\\s*(true|false)`));
    return m ? m[1] === 'true' : undefined;
};
// [[verifier.collect]] command = "..." blocks
const collectCommands = toml =>
    [...toml.matchAll(/\[\[verifier\.collect\]\][\s\S]*?command\s*=\s*"((?:[^"\\]|\\.)*)"/g)].map(m => m[1].replace(/\\"/g, '"').replace(/\\\\/g, '\\'));

const tasks = [];
for (const id of fs.readdirSync(path.join(RUNTA, 'tasks')).sort()) {
    const tdir = path.join(RUNTA, 'tasks', id);
    const tomlPath = path.join(tdir, 'task.toml');
    if (!fs.existsSync(tomlPath)) continue;
    const toml = fs.readFileSync(tomlPath, 'utf8');
    const name = str(toml, 'name') || '';
    const family = name.startsWith('datacurve/') ? 'deep-swe' : 'terminal-bench';
    const image = str(toml, 'docker_image');
    const agentT = num(toml.split('[agent]')[1] || toml, 'timeout_sec') || 900;
    const verifierT = num(toml.split('[verifier]')[1] || toml, 'timeout_sec') || 900;
    const upstreamDir = family === 'terminal-bench' ? path.join(TB, 'tasks', id) : path.join(SWE, 'tasks', id);
    const testsDir = path.join(upstreamDir, 'tests');
    // Network policy comes from the ORIGINATING suite, not from the re-publication.
    // runta-eval-results ships all 21 Terminal-Bench task.tomls with
    // allow_internet = false, but upstream terminal-bench-2.1 declares
    // allow_internet = true for every one of them, and their reference solve.sh
    // scripts `git clone` / `pip install` to succeed — build-cython-ext, for one,
    // is unsolvable offline (its image ships no pyknotid) yet 12/12 published
    // harnesses passed it. Trusting the re-published flag therefore cuts the
    // network on tasks the published run demonstrably had it for. DeepSWE is
    // unaffected: both copies declare network_mode = "no-network".
    const upstreamTomlPath = path.join(upstreamDir, 'task.toml');
    const netToml = fs.existsSync(upstreamTomlPath) ? fs.readFileSync(upstreamTomlPath, 'utf8') : toml;
    const netOff = bool(netToml, 'allow_internet') === false || /network_mode\s*=\s*"no-network"/.test(netToml);
    if (!fs.existsSync(testsDir)) {
        console.warn(`! ${id}: tests dir missing (${testsDir}) — skipped`);
        continue;
    }
    tasks.push({
        id,
        family,
        image,
        workdir: '/app',
        agentTimeoutSec: agentT,
        verifierTimeoutSec: verifierT,
        agentNetworkOff: netOff,
        memoryMb: family === 'deep-swe' ? 8192 : 2048,
        cpus: 2,
        collect: family === 'deep-swe' ? collectCommands(toml) : [],
        instruction: path.join(tdir, 'instruction.md'),
        testsDir,
    });
}
fs.writeFileSync(OUT, JSON.stringify(tasks, null, 1));
const tb = tasks.filter(t => t.family === 'terminal-bench').length;
console.log(`wrote ${OUT}: ${tasks.length} tasks (${tb} terminal-bench + ${tasks.length - tb} deep-swe)`);
