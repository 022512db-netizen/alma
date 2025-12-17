import { tool, zodSchema } from 'ai';
import { chromium, type Browser, type BrowserContext, type Page } from 'playwright';
import { readFileSync } from 'node:fs';
import { createRequire } from 'node:module';
import { z } from 'zod';

const _require = createRequire(import.meta.url);
const TurndownService: typeof import('turndown') = _require('turndown');
const turndown = new TurndownService({
    codeBlockStyle: 'fenced',
    headingStyle: 'atx',
});
const { gfm } = _require('turndown-plugin-gfm') as {
    gfm: Parameters<(typeof turndown)['use']>[0];
};
turndown.use(gfm);

const SELECTORS_TO_REMOVE: readonly string[] = ['script,noscript,style,link,svg,img,video,iframe,canvas', '.reflist'];
const NON_DOCUMENT_RESOURCE_TYPES = new Set(['image', 'media', 'font', 'stylesheet']);
const DEFAULT_SKIPPED_DOMAINS = ['reddit.com', 'x.com', 'twitter.com', 'youtube.com'];
const MAX_VISIT_TIMEOUT_MS = 20_000;
const MAX_SERP_TIMEOUT_MS = 15_000;
const MAX_MARKDOWN_CHARS = 12_000;
const SERP_BATCH_SIZE = 12;
const USER_AGENT = 'Mozilla/5.0 (Macintosh; Intel Mac OS X 13_5) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/122.0.0.0 Safari/537.36';

type BaseResult = {
    title: string;
    url: string;
    snippet?: string;
};

type EnrichedResult = BaseResult & {
    markdown?: string;
    summary?: string;
    fetchedAt?: string;
    truncated?: boolean;
    wordCount?: number;
    error?: string;
};

const webSearchInputSchema = z.object({
    query: z.string().min(2),
    allowed_domains: z.array(z.string()).optional(),
    blocked_domains: z.array(z.string()).optional(),
    max_results: z.number().int().positive().max(10).optional().default(5),
});

const searchResultSchema = z.object({
    citationIndex: z.number().int().positive().optional(),
    title: z.string(),
    url: z.string(),
    snippet: z.string().optional(),
    markdown: z.string().optional(),
    summary: z.string().optional(),
    fetchedAt: z.string().optional(),
    truncated: z.boolean().optional(),
    wordCount: z.number().int().nonnegative().optional(),
    error: z.string().optional(),
});

const webSearchOutputSchema = z.object({
    query: z.string(),
    results: z.array(searchResultSchema),
});

