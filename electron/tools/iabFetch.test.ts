import { describe, expect, it, vi } from 'vitest';

// `alma iab fetch` in the headless server (alma-releases#710): the native
// app's hidden web views ("scrape"), else plain HTTP. networkFetch is the only
// way out of the process.
const fetchMock = vi.hoisted(() => vi.fn());
vi.mock('../network', async importOriginal => ({
    ...(await importOriginal<typeof import('../network')>()),
    networkFetch: fetchMock,
}));
vi.mock('../toolCookieJar', () => ({ toolCookieJar: { headerFor: () => 'sid=jar' } }));

import type { NativeIabHost } from './nativeIabBrowser';
import type { IabNativeTarget } from '../iab-native-host';
import {
    boundEnvOf,
    fetchUrlOverHttp,
    fetchUrlsHeadless,
    IAB_FETCH_READY_JS,
    iabFetchExtractJs,
    iabFetchHostRequest,
    resultFromHost,
    visibleText,
} from './iabFetch';
import { TOOL_BROWSER_USER_AGENT } from '../network';

const response = (body: string | Uint8Array, url: string, contentType = 'text/html; charset=utf-8', status = 200) => {
    const res = new Response(body as BodyInit, { status, headers: contentType ? { 'content-type': contentType } : {} });
    Object.defineProperty(res, 'url', { value: url });
    return res;
};

const fakeHost = (
    reply: (op: string, body: any) => { status: number; body: unknown } | Promise<{ status: number; body: unknown }>,
    targets: IabNativeTarget[] = [],
    connected = true
) => {
    const calls: Array<{ op: string; body: any }> = [];
    const host: NativeIabHost = {
        isConnected: () => connected,
        listTargets: () => targets,
        request: async (op, body) => {
            calls.push({ op, body });
            return reply(op, body);
        },
    };
    return { host, calls };
};

const scraped = (value: Record<string, unknown>, url = String(value.url ?? '')) => ({ status: 200, body: { success: true, value, url } });

describe('the request the native app runs', () => {
    it('loads in a hidden view, waits for the page, reads title, final URL and text', () => {
        const req = iabFetchHostRequest('https://example.com/', {});
        expect(req).toEqual({ url: 'https://example.com/', ready: IAB_FETCH_READY_JS, extract: expect.any(String), timeoutMs: 30_000 });
        expect(req.extract).toContain('location.href');
        expect(req.extract).toContain('document.title');
        expect(req.extract).toContain('innerText.slice(0, 40000)');
        expect(req.extract).not.toContain('outerHTML');
        expect(req.extract).not.toContain('setTimeout');
    });

    it('carries html, waitMs, env and a timeout the app takes', () => {
        const req = iabFetchHostRequest('http://a.test/', { html: true, waitMs: 1500, timeoutMs: 120_000 }, 'Work');
        expect(req.env).toBe('Work');
        expect(req.timeoutMs).toBe(45_000);
        expect(req.extract).toContain('outerHTML.slice(0, 200000)');
        expect(req.extract).toContain('setTimeout(r, 1500)');
        expect(iabFetchHostRequest('http://a.test/', { timeoutMs: 5000 }).timeoutMs).toBe(5000);
        expect(iabFetchHostRequest('http://a.test/', { timeoutMs: -1 }).timeoutMs).toBe(30_000);
    });

    it('is a script that parses and reads a page', async () => {
        // The host evaluates `(async () => { return (extract); })()`.
        const doc = { title: 'T', body: { innerText: 'x'.repeat(50_000) }, documentElement: { outerHTML: '<html></html>' } };
        const run = new Function('location', 'document', `return (async () => { return (${iabFetchExtractJs({ html: true })}); })()`);
        const v = await run({ href: 'https://e.test/final' }, doc);
        expect(v).toEqual({ url: 'https://e.test/final', title: 'T', text: 'x'.repeat(40_000), html: '<html></html>' });
    });
});

