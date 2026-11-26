// Times the herdr → Alma switch of the browser renderer (the web UI and the
// client-only window, connected.html, run the same App) on a long thread.
//
// Starts a headless alma-server (bin/server.mjs) on a throwaway data dir,
// serving web/dist, seeds one thread of ~405 messages (~3.9 MB: markdown,
// code blocks, reasoning, tool parts), then in Chromium goes /agents →
// /chat/<id> several times and reports, per switch: time to the last
// message on screen, the thread GETs made, and the top self-time functions.
//
//   pnpm build:server && pnpm exec vite build --config web/vite.config.ts --minify false
//   node scripts/perf-thread-entry.mjs [--cpu 4] [--runs 4] [--messages 405]
//
// --tunnel runs the client-only window instead: connected.html (built with
// `pnpm exec vite build --config vite.connected.config.ts --minify false`)
// talking to the server through the encrypted LAN-direct tunnel, as a PC set
// to "client only" does. Add --link 100 --rtt 3 to put a 100 Mbit/s, 3 ms
// link between them.
// Needs `playwright` resolvable (NODE_PATH).
import { spawn } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { createRequire } from 'node:module';

const require = createRequire(import.meta.url);
// Prefer the Playwright on NODE_PATH (the one whose browsers are installed)
// over a repo-local copy.
const playwrightFrom = (process.env.NODE_PATH || '').split(path.delimiter).find(dir => dir && fs.existsSync(path.join(dir, 'playwright')));
const { chromium } = require(playwrightFrom ? path.join(playwrightFrom, 'playwright') : 'playwright');

const arg = (name, dflt) => {
    const i = process.argv.indexOf(`--${name}`);
    return i > 0 ? process.argv[i + 1] : dflt;
};
const CPU = Number(arg('cpu', '1'));
const TUNNEL = process.argv.includes('--tunnel');
const TRACE = process.argv.includes('--trace');
// --link <Mbit/s> [--rtt <ms>]: the tunnel crosses a paced link, like the LAN
// between a client-only PC and its host, instead of loopback.
const LINK_MBPS = Number(arg('link', '0'));
const RTT_MS = Number(arg('rtt', '3'));
const RUNS = Number(arg('runs', '4'));
const N = Number(arg('messages', '405'));
const PORT = Number(arg('port', String(24000 + Math.floor(Math.random() * 900))));
const root = path.resolve(path.dirname(new URL(import.meta.url).pathname), '..');
const sandbox = fs.mkdtempSync(path.join(os.tmpdir(), 'alma-perf-entry-'));
const base = `http://127.0.0.1:${PORT}`;

const server = spawn(process.execPath, [path.join(root, 'bin/server.mjs')], {
    env: {
        ...process.env,
        NODE_ENV: 'development',
        ALMA_PORT: String(PORT),
        ALMA_DATA_DIR: path.join(sandbox, 'data'),
        ALMA_WEB_DIR: path.join(root, 'web/dist'),
        HOME: path.join(sandbox, 'home'),
    },
    stdio: ['ignore', 'pipe', 'pipe'],
});
fs.mkdirSync(path.join(sandbox, 'home'), { recursive: true });
let serverLog = '';
server.stdout.on('data', d => (serverLog += d));
server.stderr.on('data', d => (serverLog += d));
const stop = () => {
    try {
        server.kill('SIGKILL');
    } catch {}
};
process.on('exit', stop);

async function waitServer() {
    for (let i = 0; i < 300; i++) {
        try {
            const r = await fetch(`${base}/api/health`);
            if (r.ok) return;
        } catch {}
        await new Promise(r => setTimeout(r, 200));
    }
    console.log(serverLog.slice(-4000));
    throw new Error('server did not start');
}

const api = async (method, p, body) => {
    const r = await fetch(base + p, { method, headers: { 'content-type': 'application/json' }, body: body ? JSON.stringify(body) : undefined });
    if (!r.ok) throw new Error(`${method} ${p}: ${r.status} ${await r.text()}`);
    return r.json();
};