const normalizeDomain = (input: string): string => {
    try {
        const url = input.includes('://') ? new URL(input) : new URL(`https://${input}`);
        const hostname = url.hostname.toLowerCase();
        return hostname.startsWith('www.') ? hostname.slice(4) : hostname;
    } catch {
        const sanitized =
            input
                .toLowerCase()
                .replace(/^https?:\/\//, '')
                .split('/')[0] ?? '';
        return sanitized.startsWith('www.') ? sanitized.slice(4) : sanitized;
    }
};

const domainMatches = (domain: string, patterns: Set<string>): boolean => {
    for (const pattern of patterns) {
        if (!pattern) continue;
        if (domain === pattern) return true;
        if (domain.endsWith(`.${pattern}`)) return true;
    }
    return false;
};

const collapseWhitespace = (value: string): string => value.replace(/\s+/g, ' ').trim();

const stripHtml = (html: string): string => html.replace(/<[^>]*>/g, ' ');

const decodeDuckDuckGoRedirect = (input: string): string => {
    if (!input) return input;
    try {
        const parsed = new URL(input);
        const isDuckDuckGoHost = parsed.hostname.toLowerCase().endsWith('duckduckgo.com');
        if (!isDuckDuckGoHost) {
            return input;
        }
        const targetParam = parsed.searchParams.get('uddg') ?? parsed.searchParams.get('u');
        if (targetParam && parsed.pathname.startsWith('/l')) {
            try {
                return decodeURIComponent(targetParam);
            } catch {
                return targetParam;
            }
        }
        return input;
    } catch {
        return input;
    }
};

const htmlToMarkdown = (html: string): string => {
    const markdown = turndown.turndown(html);
    return markdown
        .split('\n')
        .map(line => line.trimEnd())
        .join('\n')
        .replace(/\n{3,}/g, '\n\n')
        .trim();
};

const buildSummary = (markdown?: string): string | undefined => {
    if (!markdown) return undefined;
    const sentences = markdown
        .replace(/\n+/g, ' ')
        .split(/(?<=[.!?])\s+/)
        .filter(Boolean);
    const summary = sentences.slice(0, 2).join(' ');
    if (!summary) return undefined;
    return summary.length > 400 ? `${summary.slice(0, 397)}…` : summary;
};

const buildSnippet = (fallback?: string, markdown?: string): string | undefined => {
    if (fallback && fallback.trim().length > 0) {
        const cleaned = collapseWhitespace(stripHtml(fallback));
        if (cleaned) {
            return cleaned.length > 280 ? `${cleaned.slice(0, 277)}…` : cleaned;
        }
    }
    if (!markdown) return undefined;
    const snippetSource = markdown.replace(/\[([^\]]+)\]\([^)]+\)/g, '$1');
    const cleaned = collapseWhitespace(snippetSource);
    if (!cleaned) return undefined;
    return cleaned.length > 280 ? `${cleaned.slice(0, 277)}…` : cleaned;
};

let readabilityBundle: string | null = null;
const getReadabilityBundle = (): string => {
    if (readabilityBundle) {
        return readabilityBundle;
    }
    const readabilityPath = require.resolve('@mozilla/readability/Readability.js');
    const source = readFileSync(readabilityPath, 'utf8');
    readabilityBundle = `
        (() => {
            const module = { exports: {} };
            const exports = module.exports;
            ${source}
            window.Readability = module.exports || exports;
        })();
    `;
    return readabilityBundle;
};

const createBrowserContext = async (): Promise<{ browser: Browser; context: BrowserContext }> => {
    const browser = await chromium.launch({
        headless: true,
        args: ['--disable-blink-features=AutomationControlled', '--no-sandbox', '--disable-dev-shm-usage'],
    });
    const context = await browser.newContext({
        viewport: { width: 1280, height: 720 },
        locale: 'en-US',
        userAgent: USER_AGENT,
    });
    await context.addInitScript(() => {
        Object.defineProperty(navigator, 'webdriver', { get: () => undefined });
        Object.defineProperty(navigator, 'languages', { get: () => ['en-US', 'en'] });
        Object.defineProperty(navigator, 'plugins', { get: () => [1, 2, 3, 4, 5] });
    });
    context.setDefaultNavigationTimeout(MAX_VISIT_TIMEOUT_MS);
    context.setDefaultTimeout(MAX_VISIT_TIMEOUT_MS);
    return { browser, context };
};

const buildSearchUrl = (query: string, exclusions: string[], maxResults: number) => {
    const searchParams = new URLSearchParams({
        q: `${exclusions.map(domain => `-site:${domain}`).join(' ')} ${query}`.trim(),
        num: `${Math.max(maxResults, SERP_BATCH_SIZE)}`,
        hl: 'en',
        gl: 'us',
    });
    searchParams.set('udm', '14');
    return `https://duckduckgo.com/?${searchParams.toString()}`;
};

const buildLiteSearchUrl = (query: string, exclusions: string[]) => {
    const searchParams = new URLSearchParams({
        q: `${exclusions.map(domain => `-site:${domain}`).join(' ')} ${query}`.trim(),
        ia: 'web',
    });
    return `https://html.duckduckgo.com/html/?${searchParams.toString()}`;
};

