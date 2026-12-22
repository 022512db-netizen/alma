import test from 'node:test';
import assert from 'node:assert/strict';
import { OK, DEGRADED, DOWN, SERVICES, checkService, parseFeed } from '../src/checks.mjs';

const svc = id => SERVICES.find(s => s.id === id);

const FEED = (version, url = `alma-${version}-mac-arm64.zip`, size = 1234) => `version: ${version}
product: alma-native
files:
  - url: ${url}
    sha512: abc
    size: ${size}
path: ${url}
sha512: abc
releaseDate: '2026-12-22T15:00:00.000Z'
`;

/** A fetch that answers from a table of url → (init) => Response, and remembers what it saw. */
function fakeFetch(routes) {
    const seen = [];
    const f = async (url, init = {}) => {
        seen.push({ url, method: init.method || 'GET' });
        const h = routes[url];
        if (!h) throw new TypeError(`fetch failed: ${url}`);
        return h(init);
    };
    f.seen = seen;
    return f;
}

function ctx(fetch, extra = {}) {
    let t = 0;
    return { fetch, now: () => (t += 10), sleep: async () => {}, retryDelayMs: 0, ...extra };
}

const relayRoutes = {
    'https://relay.alma.now/healthz': () => Response.json({ ok: true, version: '1.9.0' }),
    'https://relay.alma.now/c/alma-status-probe-0001/': () =>
        new Response('{"error":"Desktop is offline"}', { status: 502, headers: { 'x-alma-tunnel-offline': '1' } }),
};

test('parseFeed reads version, first url and size', () => {
    assert.deepEqual(parseFeed(FEED('0.4.2969')), { version: '0.4.2969', url: 'alma-0.4.2969-mac-arm64.zip', size: 1234 });
});

test('relay: healthz and an offline tunnel answer are ok', async () => {
    const r = await checkService(svc('relay'), ctx(fakeFetch(relayRoutes)));
    assert.equal(r.state, OK);
    assert.equal(r.checks.find(c => c.id === 'healthz').info.version, '1.9.0');
});

test('relay: a tunnel that does not route is down', async () => {
    const f = fakeFetch({ ...relayRoutes, 'https://relay.alma.now/c/alma-status-probe-0001/': () => new Response('boom', { status: 500 }) });
    const r = await checkService(svc('relay'), ctx(f));
    assert.equal(r.state, DOWN);
    assert.match(r.checks.find(c => c.id === 'tunnel').note, /500/);
});

test('relay: a failure is retried once, and a good retry wins', async () => {
    let calls = 0;
    const f = fakeFetch({
        ...relayRoutes,
        'https://relay.alma.now/healthz': () => (++calls === 1 ? new Response('', { status: 503 }) : Response.json({ ok: true, version: '1.9.0' })),
    });
    const r = await checkService(svc('relay'), ctx(f));
    assert.equal(calls, 2);
    assert.equal(r.state, OK);
});

test('relay: unreachable is down with a note', async () => {
    const r = await checkService(svc('relay'), ctx(fakeFetch({})));
    assert.equal(r.state, DOWN);
    assert.match(r.checks[0].note, /fetch failed/);
});

function updateRoutes(versions, heads = {}) {
    const names = ['latest-mac.yml', 'latest.yml', 'latest-linux.yml', 'latest-linux-arm64.yml'];
    const routes = {};
    names.forEach((n, i) => {
        const v = versions[i];
        const file = `alma-${v}-${i}.bin`;
        routes[`https://updates.alma.now/${n}`] = () => new Response(FEED(v, file, 1234));
        routes[`https://updates.alma.now/${file}`] = () => heads[i] || new Response(null, { status: 200, headers: { 'content-length': '1234' } });
    });
    return routes;
}

test('updates: four feeds on one version with their files is ok', async () => {
    const f = fakeFetch(updateRoutes(['1', '1', '1', '1']));
    const r = await checkService(svc('updates'), ctx(f));
    assert.equal(r.state, OK, JSON.stringify(r));
    assert.equal(r.checks[0].info.version, '1');
    assert.equal(f.seen.filter(s => s.method === 'HEAD').length, 4);
});

test('updates: feeds on different versions (a release publishing) stay ok, with a note', async () => {
    const r = await checkService(svc('updates'), ctx(fakeFetch(updateRoutes(['2', '1', '1', '1']))));
    assert.equal(r.state, OK);
    assert.match(r.checks[0].note, /disagree/);
});

test('updates: a missing download is degraded', async () => {
    const r = await checkService(svc('updates'), ctx(fakeFetch(updateRoutes(['1', '1', '1', '1'], { 0: new Response(null, { status: 404 }) }))));
    assert.equal(r.state, DEGRADED);
    assert.match(r.checks[0].note, /404/);
});

test('updates: no feed at all is down', async () => {
    const r = await checkService(svc('updates'), ctx(fakeFetch({})));
    assert.equal(r.state, DOWN);
});

test('website: docs failing only degrades', async () => {
    const f = fakeFetch({
        'https://alma.now/': () => new Response('<html>'),
        'https://alma.now/docs/': () => new Response('', { status: 404 }),
    });
    const r = await checkService(svc('website'), ctx(f));
    assert.equal(r.state, DEGRADED);
});

test('community: a page that is not Alma Community is down', async () => {
    const f = fakeFetch({ 'https://community.alma.now/': () => new Response('<title>Parked domain</title>') });
    const r = await checkService(svc('community'), ctx(f));
    assert.equal(r.state, DOWN);
});

test('a slow answer is degraded', async () => {
    let t = 0;
    const slow = { fetch: fakeFetch({ 'https://community.alma.now/': () => new Response('<title>Alma Community</title>') }), now: () => (t += 6000), sleep: async () => {}, retryDelayMs: 0 };
    const r = await checkService(svc('community'), slow);
    assert.equal(r.state, DEGRADED);
    assert.equal(r.checks[0].note, 'slow');
});

/** A socket like cloudflare:sockets' that answers with `reply(request)`. */
function fakeSocket(reply) {
    let answer;
    const ready = new Promise(r => (answer = r));
    return {
        writable: new WritableStream({ write: chunk => answer(reply(chunk)) }),
        readable: new ReadableStream({
            async pull(c) {
                const bytes = await ready;
                if (bytes) c.enqueue(bytes);
                c.close();
            },
        }),
        close() {},
    };
}

test('turn: a STUN success answer with our transaction id is ok', async () => {
    const connect = () =>
        fakeSocket(req => {
            const res = new Uint8Array(32);
            const v = new DataView(res.buffer);
            v.setUint16(0, 0x0101);
            v.setUint16(2, 12);
            v.setUint32(4, 0x2112a442);
            res.set(req.slice(8, 20), 8);
            return res;
        });
    const r = await checkService(svc('turn'), ctx(fakeFetch({}), { connect }));
    assert.equal(r.state, OK, JSON.stringify(r));
});

test('turn: a closed connection is down', async () => {
    const connect = () => fakeSocket(() => null);
    const r = await checkService(svc('turn'), ctx(fakeFetch({}), { connect }));
    assert.equal(r.state, DOWN);
    assert.match(r.checks[0].note, /closed/);
});

test('turn: a wrong transaction id is not an answer', async () => {
    const connect = () =>
        fakeSocket(() => {
            const res = new Uint8Array(20);
            new DataView(res.buffer).setUint16(0, 0x0101);
            new DataView(res.buffer).setUint32(4, 0x2112a442);
            return res;
        });
    const r = await checkService(svc('turn'), ctx(fakeFetch({}), { connect }));
    assert.equal(r.state, DOWN);
});