describe('the app’s answer', () => {
    it('maps a page to the Electron fetch shape', () => {
        expect(resultFromHost('https://a.test', scraped({ url: 'https://a.test/b', title: 'A', text: 'hello', html: '<p>' }))).toEqual({
            url: 'https://a.test',
            finalUrl: 'https://a.test/b',
            title: 'A',
            text: 'hello',
        });
        expect(resultFromHost('https://a.test', scraped({ url: 'https://a.test/b', title: 'A', text: 'hello', html: '<p>' }), { html: true })?.html).toBe(
            '<p>'
        );
    });

    it('reports a page that failed or timed out as that URL’s error', () => {
        expect(resultFromHost('https://a.test', { status: 200, body: { success: false, error: 'The page failed to load: not found' } })).toEqual({
            url: 'https://a.test',
            error: 'The page failed to load: not found',
        });
        expect(resultFromHost('https://a.test', { status: 504, body: { error: 'The page did not load in time.' } })).toEqual({
            url: 'https://a.test',
            error: 'The page did not load in time.',
        });
    });

    it('gives way to HTTP when the app cannot fetch at all', () => {
        expect(resultFromHost('https://a.test', { status: 200, body: { success: false, error: 'No web view is available.' } })).toBeNull();
        expect(resultFromHost('https://a.test', { status: 503, body: { error: 'No in-app browser is connected.' } })).toBeNull();
        expect(resultFromHost('http://a.test', { status: 400, body: { error: 'scrape needs an https url, ready and extract' } })).toBeNull();
        expect(resultFromHost('https://a.test', { status: 501, body: { error: 'No in-app browser op scrape' } })).toBeNull();
    });
});

describe('fetchUrlsHeadless', () => {
    it('fetches each URL in the app, in order, never more than three at once', async () => {
        let live = 0;
        let peak = 0;
        const { host, calls } = fakeHost(async (_op, body) => {
            live++;
            peak = Math.max(peak, live);
            await new Promise(r => setTimeout(r, body.url.endsWith('/0') ? 30 : 5));
            live--;
            return scraped({ url: body.url, title: `T ${body.url}`, text: 'x' });
        });
        const urls = Array.from({ length: 7 }, (_, i) => `https://e.test/${i}`);
        const out = await fetchUrlsHeadless(urls, {}, { host, http: () => Promise.reject(new Error('no http')) });
        expect(out.map(r => r.url)).toEqual(urls);
        expect(out.map(r => r.title)).toEqual(urls.map(u => `T ${u}`));
        expect(calls.every(c => c.op === 'scrape')).toBe(true);
        expect(peak).toBe(3);
    });

    it('uses the environment the agent’s tab is in when none is named', async () => {
        const targets: IabNativeTarget[] = [
            { workspaceId: 'w1', url: 'https://x', title: '', env: 'work' } as IabNativeTarget,
            { workspaceId: 'w2', url: 'https://y', title: '', env: '' } as IabNativeTarget,
        ];
        const { host, calls } = fakeHost((_op, body) => scraped({ url: body.url, title: '', text: '' }), targets);
        await fetchUrlsHeadless(['https://e.test/'], { workspaceId: 'w1' }, { host });
        await fetchUrlsHeadless(['https://e.test/'], { workspaceId: 'w2' }, { host });
        await fetchUrlsHeadless(['https://e.test/'], { workspaceId: 'w1', env: 'Personal' }, { host });
        expect(calls.map(c => c.body.env)).toEqual(['work', undefined, 'Personal']);
        expect(boundEnvOf(fakeHost(() => scraped({}), [targets[0]]).host)).toBe('work');
        expect(boundEnvOf(fakeHost(() => scraped({}), targets).host)).toBeUndefined();
    });

    it('falls back to HTTP with no app, or an app that cannot', async () => {
        const http = vi.fn(async (url: string) => ({ url, finalUrl: url, title: 'over http', text: 't' }));
        const none = fakeHost(
            () => {
                throw new Error('not connected');
            },
            [],
            false
        );
        expect(await fetchUrlsHeadless(['https://e.test/'], {}, { host: none.host, http })).toEqual([
            { url: 'https://e.test/', finalUrl: 'https://e.test/', title: 'over http', text: 't' },
        ]);
        expect(none.calls).toHaveLength(0);

        const noView = fakeHost(() => ({ status: 200, body: { success: false, error: 'No web view is available.' } }));
        expect((await fetchUrlsHeadless(['https://e.test/'], {}, { host: noView.host, http }))[0].title).toBe('over http');
        expect(noView.calls).toHaveLength(1);

        // A page that failed in the app is that page's answer, not a reason to ask again.
        const failed = fakeHost(() => ({ status: 200, body: { success: false, error: 'The page failed to load: refused' } }));
        http.mockClear();
        expect(await fetchUrlsHeadless(['https://e.test/'], {}, { host: failed.host, http })).toEqual([
            { url: 'https://e.test/', error: 'The page failed to load: refused' },
        ]);
        expect(http).not.toHaveBeenCalled();
    });

    it('answers a bad URL as that URL’s error and fetches the rest', async () => {
        const { host, calls } = fakeHost((_op, body) => scraped({ url: body.url, title: 'ok', text: '' }));
        const out = await fetchUrlsHeadless(['not a url', 'file:///etc/passwd', 'https://e.test/'], {}, { host });
        expect(out[0]).toEqual({ url: 'not a url', error: 'Invalid URL: not a url' });
        expect(out[1].error).toMatch(/Only http and https/);
        expect(out[2].title).toBe('ok');
        expect(calls).toHaveLength(1);
    });
});