const buildBraveSearchUrl = (query: string, exclusions: string[], maxResults: number) => {
    const exclusionFilters = exclusions.map(domain => `-site:${domain}`).join(' ');
    const finalQuery = `${exclusionFilters} ${query}`.trim();
    const searchParams = new URLSearchParams({
        q: finalQuery,
        source: 'web',
        count: `${Math.max(maxResults, SERP_BATCH_SIZE)}`,
    });
    return `https://search.brave.com/search?${searchParams.toString()}`;
};

const buildBingSearchUrl = (query: string, exclusions: string[], maxResults: number) => {
    const exclusionFilters = exclusions.map(domain => `-site:${domain}`).join(' ');
    const finalQuery = `${exclusionFilters} ${query}`.trim();
    const searchParams = new URLSearchParams({
        q: finalQuery,
        setlang: 'en-US',
        setmkt: 'en-US',
        count: `${Math.max(maxResults, SERP_BATCH_SIZE)}`,
    });
    return `https://www.bing.com/search?${searchParams.toString()}`;
};

function duckDuckGoSerpExtractor(): BaseResult[] {
    function collapse(value?: string | null): string {
        return (value ?? '').replace(/\s+/g, ' ').trim();
    }

    const snippetSelectors = [
        '[data-testid="result-snippet"]',
        '[data-testid="result-extras"]',
        '[data-testid="result-description"]',
        '.result__snippet',
        '.result__body',
        '.result__summary',
        '.result__description',
    ];

    function isAdContainer(element: Element | null): boolean {
        if (!element) return false;
        return Boolean(element.closest('#ads, #ads_wrapper, .results--ads'));
    }

    function isSponsored(element: Element | null): boolean {
        if (!element) return false;
        const attributesToCheck = [
            element.getAttribute('data-testid'),
            element.getAttribute('data-layout'),
            element.closest('[data-testid]')?.getAttribute('data-testid') ?? null,
            element.closest('[data-layout]')?.getAttribute('data-layout') ?? null,
        ]
            .filter((value): value is string => Boolean(value))
            .map(value => value.toLowerCase());
        if (attributesToCheck.some(value => value.includes('sponsored') || value === 'ad' || value.includes('ads'))) {
            return true;
        }
        return isAdContainer(element);
    }

    function extractSnippet(scope: Element | null): string | undefined {
        if (!scope) return undefined;
        for (const selector of snippetSelectors) {
            const snippetText = collapse(scope.querySelector(selector)?.textContent);
            if (snippetText) {
                return snippetText;
            }
        }
        return undefined;
    }

    const results: BaseResult[] = [];
    const seen = new Set<string>();

    function pushResult(anchor: HTMLAnchorElement | null, providedScope?: Element | null): void {
        if (!anchor) return;
        const title = collapse(anchor.textContent);
        const url = anchor.href;
        if (!title || !url) return;
        if (seen.has(url)) return;
        const scope = providedScope ?? anchor.closest('[data-testid="result"], article[data-nrn="result"], .result, li') ?? anchor;
        if (isAdContainer(scope)) return;
        if (isSponsored(scope)) return;
        seen.add(url);
        const snippet = extractSnippet(scope) ?? extractSnippet(anchor.parentElement);
        results.push({
            title,
            url,
            snippet: snippet || undefined,
        });
    }

    function scopedPush(containerSelector: string, anchorSelector: string): void {
        document.querySelectorAll(containerSelector).forEach(function (container) {
            const anchor = container.querySelector<HTMLAnchorElement>(anchorSelector);
            pushResult(anchor, container);
        });
    }

    scopedPush('[data-testid="result"]', 'a[data-testid="result-title-a"], a[data-testid="result-title"], a[href]');
    scopedPush('article[data-nrn="result"]', 'a[data-testid="result-title-a"], a[data-testid="result-title"], a.result__a');
    scopedPush('.result', 'a.result__a');

    if (results.length === 0) {
        document.querySelectorAll('a.result__a').forEach(function (anchor) {
            pushResult(anchor as HTMLAnchorElement);
        });
    }

    if (results.length === 0) {
        document.querySelectorAll('#links article a[href]').forEach(function (anchor) {
            const htmlAnchor = anchor as HTMLAnchorElement;
            if (htmlAnchor.closest('#ads, #ads_wrapper, .results--ads')) return;
            pushResult(htmlAnchor);
        });
    }

    return results;
}

