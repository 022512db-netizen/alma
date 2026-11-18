import { describe, expect, it } from 'vitest';
import { JSDOM } from 'jsdom';

import { __webSearchTestUtils } from './webSearch';

const {
    googleSerpExtractor,
    duckDuckGoSerpExtractor,
    so360SerpExtractor,
    serpLooksRelevant,
    sanitizeSerpResults,
    decodeDuckDuckGoRedirect,
    normalizeTimeSensitiveQuery,
} = __webSearchTestUtils;

type AnyGlobals = typeof globalThis & {
    document?: Document;
    Node?: typeof Node;
    Element?: typeof Element;
    HTMLElement?: typeof HTMLElement;
    HTMLAnchorElement?: typeof HTMLAnchorElement;
};

const withDom = <T>(html: string, handler: () => T): T => {
    const dom = new JSDOM(`<html><body>${html}</body></html>`);
    const globalAny = globalThis as AnyGlobals;
    const previous = {
        document: globalAny.document,
        Node: globalAny.Node,
        Element: globalAny.Element,
        HTMLElement: globalAny.HTMLElement,
        HTMLAnchorElement: globalAny.HTMLAnchorElement,
    };

    globalAny.document = dom.window.document;
    globalAny.Node = dom.window.Node as typeof Node;
    globalAny.Element = dom.window.Element as typeof Element;
    globalAny.HTMLElement = dom.window.HTMLElement as typeof HTMLElement;
    globalAny.HTMLAnchorElement = dom.window.HTMLAnchorElement as typeof HTMLAnchorElement;

    try {
        return handler();
    } finally {
        const restore = <K extends keyof typeof previous>(key: K) => {
            const value = previous[key];
            if (typeof value === 'undefined') {
                delete globalAny[key];
            } else {
                globalAny[key] = value as never;
            }
        };
        restore('document');
        restore('Node');
        restore('Element');
        restore('HTMLElement');
        restore('HTMLAnchorElement');
        dom.window.close();
    }
};

describe('duckDuckGoSerpExtractor', () => {
    it('captures organic results from the modern SERP layout and skips sponsored results', () => {
        const html = `
            <div data-testid="result">
                <a data-testid="result-title-a" href="https://duckduckgo.com/l/?uddg=https%3A%2F%2Fexample.com%2Fstory">Example Story</a>
                <div data-testid="result-snippet">Snippet with\nwhitespace</div>
            </div>
            <div data-testid="result-sponsored">
                <a data-testid="result-title-a" href="https://duckduckgo.com/l/?uddg=https%3A%2F%2Fads.example.com">Ad Result</a>
                <div data-testid="result-snippet">Should be filtered</div>
            </div>
        `;

        const results = withDom(html, () => duckDuckGoSerpExtractor());
        expect(results).toHaveLength(1);
        expect(results[0]).toMatchObject({
            title: 'Example Story',
            url: 'https://duckduckgo.com/l/?uddg=https%3A%2F%2Fexample.com%2Fstory',
            snippet: 'Snippet with whitespace',
        });
    });

    it('falls back to legacy #links markup when modern selectors are absent', () => {
        const html = `
            <div id="links">
                <article>
                    <a class="result__a" href="https://legacy.example.com/article">Legacy Title</a>
                    <div class="result__snippet">Legacy snippet</div>
                </article>
                <article id="ads">
                    <a class="result__a" href="https://ads.example.com">Ad Link</a>
                </article>
            </div>
        `;

        const results = withDom(html, () => duckDuckGoSerpExtractor());
        expect(results).toHaveLength(1);
        expect(results[0].title).toBe('Legacy Title');
        expect(results[0].snippet).toBe('Legacy snippet');
    });

    it('identifies results for 北京天气 queries', () => {
        const html = `
            <div data-testid="result">
                <a data-testid="result-title-a" href="https://weather.example.cn/beijing">北京天气 - 中国天气网</a>
                <div data-testid="result-snippet">北京天气预报，实时气象和未来一周温度趋势。</div>
            </div>
        `;

        const results = withDom(html, () => duckDuckGoSerpExtractor());
        expect(results).toHaveLength(1);
        expect(results[0].title).toContain('北京天气');
        expect(results[0].snippet).toContain('天气预报');
    });
});

describe('googleSerpExtractor', () => {
    it('keeps results behind Google redirect links and drops other Google links', () => {
        const html = `
            <div id="search">
                <div class="MjjYud"><a href="https://www.google.com/goto?url=CAESopaque"><h3>Opaque</h3></a><div class="VwiC3b">One</div></div>
                <div class="MjjYud"><a href="https://www.google.com/url?q=https%3A%2F%2Fexample.org%2Fa&amp;sa=U"><h3>Wrapped</h3></a></div>
                <div class="MjjYud"><a href="https://example.net/b"><h3>Direct</h3></a></div>
                <div class="MjjYud"><a href="https://www.google.com/maps?q=x"><h3>Maps</h3></a></div>
            </div>
        `;

        const results = withDom(html, () => googleSerpExtractor());
        expect(results.map(r => r.url)).toEqual(['https://www.google.com/goto?url=CAESopaque', 'https://example.org/a', 'https://example.net/b']);
        expect(results[0].snippet).toBe('One');
    });
});