const lorem = (n, seed) => {
    const words = 'the server keeps every thread in sqlite and the renderer reconciles snapshots through the ledger so a message never vanishes while it streams'.split(' ');
    let s = '';
    for (let i = 0; s.length < n; i++) s += words[(i * 7 + seed) % words.length] + (i % 13 === 12 ? '. ' : ' ');
    return s;
};
const code = (lines, seed) =>
    Array.from({ length: lines }, (_, i) => `    const value${i} = await fetchThing${(i + seed) % 9}(ctx, { id: "${seed}-${i}", retries: ${i % 4} }); // step ${i}`).join('\n');

function assistantParts(i) {
    return [
        { type: 'reasoning', text: lorem(900, i), state: 'done' },
        {
            type: 'tool-Bash',
            toolCallId: `call-b-${i}`,
            state: 'output-available',
            input: { command: `rg -n "fetchThing" src | head -80 # ${i}`, description: 'Search' },
            output: { stdout: code(40, i), stderr: '', exitCode: 0 },
        },
        {
            type: 'tool-Read',
            toolCallId: `call-r-${i}`,
            state: 'output-available',
            input: { file_path: `/repo/src/module${i}.ts` },
            output: code(70, i + 1),
        },
        {
            type: 'tool-Edit',
            toolCallId: `call-e-${i}`,
            state: 'output-available',
            input: { file_path: `/repo/src/module${i}.ts`, old_string: code(12, i + 2), new_string: code(14, i + 3) },
            output: 'The file was edited.',
        },
        {
            type: 'text',
            text:
                `## Step ${i}\n\n${lorem(600, i)}\n\n- **first** point about \`fetchThing\`\n- second point with a [link](https://example.com/${i})\n- third point\n\n` +
                '```ts\n' +
                code(30, i + 4) +
                '\n```\n\n' +
                `| a | b | c |\n|---|---|---|\n| ${i} | two | three |\n| four | five | six |\n\n${lorem(400, i + 5)} MARKER-${i}`,
        },
    ];
}

async function seed() {
    const t = await api('POST', '/api/threads', { title: 'Perf: long thread' });
    for (let i = 0; i < N; i++) {
        const user = i % 2 === 0;
        const parts = user ? [{ type: 'text', text: `${lorem(220, i)} MARKER-${i}` }] : assistantParts(i);
        await api('POST', `/api/threads/${t.id}/inject-test-message`, { role: user ? 'user' : 'assistant', parts });
    }
    const r = await fetch(`${base}/api/threads/${t.id}`);
    const body = await r.text();
    const parsed = JSON.parse(body);
    console.log(`seeded thread ${t.id}: ${parsed.messages.length} messages, ${(body.length / 1e6).toFixed(2)} MB, etag=${r.headers.get('etag')}`);
    return t.id;
}

function topSelf(profile, k = 18) {
    const byId = new Map(profile.nodes.map(n => [n.id, n]));
    const self = new Map();
    const dt = profile.timeDeltas;
    for (let i = 0; i < profile.samples.length; i++) {
        const n = byId.get(profile.samples[i]);
        const cf = n.callFrame;
        const file = (cf.url || '').split('/').pop();
        const key = `${cf.functionName || '(anon)'} ${file}:${cf.lineNumber + 1}`;
        self.set(key, (self.get(key) || 0) + (dt[i] || 0) / 1000);
    }
    return [...self.entries()].sort((a, b) => b[1] - a[1]).slice(0, k);
}

// A TCP relay that holds each direction to LINK_MBPS (0 = unlimited) and adds
// RTT_MS/2 per way. It counts the bytes sent host → client.
let downBytes = 0;
async function pacedLink(targetPort) {
    const net = await import('node:net');
    const bytesPerMs = LINK_MBPS > 0 ? (LINK_MBPS * 1e6) / 8 / 1000 : Infinity;
    // One ordered queue per direction (separate timers could fire out of order).
    const pace = (from, to) => {
        let free = 0;
        let timer = null;
        let ended = false;
        const queue = [];
        const pump = () => {
            timer = null;
            const now = performance.now();
            while (queue.length && queue[0].at <= now) if (to.writable) to.write(queue.shift().chunk);
            else queue.shift();
            if (queue.length) timer = setTimeout(pump, Math.max(0, queue[0].at - now));
            else if (ended) to.end();
        };
        from.on('data', chunk => {
            const now = performance.now();
            free = Math.max(now, free) + chunk.length / bytesPerMs;
            queue.push({ chunk, at: free + RTT_MS / 2 });
            if (!timer) timer = setTimeout(pump, Math.max(0, queue[0].at - now));
        });
        from.on('end', () => {
            ended = true;
            if (!timer && !queue.length) to.end();
        });
    };
    const relay = net.createServer(client => {
        const upstream = net.connect(targetPort, '127.0.0.1');
        pace(client, upstream);
        pace(upstream, client);
        upstream.on('data', chunk => (downBytes += chunk.length));
        client.on('error', () => upstream.destroy());
        upstream.on('error', () => client.destroy());
    });
    await new Promise(resolve => relay.listen(0, '127.0.0.1', resolve));
    return relay.address().port;
}