function braveSerpExtractor(): BaseResult[] {
    function collapse(value?: string | null): string {
        return (value ?? '').replace(/\s+/g, ' ').trim();
    }

    const snippetSelectors = ['.generic-snippet .content', '.result-content'];
    const results: BaseResult[] = [];
    const seen = new Set<string>();

    document.querySelectorAll('div.snippet[data-type="web"]').forEach(result => {
        const anchor = result.querySelector<HTMLAnchorElement>('a[href]');
        const title = collapse(anchor?.textContent);
        const url = anchor?.href ?? '';
        if (!title || !url) return;
        if (seen.has(url)) return;
        seen.add(url);

        let snippet: string | undefined;
        for (const selector of snippetSelectors) {
            const text = collapse(result.querySelector(selector)?.textContent);
            if (text) {
                snippet = text.length > 280 ? `${text.slice(0, 277)}…` : text;
                break;
            }
        }

        results.push({
            title,
            url,
            snippet: snippet || undefined,
        });
    });

    return results;
}

function bingSerpExtractor(): BaseResult[] {
    function collapse(value?: string | null): string {
        return (value ?? '').replace(/\s+/g, ' ').trim();
    }

    const results: BaseResult[] = [];
    const seen = new Set<string>();
    const snippetSelectors = ['.b_caption p', '.b_snippet', '.b_lineclamp2', '.b_paractl'];

    document.querySelectorAll('li.b_algo').forEach(result => {
        const anchor = result.querySelector<HTMLAnchorElement>('h2 > a, a[data-bm]');
        const title = collapse(anchor?.textContent);
        const url = anchor?.href ?? '';
        if (!title || !url) return;
        if (seen.has(url)) return;
        seen.add(url);

        let snippet: string | undefined;
        for (const selector of snippetSelectors) {
            const text = collapse(result.querySelector(selector)?.textContent);
            if (text) {
                snippet = text.length > 280 ? `${text.slice(0, 277)}…` : text;
                break;
            }
        }

        results.push({
            title,
            url,
            snippet: snippet || undefined,
        });
    });

    return results;
}

const sanitizeSerpResults = (rawResults: BaseResult[]): BaseResult[] => {
    const sanitized: BaseResult[] = [];
    const seen = new Set<string>();
    for (const result of rawResults) {
        const decodedUrl = decodeDuckDuckGoRedirect(result.url);
        if (!decodedUrl) continue;
        if (!/^https?:/i.test(decodedUrl)) continue;
        let normalizedUrl = decodedUrl;
        try {
            normalizedUrl = new URL(decodedUrl).toString();
        } catch {
            continue;
        }
        if (seen.has(normalizedUrl)) continue;
        seen.add(normalizedUrl);
        sanitized.push({
            ...result,
            url: normalizedUrl,
        });
    }
    return sanitized;
};

const DUCK_SERP_EXTRACTOR_SOURCE = duckDuckGoSerpExtractor.toString().replace(/__name\d*\([^)]*\);?/g, '');
const BRAVE_SERP_EXTRACTOR_SOURCE = braveSerpExtractor.toString().replace(/__name\d*\([^)]*\);?/g, '');
const BING_SERP_EXTRACTOR_SOURCE = bingSerpExtractor.toString().replace(/__name\d*\([^)]*\);?/g, '');
const DUCK_SERP_NAME_HELPERS: string[] = [];