describe('fetchUrlOverHttp', () => {
    it('reads the title and the visible text, with the tool UA and the default sign-ins', async () => {
        fetchMock.mockReset();
        fetchMock.mockResolvedValueOnce(
            response(
                `<!doctype html><html><head><title> Example Domain </title><style>p{color:red}</style><script>var x = 1</script></head>
<body><div><h1>Example   Domain</h1><p>This domain is for use in <a href="/x">documentation</a> examples.</p>
<p hidden>secret</p><div style="display: none">gone</div><noscript>enable js</noscript>
<ul><li>one</li><li>two</li></ul><table><tr><td>a</td><td>b</td></tr></table><pre>  keep
   this</pre>line<br>break</div></body></html>`,
                'https://example.com/final'
            )
        );
        const r = await fetchUrlOverHttp('https://example.com/', { html: true });
        expect(r.finalUrl).toBe('https://example.com/final');
        expect(r.title).toBe('Example Domain');
        expect(r.text).toBe('Example Domain\n\nThis domain is for use in documentation examples.\n\none\ntwo\na\tb\n  keep\n   this\nline\nbreak');
        expect(r.html).toContain('<title> Example Domain </title>');
        const [url, init] = fetchMock.mock.calls[0];
        expect(url).toBe('https://example.com/');
        expect(init.headers['User-Agent']).toBe(TOOL_BROWSER_USER_AGENT);
        expect(init.headers.Cookie).toBe('sid=jar');
        expect(init.signal).toBeInstanceOf(AbortSignal);
    });

    it('sends no default sign-ins for another environment', async () => {
        fetchMock.mockReset();
        fetchMock.mockResolvedValueOnce(response('<p>x</p>', 'https://e.test/'));
        await fetchUrlOverHttp('https://e.test/', { env: 'Work' });
        expect(fetchMock.mock.calls[0][1].headers.Cookie).toBeUndefined();
    });

    it('decodes the charset the page declares', async () => {
        fetchMock.mockReset();
        const gbk = new Uint8Array([
            0x3c, 0x6d, 0x65, 0x74, 0x61, 0x20, 0x63, 0x68, 0x61, 0x72, 0x73, 0x65, 0x74, 0x3d, 0x67, 0x62, 0x6b, 0x3e, 0x3c, 0x70, 0x3e, 0xc4, 0xe3, 0xba,
            0xc3, 0x3c, 0x2f, 0x70, 0x3e,
        ]);
        fetchMock.mockResolvedValueOnce(response(gbk, 'https://e.test/', 'text/html'));
        expect((await fetchUrlOverHttp('https://e.test/')).text).toBe('你好');
    });

    it('returns text and JSON as they are, refuses binaries', async () => {
        fetchMock.mockReset();
        fetchMock.mockResolvedValueOnce(response('{"a":1}', 'https://e.test/a.json', 'application/json'));
        expect(await fetchUrlOverHttp('https://e.test/a.json')).toEqual({
            url: 'https://e.test/a.json',
            finalUrl: 'https://e.test/a.json',
            title: '',
            text: '{"a":1}',
        });
        fetchMock.mockResolvedValueOnce(response(new Uint8Array([1, 2, 3]), 'https://e.test/a.png', 'image/png'));
        expect(await fetchUrlOverHttp('https://e.test/a.png')).toEqual({ url: 'https://e.test/a.png', error: 'Not a page with text (image/png).' });
    });

    it('keeps an error page’s text, and says why a request failed', async () => {
        fetchMock.mockReset();
        fetchMock.mockResolvedValueOnce(response('<title>Not Found</title><h1>404</h1>', 'https://e.test/x', 'text/html', 404));
        expect(await fetchUrlOverHttp('https://e.test/x')).toMatchObject({ title: 'Not Found', text: '404' });
        fetchMock.mockRejectedValueOnce(Object.assign(new TypeError('fetch failed'), { cause: new Error('connect ECONNREFUSED 127.0.0.1:1') }));
        expect(await fetchUrlOverHttp('http://127.0.0.1:1/')).toEqual({ url: 'http://127.0.0.1:1/', error: 'fetch failed: connect ECONNREFUSED 127.0.0.1:1' });
        fetchMock.mockRejectedValueOnce(new DOMException('The operation was aborted due to timeout', 'TimeoutError'));
        expect(await fetchUrlOverHttp('https://e.test/slow', { timeoutMs: 2000 })).toEqual({
            url: 'https://e.test/slow',
            error: 'The page did not load in 2s.',
        });
    });
});

describe('visibleText', () => {
    it('is empty for nothing', () => {
        expect(visibleText(null)).toBe('');
    });
});