// The host's LAN-direct listener (the same class the server runs once
// pairing is on) in front of the server, plus a static server for
// connected.html — the native app serves it from alma-handoff://.
async function startTunnel() {
    // Bundled like bin/server.mjs: electron and sentry swapped for the headless shims.
    const { build } = require('esbuild');
    const outfile = path.join(root, 'node_modules/.cache/perf-lan-direct.mjs');
    await build({
        entryPoints: [path.join(root, 'electron/lan-direct-server.ts')],
        bundle: true,
        platform: 'node',
        format: 'esm',
        packages: 'external',
        outfile,
        logLevel: 'error',
        alias: {
            electron: path.join(root, 'electron/headless/electron-shim.ts'),
            '@sentry/electron/main': path.join(root, 'electron/headless/sentry-shim.ts'),
        },
        banner: { js: "import { createRequire as __cr } from 'module'; const require = __cr(import.meta.url);" },
    });
    const { LanDirectServer } = await import(outfile);
    const code = 'P'.repeat(43);
    const lan = new LanDirectServer({ code, localPort: PORT });
    await lan.start();
    const dir = path.join(root, 'out/connected');
    const types = { '.html': 'text/html', '.js': 'text/javascript', '.css': 'text/css', '.wasm': 'application/wasm', '.json': 'application/json', '.svg': 'image/svg+xml', '.png': 'image/png', '.woff2': 'font/woff2', '.woff': 'font/woff', '.ttf': 'font/ttf' };
    const http = await import('node:http');
    const files = http.createServer((req, res) => {
        const file = path.join(dir, decodeURIComponent((req.url || '/').split('?')[0]));
        if (!file.startsWith(dir) || !fs.existsSync(file) || fs.statSync(file).isDirectory()) {
            res.writeHead(404);
            return res.end();
        }
        res.writeHead(200, { 'content-type': types[path.extname(file)] || 'application/octet-stream' });
        fs.createReadStream(file).pipe(res);
    });
    await new Promise(resolve => files.listen(0, '127.0.0.1', resolve));
    const filesPort = files.address().port;
    const tunnelPort = await pacedLink(lan.port);
    const hash = new URLSearchParams({ u: 'http://127.0.0.1:1', k: code, e2e: '1', d: `ws://127.0.0.1:${tunnelPort}/__alma_e2e__` });
    console.log(`tunnel: LAN direct on ${lan.port}${LINK_MBPS > 0 ? ` behind a ${LINK_MBPS} Mbit/s ${RTT_MS} ms link on ${tunnelPort}` : ''}, connected.html on ${filesPort}`);
    return { pageURL: `http://127.0.0.1:${filesPort}/connected.html#connect?${hash}` };
}

// Main-thread time by kind, from a devtools.timeline trace: busy = top-level
// tasks; style/layout/paint/gc/parse from their own events, script = the rest.
function mainThreadBreakdown(trace) {
    const events = trace.traceEvents || trace;
    const main = events.find(e => e.name === 'thread_name' && e.args?.name === 'CrRendererMain');
    if (!main) return null;
    const own = events.filter(e => e.pid === main.pid && e.tid === main.tid && e.ph === 'X' && typeof e.dur === 'number');
    const sum = names => Math.round(own.filter(e => names.includes(e.name)).reduce((n, e) => n + e.dur, 0) / 1000);
    const out = {
        busy: sum(['RunTask', 'ThreadControllerImpl::RunTask']),
        style: sum(['UpdateLayoutTree', 'RecalculateStyles']),
        layout: sum(['Layout']),
        paint: sum(['Paint', 'PrePaint', 'Layerize', 'UpdateLayer', 'CompositeLayers', 'Commit']),
        gc: sum(['MinorGC', 'MajorGC', 'V8.GC_SCAVENGER', 'V8.GC_MARK_COMPACTOR']),
        jsonParse: sum(['v8.parseOnBackground', 'JSON.parse']),
    };
    out.script = out.busy - out.style - out.layout - out.paint - out.gc;
    return out;
}