const extractSerpResults = async (page: Page, extractorSource: string): Promise<BaseResult[]> => {
    const rawResults = await page.evaluate(
        ({ extractorSource }) => {
            const factory = new Function(`return (${extractorSource});`);
            const extractor = factory() as () => BaseResult[];
            if (typeof extractor !== 'function') {
                return [];
            }
            return extractor();
        },
        { extractorSource }
    );
    return sanitizeSerpResults(rawResults);
};

const filterSerpResults = (candidates: BaseResult[], allowed: Set<string>, blocked: Set<string>): BaseResult[] => {
    const seen = new Set<string>();
    const results: BaseResult[] = [];
    for (const candidate of candidates) {
        if (!candidate.url || !candidate.title) continue;
        if (seen.has(candidate.url)) continue;
        seen.add(candidate.url);
        const domain = normalizeDomain(candidate.url);
        if (!domain) continue;
        if (domainMatches(domain, blocked)) continue;
        if (allowed.size > 0 && !domainMatches(domain, allowed)) continue;
        results.push({
            title: candidate.title,
            url: candidate.url,
            snippet: candidate.snippet ? collapseWhitespace(candidate.snippet) : undefined,
        });
    }
    return results;
};

const withArticlePage = async <T>(context: BrowserContext, handler: (page: Page) => Promise<T>): Promise<T> => {
    const page = await context.newPage();
    await page.route('**/*', route => {
        const resourceType = route.request().resourceType();
        if (NON_DOCUMENT_RESOURCE_TYPES.has(resourceType)) {
            return route.abort();
        }
        return route.continue();
    });
    try {
        return await handler(page);
    } finally {
        await page.close();
    }
};

const visitAndExtract = async (context: BrowserContext, result: BaseResult): Promise<EnrichedResult> => {
    try {
        return await withArticlePage(context, async page => {
            await page.goto(result.url, { waitUntil: 'domcontentloaded', timeout: MAX_VISIT_TIMEOUT_MS });
            await page.evaluate(selectors => {
                selectors.forEach(selector => {
                    document.querySelectorAll(selector).forEach(el => el.remove());
                });
            }, SELECTORS_TO_REMOVE);
            await page.addScriptTag({ content: getReadabilityBundle() });
            const article = await page.evaluate(() => {
                type ReadabilityCtor = typeof import('@mozilla/readability').Readability;
                const readabilityCtor = (window as typeof window & { Readability?: ReadabilityCtor }).Readability;
                if (typeof readabilityCtor !== 'function') return null;
                const reader = new readabilityCtor(document);
                const parsed = reader.parse();
                if (!parsed) return null;
                return {
                    title: parsed.title,
                    content: parsed.content,
                    textContent: parsed.textContent,
                };
            });

            const htmlContent = article?.content ?? (await page.content());
            const markdown = htmlToMarkdown(htmlContent);
            const truncated = markdown.length > MAX_MARKDOWN_CHARS;
            const limitedMarkdown = truncated ? `${markdown.slice(0, MAX_MARKDOWN_CHARS)}\n…` : markdown;
            const snippet = buildSnippet(result.snippet, limitedMarkdown);

            return {
                title: article?.title?.trim() || result.title,
                url: result.url,
                markdown: limitedMarkdown,
                summary: buildSummary(limitedMarkdown),
                snippet,
                fetchedAt: new Date().toISOString(),
                truncated,
                wordCount: limitedMarkdown ? limitedMarkdown.split(/\s+/).filter(Boolean).length : undefined,
            };
        });
    } catch (error) {
        return {
            ...result,
            error: error instanceof Error ? error.message : 'Failed to load page',
        };
    }
};

const collectSerpResults = async (context: BrowserContext, url: string, extractorSource: string): Promise<BaseResult[]> => {
    const page = await context.newPage();
    await page.goto(url, { waitUntil: 'domcontentloaded', timeout: MAX_SERP_TIMEOUT_MS });
    await page.waitForTimeout(1_000);
    try {
        return await extractSerpResults(page, extractorSource);
    } finally {
        await page.close();
    }
};

