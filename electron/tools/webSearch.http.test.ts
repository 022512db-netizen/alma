import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

// WebSearch in the headless server (the native desktop app's sidecar sets
// ALMA_HEADLESS=1): no BrowserWindow, so the SERP and the result pages come
// over plain HTTP. networkFetch is the only way out of the process.
const fetchMock = vi.hoisted(() => vi.fn());
vi.mock('../network', async importOriginal => ({
    ...(await importOriginal<typeof import('../network')>()),
    networkFetch: fetchMock,
}));

import { __webSearchInternal, __webSearchTestUtils, webSearchTool } from './webSearch';

const htmlResponse = (html: string, url: string, contentType = 'text/html; charset=utf-8') => {
    const res = new Response(html, { status: 200, headers: { 'content-type': contentType } });
    Object.defineProperty(res, 'url', { value: url });
    return res;
};

// The shape html.duckduckgo.com/html/ serves: protocol-relative /l/ redirects, an ad on top.
const DDG_SERP = `<!DOCTYPE html><html><body><div id="links" class="results">
  <div class="result results_links results_links_deep result--ad">
    <div class="links_main result__body">
      <h2 class="result__title"><a rel="nofollow" class="result__a" href="https://duckduckgo.com/y.js?ad_domain=ads.example&amp;u3=x">Sponsored thing</a></h2>
      <a class="result__snippet" href="https://duckduckgo.com/y.js?u3=x">Buy now</a>
    </div>
  </div>
  <div class="result results_links results_links_deep web-result">
    <div class="links_main result__body">
      <h2 class="result__title"><a rel="nofollow" class="result__a" href="//duckduckgo.com/l/?uddg=https%3A%2F%2Fnodejs.org%2Fen%2Fabout&amp;rut=abc">About <b>Node.js</b></a></h2>
      <a class="result__snippet" href="//duckduckgo.com/l/?uddg=https%3A%2F%2Fnodejs.org%2Fen%2Fabout">Node.js is a JavaScript runtime.</a>
    </div>
  </div>
  <div class="result results_links results_links_deep web-result">
    <div class="links_main result__body">
      <h2 class="result__title"><a rel="nofollow" class="result__a" href="//duckduckgo.com/l/?uddg=https%3A%2F%2Fen.wikipedia.org%2Fwiki%2FNode.js">Node.js - Wikipedia</a></h2>
      <a class="result__snippet" href="//duckduckgo.com/l/?uddg=https%3A%2F%2Fen.wikipedia.org%2Fwiki%2FNode.js">Cross-platform runtime environment.</a>
    </div>
  </div>
</div></body></html>`;

const bingTarget = (url: string) => `https://www.bing.com/ck/a?!&&p=abc&u=a1${Buffer.from(url).toString('base64url')}&ntb=1`;
const BING_SERP = `<!DOCTYPE html><html><body><ol id="b_results">
  <li class="b_algo"><h2><a href="${bingTarget('https://bing-result.example/page')}">Bing Result</a></h2>
    <div class="b_caption"><p>A result found by Bing.</p></div></li>
</ol></body></html>`;

const ARTICLE = (title: string, body: string) => `<!DOCTYPE html><html><head><title>${title}</title><script>var x = 1;</script></head><body>
  <nav><a href="/">Home</a> <a href="/docs">Docs</a></nav>
  <article><h1>${title}</h1><p>${body}</p><p>${'More detail about the topic. '.repeat(20)}</p></article>
  <footer>Copyright</footer>
</body></html>`;