describe('sanitizeSerpResults', () => {
    it('decodes redirect URLs, removes duplicates, and ignores non-http targets', () => {
        const sanitized = sanitizeSerpResults([
            {
                title: 'Primary',
                url: 'https://duckduckgo.com/l/?uddg=https%3A%2F%2Fexample.com%2Fnews',
                snippet: 'First',
            },
            {
                title: 'Duplicate',
                url: 'https://example.com/news',
                snippet: 'Second',
            },
            {
                title: 'Mail',
                url: 'mailto:test@example.com',
            },
        ]);

        expect(sanitized).toHaveLength(1);
        expect(sanitized[0].url).toBe('https://example.com/news');
        expect(sanitized[0].snippet).toBe('First');
    });
});

describe('decodeDuckDuckGoRedirect', () => {
    it('returns the decoded uddg parameter when present', () => {
        expect(decodeDuckDuckGoRedirect('https://duckduckgo.com/l/?uddg=https%3A%2F%2Ffoo.example%2Fpath%3Fq%3Dduck')).toBe('https://foo.example/path?q=duck');
    });

    it('returns the original URL when it is not a DuckDuckGo redirect', () => {
        expect(decodeDuckDuckGoRedirect('https://example.com')).toBe('https://example.com');
    });
});

describe('normalizeTimeSensitiveQuery', () => {
    it('replaces stale years for today/latest style queries', () => {
        const currentYear = String(new Date().getFullYear());
        expect(normalizeTimeSensitiveQuery('AI news today 2025')).toBe(`AI news today ${currentYear}`);
        expect(normalizeTimeSensitiveQuery('AI 人工智能 最新新闻 今天 2025')).toBe(`AI 人工智能 最新新闻 今天 ${currentYear}`);
    });

    it('appends current year for freshness queries without a year', () => {
        const currentYear = String(new Date().getFullYear());
        expect(normalizeTimeSensitiveQuery('latest AI news')).toBe(`latest AI news ${currentYear}`);
    });

    it('keeps explicit historical intent untouched', () => {
        expect(normalizeTimeSensitiveQuery('AI news history 2025')).toBe('AI news history 2025');
    });
});

describe('so360SerpExtractor', () => {
    it('takes the target from data-mdurl and skips onebox cards', () => {
        const html = `
            <ul>
                <li class="res-list">
                    <h3 class="res-title "><a href="https://www.so.com/link?m=abc" data-mdurl="https://www.thepaper.cn/newsdetail_forward_1">BLG夺得<em>S16全球总决赛冠军</em></a></h3>
                    <p class="res-desc"><span class="gray">4天前 - </span><span data-result-summary>BLG以3:1击败Gen.G</span></p>
                </li>
                <li class="res-list">
                    <h3 class="g-title"><a href="https://image.so.com/i?q=s16">s16_360图片</a></h3>
                </li>
            </ul>
        `;
        const results = withDom(html, () => so360SerpExtractor());
        expect(results).toEqual([{ title: 'BLG夺得S16全球总决赛冠军', url: 'https://www.thepaper.cn/newsdetail_forward_1', snippet: 'BLG以3:1击败Gen.G' }]);
    });
});

describe('serpLooksRelevant', () => {
    const query = 'S16 全球总决赛 冠军 战队';

    it('rejects the unrelated page Bing serves a scraper', () => {
        const poisoned = ['World of Solitaire', '哔哩哔哩 - bilibili', '即梦AI - 一站式AI创作平台', 'Asia-Pacific Economic Cooperation'].map((title, i) => ({
            title,
            url: `https://example${i}.com/`,
        }));
        expect(serpLooksRelevant(query, poisoned)).toBe(false);
    });

    it('accepts results that answer the query', () => {
        const real = [
            { title: '2026英雄联盟全球总决赛_百度百科', url: 'https://baike.baidu.com/a' },
            { title: 'BLG夺得S16全球总决赛冠军', url: 'https://news.qq.com/b' },
            { title: '英雄联盟S16赛程', url: 'https://example.com/c' },
            { title: 'Some unrelated page', url: 'https://example.com/d' },
        ];
        expect(serpLooksRelevant(query, real)).toBe(true);
        expect(serpLooksRelevant('who won worlds 2026', [{ title: 'BLG wins Worlds 2026', url: 'https://example.com/' }])).toBe(true);
    });
});