// The thread's ETag now, and whether the server answers 304 to it — a body
// that changes on every visit can never be revalidated.
let lastEtag = null;
async function etagProbe(id) {
    const head = await fetch(`http://127.0.0.1:${PORT}/api/threads/${id}`, lastEtag ? { headers: { 'If-None-Match': lastEtag, 'Cache-Control': 'max-age=0' } } : {});
    await head.arrayBuffer();
    const etag = head.headers.get('etag');
    console.log(`  etag probe: ${head.status} ${etag}${lastEtag && etag !== lastEtag ? ` (was ${lastEtag})` : ''}`);
    if (process.env.PROBE_HEADERS && lastEtag) {
        const http = await import('node:http');
        const status = await new Promise((resolve, reject) =>
            http.get({ port: PORT, host: '127.0.0.1', path: `/api/threads/${id}`, headers: { 'If-None-Match': lastEtag } }, r => (r.resume(), resolve(r.statusCode))).on('error', reject)
        );
        console.log(`  same ETag over node:http (no fetch-added headers): ${status}`);
        const bare = await fetch(`http://127.0.0.1:${PORT}/api/threads/${id}`, { headers: { 'If-None-Match': lastEtag } });
        await bare.arrayBuffer();
        console.log(`  same ETag over fetch without Cache-Control: ${bare.status}`);
    }
    lastEtag = etag ?? lastEtag;
}