describe('WebSearch over HTTP (headless / native desktop)', () => {
    const prevHeadless = process.env.ALMA_HEADLESS;
    beforeEach(() => {
        process.env.ALMA_HEADLESS = '1';
        fetchMock.mockReset();
    });
    afterEach(() => {
        if (prevHeadless === undefined) delete process.env.ALMA_HEADLESS;
        else process.env.ALMA_HEADLESS = prevHeadless;
    });

    it('reads the DuckDuckGo HTML SERP, drops ads, and extracts each result page', async () => {
        fetchMock.mockImplementation(async (url: string) => {
            if (url.startsWith('https://html.duckduckgo.com/html/')) return htmlResponse(DDG_SERP, url);
            if (url === 'https://nodejs.org/en/about')
                return htmlResponse(ARTICLE('About Node.js', 'Node.js is an asynchronous event-driven JavaScript runtime.'), url);
            if (url === 'https://en.wikipedia.org/wiki/Node.js') return htmlResponse(ARTICLE('Node.js', 'Node.js is a cross-platform runtime.'), url);
            throw new Error(`unexpected fetch ${url}`);
        });

        const results = await __webSearchInternal.performSearch({ query: 'node.js', max_results: 5, include_markdown: true });

        expect(results.map(r => r.url)).toEqual(['https://nodejs.org/en/about', 'https://en.wikipedia.org/wiki/Node.js']);
        expect(results[0].title).toBe('About Node.js');
        expect(results[0].markdown).toContain('asynchronous event-driven JavaScript runtime');
        // nav/footer/script are stripped; the article is what is kept.
        expect(results[0].markdown).not.toContain('Copyright');
        expect(results[0].markdown).not.toContain('var x');
        expect(results[0].error).toBeUndefined();
        // Bing is only a fallback.
        expect(fetchMock.mock.calls.some(([u]) => String(u).includes('bing.com'))).toBe(false);
    });

    it('falls back to Bing when DuckDuckGo fails, decoding its /ck/a redirects', async () => {
        fetchMock.mockImplementation(async (url: string) => {
            if (url.startsWith('https://html.duckduckgo.com/')) return new Response('anomaly', { status: 403 });
            if (url.startsWith('https://www.bing.com/search')) return htmlResponse(BING_SERP, url);
            if (url === 'https://bing-result.example/page') return htmlResponse(ARTICLE('Bing page', 'Content of the page.'), url);
            throw new Error(`unexpected fetch ${url}`);
        });

        const results = await __webSearchInternal.performSearch({ query: 'bing result', max_results: 5, include_markdown: false });

        expect(results).toHaveLength(1);
        expect(results[0]).toMatchObject({ url: 'https://bing-result.example/page', title: 'Bing page' });
        expect(results[0].summary).toBeTruthy();
        expect((results[0] as { markdown?: string }).markdown).toBeUndefined();
    });

    it('summarizes a page with the passages that match the query, not its opening lines', async () => {
        const page = `<!DOCTYPE html><html><head><title>Guide</title></head><body><article>
  <p>Welcome to our site. Subscribe to the newsletter for weekly updates and offers.</p>
  ${'<p>Unrelated paragraph about gardening, tomatoes and the weather this spring.</p>'.repeat(8)}
  <p>The Raft protocol elects a leader with randomized election timeouts between 150 and 300 ms.</p>
  <p>北京今天的天气预报：晴转多云，气温零下三度到五度，北风二三级。</p>
</article></body></html>`;
        fetchMock.mockImplementation(async (url: string) => {
            if (url.startsWith('https://html.duckduckgo.com/html/')) {
                const q = new URL(url).searchParams.get('q') ?? '';
                const serp = `<div class="result web-result"><h2 class="result__title"><a class="result__a" href="//duckduckgo.com/l/?uddg=https%3A%2F%2Fguide.example%2Fpage">${q}</a></h2><a class="result__snippet">${q}</a></div>`;
                return htmlResponse(`<!DOCTYPE html><html><body><div id="links">${serp}</div></body></html>`, url);
            }
            return htmlResponse(page, url);
        });

        const [en] = await __webSearchInternal.performSearch({ query: 'raft leader election timeout', max_results: 1, include_markdown: false });
        expect(en.summary).toBe('The Raft protocol elects a leader with randomized election timeouts between 150 and 300 ms.');

        const [zh] = await __webSearchInternal.performSearch({ query: '北京天气', max_results: 1, include_markdown: false });
        expect(zh.summary).toContain('晴转多云');
        expect(zh.summary).not.toContain('newsletter');

        // No passage shares a term with the query: the opening sentences, as before.
        const [none] = await __webSearchInternal.performSearch({ query: 'quantum chromodynamics', max_results: 1, include_markdown: false });
        expect(none.summary).toMatch(/^Welcome to our site\./);
    });

    it('keeps a result whose page cannot be fetched, with the error', async () => {
        fetchMock.mockImplementation(async (url: string) => {
            if (url.startsWith('https://html.duckduckgo.com/html/')) return htmlResponse(DDG_SERP, url);
            return new Response('nope', { status: 500, statusText: 'Server Error' });
        });

        const results = await __webSearchInternal.performSearch({ query: 'node.js', max_results: 1, include_markdown: false });

        expect(results).toHaveLength(1);
        expect(results[0]).toMatchObject({ url: 'https://nodejs.org/en/about', title: 'About Node.js', snippet: 'Node.js is a JavaScript runtime.' });
        expect(results[0].error).toMatch(/500/);
    });

    it('reports why when every engine fails', async () => {
        fetchMock.mockImplementation(async () => {
            throw new Error('getaddrinfo ENOTFOUND');
        });

        await expect(__webSearchInternal.performSearch({ query: 'node.js', max_results: 5, include_markdown: false })).rejects.toThrow(
            /DuckDuckGo: getaddrinfo ENOTFOUND; Bing: getaddrinfo ENOTFOUND/
        );
    });

    it('the tool no longer refuses in headless mode', async () => {
        fetchMock.mockImplementation(async (url: string) => {
            if (url.startsWith('https://html.duckduckgo.com/html/')) return htmlResponse(DDG_SERP, url);
            return htmlResponse(ARTICLE('Page', 'Body text of the page.'), url);
        });

        const execute = webSearchTool.execute as unknown as (
            input: unknown,
            options: unknown
        ) => Promise<{ results: Array<{ citationIndex: number; url: string }> }>;
        const out = await execute({ query: 'node.js', max_results: 2, include_markdown: false }, { toolCallId: 't1', messages: [] });

        expect(out.results.map(r => r.citationIndex)).toEqual([1, 2]);
        expect(out.results[0].url).toBe('https://nodejs.org/en/about');
    });
});

