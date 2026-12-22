// What status.alma.now watches, and how each probe decides ok / degraded / down.
//
// Everything here is plain JS with its I/O passed in (fetch, connect), so the
// probes run the same under `node --test` as in the Worker.

export const OK = 0;
export const DEGRADED = 1;
export const DOWN = 2;

const TIMEOUT_MS = 10_000;
const SLOW_MS = 5_000;
// A connect code that no desktop ever registers. The relay hashes it and asks
// each region's Durable Object whether that desktop is there, so a clean
// "offline" answer proves the tunnel routing works end to end, not just the
// Worker in front of it.
const RELAY_PROBE_CODE = 'alma-status-probe-0001';
const FEEDS = ['latest-mac.yml', 'latest.yml', 'latest-linux.yml', 'latest-linux-arm64.yml'];

export const SERVICES = [
    {
        id: 'relay',
        name: { en: 'Remote access relay', zh: '远程访问中继' },
        checks: [
            {
                id: 'healthz',
                run: ctx =>
                    http(ctx, 'https://relay.alma.now/healthz', async res => {
                        const body = await res.json().catch(() => null);
                        if (!res.ok || !body?.ok) return fail(DOWN, `HTTP ${res.status}`);
                        return { state: OK, info: { version: body.version } };
                    }),
            },
            {
                id: 'tunnel',
                run: ctx =>
                    http(ctx, `https://relay.alma.now/c/${RELAY_PROBE_CODE}/`, async res => {
                        await res.body?.cancel();
                        if (res.status === 502 && res.headers.get('x-alma-tunnel-offline')) return { state: OK };
                        return fail(DOWN, `tunnel answered HTTP ${res.status}`);
                    }),
            },
        ],
    },
    {
        id: 'turn',
        name: { en: 'Live view relay (TURN)', zh: '实时画面中转（TURN）' },
        // TURN only carries a live screen when the direct WebRTC path fails;
        // the screen still works without it, so for the page's headline losing
        // it counts as a degradation, while its own row says what it is.
        weight: DEGRADED,
        checks: [{ id: 'stun', run: ctx => stunTCP(ctx, '104.194.93.45', 3478) }],
    },
    {
        id: 'updates',
        name: { en: 'Updates & downloads', zh: '更新与下载' },
        checks: [{ id: 'feeds', run: ctx => feeds(ctx) }],
    },
    {
        id: 'website',
        name: { en: 'Website & docs', zh: '官网与文档' },
        checks: [
            { id: 'home', run: ctx => http(ctx, 'https://alma.now/', htmlOk(DOWN)) },
            { id: 'docs', run: ctx => http(ctx, 'https://alma.now/docs/', htmlOk(DEGRADED)) },
        ],
    },
    {
        id: 'community',
        name: { en: 'Accounts & community', zh: '账号与社区' },
        checks: [
            {
                id: 'home',
                run: ctx =>
                    http(ctx, 'https://community.alma.now/', async res => {
                        const text = await res.text();
                        if (!res.ok) return fail(DOWN, `HTTP ${res.status}`);
                        if (!text.includes('Alma Community')) return fail(DOWN, 'unexpected page');
                        return { state: OK };
                    }),
            },
        ],
    },
];

const fail = (state, note) => ({ state, note });

function htmlOk(severity) {
    return async res => {
        await res.body?.cancel();
        return res.ok ? { state: OK } : fail(severity, `HTTP ${res.status}`);
    };
}

async function http(ctx, url, judge, init = {}) {
    const started = ctx.now();
    let res;
    try {
        res = await ctx.fetch(url, {
            ...init,
            redirect: 'manual',
            headers: { 'user-agent': 'alma-status (+https://status.alma.now)', 'cache-control': 'no-cache' },
            signal: AbortSignal.timeout(TIMEOUT_MS),
        });
    } catch (err) {
        return { state: DOWN, ms: ctx.now() - started, note: errNote(err) };
    }
    let out;
    try {
        out = await judge(res);
    } catch (err) {
        out = fail(DOWN, errNote(err));
    }
    const ms = ctx.now() - started;
    if (out.state === OK && ms > SLOW_MS) out = { ...out, state: DEGRADED, note: 'slow' };
    return { ...out, ms };
}

function errNote(err) {
    if (err?.name === 'TimeoutError' || err?.name === 'AbortError') return 'timed out';
    return String(err?.message || err).slice(0, 120);
}