const performSearch = async ({ query, allowed_domains, blocked_domains, max_results }: z.infer<typeof webSearchInputSchema>): Promise<EnrichedResult[]> => {
    const normalizedAllowed = new Set((allowed_domains ?? []).map(normalizeDomain).filter(Boolean));
    const normalizedBlocked = new Set([...DEFAULT_SKIPPED_DOMAINS, ...(blocked_domains ?? [])].map(normalizeDomain).filter(Boolean));

    const { browser, context } = await createBrowserContext();
    try {
        const blockedList = Array.from(normalizedBlocked);
        const getSerpResults = async (url: string, extractorSource: string) => {
            try {
                return await collectSerpResults(context, url, extractorSource);
            } catch {
                return [];
            }
        };

        const searchUrl = buildSearchUrl(query, blockedList, max_results ?? 5);
        let serpResults = await getSerpResults(searchUrl, DUCK_SERP_EXTRACTOR_SOURCE);

        if (serpResults.length === 0) {
            const liteUrl = buildLiteSearchUrl(query, blockedList);
            serpResults = await getSerpResults(liteUrl, DUCK_SERP_EXTRACTOR_SOURCE);
        }

        if (serpResults.length === 0) {
            const braveUrl = buildBraveSearchUrl(query, blockedList, max_results ?? 5);
            serpResults = await getSerpResults(braveUrl, BRAVE_SERP_EXTRACTOR_SOURCE);
        }

        if (serpResults.length === 0) {
            const bingUrl = buildBingSearchUrl(query, blockedList, max_results ?? 5);
            serpResults = await getSerpResults(bingUrl, BING_SERP_EXTRACTOR_SOURCE);
        }

        const filtered = filterSerpResults(serpResults, normalizedAllowed, normalizedBlocked).slice(0, max_results ?? 5);

        const enriched: EnrichedResult[] = [];
        for (const candidate of filtered) {
            const detailed = await visitAndExtract(context, candidate);
            enriched.push(detailed);
        }

        return enriched;
    } finally {
        await context.close();
        await browser.close();
    }
};

export const __webSearchTestUtils = {
    duckDuckGoSerpExtractor,
    braveSerpExtractor,
    bingSerpExtractor,
    sanitizeSerpResults,
    decodeDuckDuckGoRedirect,
};

export const __webSearchInternal = {
    performSearch,
    __duckExtractorSource: DUCK_SERP_EXTRACTOR_SOURCE,
    __braveExtractorSource: BRAVE_SERP_EXTRACTOR_SOURCE,
    __bingExtractorSource: BING_SERP_EXTRACTOR_SOURCE,
    __duckExtractorHelpers: DUCK_SERP_NAME_HELPERS,
};

export const webSearchTool = tool<z.infer<typeof webSearchInputSchema>, z.infer<typeof webSearchOutputSchema>>({
    description: `Search the web and return cleaned content from top results. Each result is numbered [1], [2], etc. When citing information from search results in your response, use these numbers as inline citations like [1], [2], or [1,2] for multiple sources. This helps users identify the source of information.`,
    inputSchema: zodSchema(webSearchInputSchema),
    outputSchema: zodSchema(webSearchOutputSchema),
    execute: async ({ query, allowed_domains, blocked_domains, max_results = 5 }) => {
        if (!query.trim()) {
            throw new Error('Search query cannot be empty.');
        }

        const results = await performSearch({
            query,
            allowed_domains,
            blocked_domains,
            max_results,
        });

        // Add index numbers to results for citation reference
        const numberedResults = results.map((result, index) => ({
            ...result,
            citationIndex: index + 1,
        }));

        return {
            query,
            results: numberedResults,
        };
    },
});