describe('decodeBingRedirect', () => {
    it('decodes the a1-prefixed base64url target and leaves other URLs alone', () => {
        const { decodeBingRedirect } = __webSearchTestUtils;
        expect(decodeBingRedirect(bingTarget('https://example.com/a?b=c'))).toBe('https://example.com/a?b=c');
        expect(decodeBingRedirect('https://www.bing.com/search?q=x')).toBe('https://www.bing.com/search?q=x');
        expect(decodeBingRedirect('https://example.com/ck/a?u=a1aHR0cHM6')).toBe('https://example.com/ck/a?u=a1aHR0cHM6');
    });
});

// The native desktop app reads Google in a hidden web view of its own (the
// "scrape" host op); Google's /goto links resolve with a Referer, unfollowed.
describe('Google through the native app (collectGoogleViaNativeHost)', () => {
    const goto = (token: string) => `https://www.google.com/goto?url=${token}`;
    const host = (reply: { status: number; body: unknown }) => {
        const request = vi.fn(async () => reply);
        return { isConnected: () => true, request };
    };
    beforeEach(() => fetchMock.mockReset());

    it('asks the app for Google, resolves /goto links, keeps unresolved ones and drops Google-only ones', async () => {
        const h = host({
            status: 200,
            body: {
                success: true,
                value: [
                    { title: 'S16 Worlds - Liquipedia', url: goto('a'), snippet: 'S16 Worlds champion' },
                    { title: 'S16 final recap', url: 'https://news.example/s16-final' },
                    { title: 'Broken S16 link', url: goto('b') },
                    { title: 'S16 on Google Maps', url: 'https://maps.google.com/x' },
                ],
            },
        });
        const resolve = vi.fn(async (url: string) => (url.endsWith('=a') ? 'https://liquipedia.net/s16' : null));

        const results = await __webSearchInternal.collectGoogleViaNativeHost('S16 champion', h, undefined, resolve);

        expect(h.request).toHaveBeenCalledWith('scrape', __webSearchInternal.googleScrapeRequest('S16 champion'));
        const req = __webSearchInternal.googleScrapeRequest('S16 champion');
        expect(req.url).toBe('https://www.google.com/search?q=S16+champion');
        expect(req.extract).toContain('MjjYud');
        expect(req.blocked).toContain("location.hostname.indexOf('consent.') === 0");
        // Google answers most /goto links past the first few with a "Verifying your request" page: the result stays, with its /goto link.
        expect(results.map(r => r.url)).toEqual(['https://liquipedia.net/s16', 'https://news.example/s16-final', goto('b')]);
        expect(results[0].snippet).toBe('S16 Worlds champion');
    });

    it('gives nothing when the app has no results to give (captcha, old app, not connected)', async () => {
        const blocked = host({ status: 200, body: { success: false, blocked: true, error: 'captcha' } });
        expect(await __webSearchInternal.collectGoogleViaNativeHost('q', blocked)).toEqual([]);
        const old = host({ status: 404, body: { error: 'unknown op' } });
        expect(await __webSearchInternal.collectGoogleViaNativeHost('q', old)).toEqual([]);
        const off = { isConnected: () => false, request: vi.fn() };
        expect(await __webSearchInternal.collectGoogleViaNativeHost('q', off)).toEqual([]);
        expect(off.request).not.toHaveBeenCalled();
    });

    it('resolves a /goto link from its redirect, sent with a Google Referer and not followed', async () => {
        fetchMock.mockImplementation(async () => new Response(null, { status: 302, headers: { location: 'https://liquipedia.net/s16' } }));
        const h = host({ status: 200, body: { success: true, value: [{ title: 'S16 Worlds', url: goto('a') }] } });

        const results = await __webSearchInternal.collectGoogleViaNativeHost('S16 Worlds', h);

        expect(results.map(r => r.url)).toEqual(['https://liquipedia.net/s16']);
        const call = fetchMock.mock.calls.find(([url]) => url === goto('a'));
        expect(call?.[1]).toMatchObject({ redirect: 'manual', headers: { Referer: 'https://www.google.com/' } });
    });
});