/** The four update feeds, their versions agreeing, and each feed's first download being there. */
async function feeds(ctx) {
    const started = ctx.now();
    const base = 'https://updates.alma.now/';
    const got = await Promise.all(
        FEEDS.map(name =>
            http(ctx, base + name, async res => {
                if (!res.ok) return fail(DOWN, `${name}: HTTP ${res.status}`);
                const feed = parseFeed(await res.text());
                if (!feed.version || !feed.url) return fail(DOWN, `${name}: unreadable`);
                return { state: OK, info: feed };
            }),
        ),
    );
    const notes = got.filter(r => r.state !== OK).map(r => r.note);
    const read = got.filter(r => r.info);
    const files = await Promise.all(
        read.map(r =>
            http(ctx, new URL(r.info.url, base).href, async res => {
                await res.body?.cancel();
                const size = Number(res.headers.get('content-length'));
                if (!res.ok) return fail(DOWN, `${r.info.url}: HTTP ${res.status}`);
                if (r.info.size && size && size !== r.info.size) return fail(DOWN, `${r.info.url}: size mismatch`);
                return { state: OK };
            }, { method: 'HEAD' }),
        ),
    );
    notes.push(...files.filter(r => r.state !== OK).map(r => r.note));
    const versions = [...new Set(read.map(r => r.info.version))];
    if (versions.length > 1) notes.push(`feeds disagree: ${versions.join(' / ')}`);

    // Feeds on different versions is what a release looks like while its
    // platforms publish one by one; every feed still serves a working
    // download, so it is noted but not a degradation.
    const failures = got.filter(r => r.state !== OK).length + files.filter(r => r.state !== OK).length;
    let state = OK;
    if (read.length === 0) state = DOWN;
    else if (failures > 0) state = DEGRADED;
    const ms = ctx.now() - started;
    return {
        state,
        ms,
        ...(notes.length ? { note: notes.join('; ') } : {}),
        ...(versions.length === 1 ? { info: { version: versions[0] } } : {}),
    };
}

/** The bits of an electron-builder feed the probe needs: version, the first file's url and size. */
export function parseFeed(text) {
    const version = /^version:\s*['"]?([^'"\s]+)/m.exec(text)?.[1];
    const url = /^\s*-\s*url:\s*['"]?([^'"\s]+)/m.exec(text)?.[1] || /^path:\s*['"]?([^'"\s]+)/m.exec(text)?.[1];
    const size = Number(/^\s+size:\s*(\d+)/m.exec(text)?.[1]) || 0;
    return { version, url, size };
}

/** A STUN Binding request over TCP; a coturn that answers it is up. */
async function stunTCP(ctx, hostname, port) {
    const started = ctx.now();
    const txn = crypto.getRandomValues(new Uint8Array(12));
    const req = new Uint8Array(20);
    const view = new DataView(req.buffer);
    view.setUint16(0, 0x0001);
    view.setUint16(2, 0);
    view.setUint32(4, 0x2112a442);
    req.set(txn, 8);

    let socket;
    const timer = new Promise((_, reject) => setTimeout(() => reject(Object.assign(new Error('timed out'), { name: 'TimeoutError' })), TIMEOUT_MS));
    try {
        socket = ctx.connect({ hostname, port });
        const exchange = (async () => {
            const writer = socket.writable.getWriter();
            await writer.write(req);
            writer.releaseLock();
            const reader = socket.readable.getReader();
            let buf = new Uint8Array(0);
            while (buf.length < 20) {
                const { value, done } = await reader.read();
                if (done) throw new Error('closed before answering');
                const next = new Uint8Array(buf.length + value.length);
                next.set(buf);
                next.set(value, buf.length);
                buf = next;
            }
            reader.releaseLock();
            return buf;
        })();
        const buf = await Promise.race([exchange, timer]);
        const res = new DataView(buf.buffer, buf.byteOffset);
        const sameTxn = txn.every((b, i) => buf[8 + i] === b);
        if (res.getUint16(0) !== 0x0101 || res.getUint32(4) !== 0x2112a442 || !sameTxn) {
            return { state: DOWN, ms: ctx.now() - started, note: 'not a STUN answer' };
        }
        return { state: OK, ms: ctx.now() - started };
    } catch (err) {
        return { state: DOWN, ms: ctx.now() - started, note: errNote(err) };
    } finally {
        try {
            socket?.close();
        } catch {}
    }
}

/**
 * Runs one service's checks. A service that is not ok is asked once more
 * after a short pause, so one dropped packet is not an outage.
 */
export async function checkService(svc, ctx) {
    let result = await once(svc, ctx);
    if (result.state !== OK) {
        await ctx.sleep(ctx.retryDelayMs ?? 3000);
        const again = await once(svc, ctx);
        if (again.state <= result.state) result = again;
    }
    return result;
}

async function once(svc, ctx) {
    const checks = await Promise.all(svc.checks.map(async c => ({ id: c.id, ...(await c.run(ctx)) })));
    const state = Math.max(OK, ...checks.map(c => c.state));
    const ms = Math.max(0, ...checks.map(c => c.ms || 0));
    return { svc: svc.id, state, ms, checks };
}

export function checkAll(ctx, services = SERVICES) {
    return Promise.all(services.map(svc => checkService(svc, ctx)));
}