async function main() {
    await waitServer();
    const id = await seed();
    await etagProbe(id);
    await etagProbe(id);
    // A returning user: no welcome cinematic or permissions screen.
    await api('PUT', '/api/settings', { onboarding: { dismissed: true, permissionsDismissed: true } }).catch(e => console.log(`settings: ${e.message}`));
    const browser = await chromium.launch();
    const page = await browser.newPage({ viewport: { width: 1400, height: 900 } });
    await page.addInitScript(() => {
        localStorage.setItem('alma.hasLaunchedBefore', 'true');
        // When each whole-thread body was read and parsed (response.json()).
        const json = Response.prototype.json;
        Response.prototype.json = async function () {
            const start = performance.now();
            const value = await json.call(this);
            if (value && Array.isArray(value.messages) && value.messages.length > 100) (window.__bodies ||= []).push([start, performance.now()]);
            return value;
        };
        // The same for a body read as text and parsed by hand.
        const parse = JSON.parse;
        JSON.parse = function (text, reviver) {
            const start = performance.now();
            const value = parse.call(this, text, reviver);
            if (value && Array.isArray(value.messages) && value.messages.length > 100) (window.__bodies ||= []).push([start, performance.now()]);
            return value;
        };
    });
    const cdp = await page.context().newCDPSession(page);
    if (CPU > 1) await cdp.send('Emulation.setCPUThrottlingRate', { rate: CPU });
    if (TUNNEL) {
        const { pageURL } = await startTunnel();
        page.on('pageerror', e => console.log(`pageerror: ${e.message}`));
        page.on('console', m => {
            if (m.type() === 'error' || m.type() === 'warning') console.log(`  console.${m.type()}: ${m.text().slice(0, 300)}`);
        });
        await page.goto(pageURL);
        await page.waitForFunction(() => location.hash.startsWith('#/') && document.querySelector('#root')?.childElementCount, null, { timeout: 30000 });
        await page.evaluate(() => {
            location.hash = '#/agents';
        });
    } else {
        await page.goto(`${base}/#/agents`);
    }
    await page.waitForTimeout(4000);
    const last = N - 1;
    const results = [];
    for (let run = 0; run < RUNS; run++) {
        await page.evaluate(() => {
            location.hash = '#/agents';
        });
        await page.waitForTimeout(2500);
        await page.evaluate(() => performance.clearResourceTimings());
        const logMark = serverLog.length;
        const bytesMark = downBytes;
        if (TRACE) await browser.startTracing(page, { categories: ['devtools.timeline', 'disabled-by-default-devtools.timeline', 'v8'] });
        await cdp.send('Profiler.enable');
        await cdp.send('Profiler.setSamplingInterval', { interval: 200 });
        await cdp.send('Profiler.start');
        const t0 = Date.now();
        await page.evaluate(
            ([tid, last]) => {
                window.__lt = [];
                window.__bodies = [];
                window.__ltObserver?.disconnect();
                window.__ltObserver = new PerformanceObserver(l => window.__lt.push(...l.getEntries().map(e => e.duration)));
                window.__ltObserver.observe({ type: 'longtask' });
                window.__t0 = performance.now();
                window.__shownAt = null;
                // Frame-accurate: the first frame the last message is visible
                // (Playwright's own polling backs off to 500 ms steps).
                const find = () => document.evaluate(`//*[contains(text(), "MARKER-${last}")]`, document.body, null, XPathResult.FIRST_ORDERED_NODE_TYPE, null).singleNodeValue;
                const tick = () => {
                    const el = find();
                    if (el && el.checkVisibility({ opacityProperty: true, visibilityProperty: true })) window.__shownAt = performance.now() - window.__t0;
                    else requestAnimationFrame(tick);
                };
                requestAnimationFrame(tick);
                location.hash = `#/chat/${tid}`;
            },
            [id, last]
        );
        try {
            await page.getByText(`MARKER-${last}`, { exact: false }).filter({ visible: true }).first().waitFor({ state: 'visible', timeout: 60000 });
        } catch (error) {
            const shot = path.join(os.tmpdir(), 'perf-thread-entry-fail.png');
            await page.screenshot({ path: shot });
            console.log(`screenshot: ${shot}; url: ${page.url()}`);
            throw error;
        }
        await page.waitForFunction(() => window.__shownAt !== null, null, { timeout: 60000 });
        const shown = Math.round(await page.evaluate(() => window.__shownAt));
        console.log(`  (playwright saw it after ${Date.now() - t0} ms)`);
        let breakdown = null;
        if (TRACE) breakdown = mainThreadBreakdown(JSON.parse((await browser.stopTracing()).toString()));
        await page.waitForTimeout(1500);
        const { profile } = await cdp.send('Profiler.stop');
        const net = await page.evaluate(
            tid =>
                performance
                    .getEntriesByType('resource')
                    .filter(e => e.name.includes(`/api/threads/${tid}`) && !e.name.includes('/context-usage'))
                    .map(e => ({ url: e.name.replace(location.origin, ''), ms: Math.round(e.duration), bytes: e.encodedBodySize })),
            id
        );
        const lt = await page.evaluate(() => window.__lt.map(Math.round));
        const phases = await page.evaluate(() => ({
            bodies: window.__bodies.map(([a, b]) => `${Math.round(a - window.__t0)}→${Math.round(b - window.__t0)}`),
        }));
        const served = (serverLog.slice(logMark).match(/\[getThread\] id=\S+ .*?totalTime=\d+ms messageCount=\d+/g) || []).map(l => l.replace(/^.*?(totalTime=\d+ms messageCount=\d+)/, '$1'));
        results.push({ run, shown, net, longTasks: lt });
        console.log(`\nrun ${run}: last message on screen after ${shown} ms (cpu x${CPU})`);
        console.log(`  thread requests: ${JSON.stringify(net)}`);
        console.log(`  thread GETs served: ${served.length} ${JSON.stringify(served)}`);
        if (TUNNEL) console.log(`  tunnel bytes host→client: ${downBytes - bytesMark}`);
        await etagProbe(id);
        console.log(`  bodies read (ms after switch): ${JSON.stringify(phases.bodies)}`);
        console.log(`  long tasks (ms): ${JSON.stringify(lt)}  sum=${lt.reduce((a, b) => a + b, 0)}`);
        if (breakdown) console.log(`  main thread until shown (ms): ${JSON.stringify(breakdown)}`);
        console.log('  top self time (ms):');
        for (const [k, v] of topSelf(profile)) console.log(`    ${v.toFixed(1).padStart(8)}  ${k}`);
    }
    await browser.close();
    stop();
    const s = results.map(r => r.shown);
    console.log(`\nSUMMARY shown ms: ${JSON.stringify(s)}`);
    process.exit(0);
}

main().catch(e => {
    console.error(e);
    stop();
    process.exit(1);
});
