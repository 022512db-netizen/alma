import { tool, zodSchema } from 'ai';
import { chromium, type Browser, type BrowserContext } from 'playwright';
import { readFileSync } from 'node:fs';
import { createRequire } from 'node:module';
import { z } from 'zod';
import { DEFAULT_MAX_BYTES } from './utils';
import { networkFetch } from '../network';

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

const MAX_MARKDOWN_CHARS = 60_000;
const SELECTORS_TO_REMOVE: readonly string[] = ['script,noscript,style,link,svg,img,video,iframe,canvas', '.reflist'];
const NON_DOCUMENT_RESOURCE_TYPES = new Set(['image', 'media', 'font', 'stylesheet']);
const MAX_VISIT_TIMEOUT_MS = 20_000;
const USER_AGENT = 'Mozilla/5.0 (Macintosh; Intel Mac OS X 13_5) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/122.0.0.0 Safari/537.36';

const webFetchInputSchema = z.object({
    url: z.string().url(),
    prompt: z.string().min(1),
    max_bytes: z.number().int().positive().max(2_000_000).optional().default(DEFAULT_MAX_BYTES),
});

const webFetchOutputSchema = z.object({
    url: z.string(),
    contentType: z.string().nullable(),
    markdown: z.string(),
    truncated: z.boolean(),
    summary: z.string().optional(),
    highlights: z.array(z.string()).optional(),
    retrievedAt: z.string(),
});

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

const htmlToMarkdown = (html: string): string => {
    const markdown = turndown.turndown(html);
    return markdown
        .split('\n')
        .map(line => line.trimEnd())
        .join('\n')
        .replace(/\n{3,}/g, '\n\n')
        .trim();
};

const fetchWithPlaywright = async (url: string): Promise<{ html: string; contentType: string | null }> => {
    const { browser, context } = await createBrowserContext();
    try {
        const page = await context.newPage();
        await page.route('**/*', route => {
            const resourceType = route.request().resourceType();
            if (NON_DOCUMENT_RESOURCE_TYPES.has(resourceType)) {
                return route.abort();
            }
            return route.continue();
        });

        // Use networkidle to wait for API calls to complete
        await page.goto(url, { waitUntil: 'networkidle', timeout: MAX_VISIT_TIMEOUT_MS });

        // Additional wait for any delayed JS rendering (e.g., React hydration, Vue mounting)
        await page.waitForTimeout(5_000);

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

        const html = article?.content ?? (await page.content());
        const contentType = 'text/html';

        await page.close();
        return { html, contentType };
    } finally {
        await context.close();
        await browser.close();
    }
};

const buildSummary = (markdown: string): string => {
    const lines = markdown.split('\n').filter(Boolean);
    return lines.slice(0, 5).join(' ');
};

const extractHighlights = (markdown: string, prompt: string): string[] => {
    const keywords = Array.from(new Set(prompt.split(/[^a-zA-Z0-9]+/).filter(token => token.length >= 4))).slice(0, 5);
    if (keywords.length === 0) return [];
    const lowerLines = markdown
        .split('\n')
        .map(line => line.trim())
        .filter(Boolean);
    const highlights: string[] = [];
    for (const keyword of keywords) {
        const lowerKeyword = keyword.toLowerCase();
        const line = lowerLines.find(candidate => candidate.toLowerCase().includes(lowerKeyword));
        if (line) {
            highlights.push(`(${keyword}) ${line}`);
        }
        if (highlights.length >= 5) break;
    }
    return highlights;
};

export const webFetchTool = tool<z.infer<typeof webFetchInputSchema>, z.infer<typeof webFetchOutputSchema>>({
    description: 'Fetch a URL using headless browser to capture JS-rendered content, convert HTML to markdown, and return prompt-aligned highlights.',
    inputSchema: zodSchema(webFetchInputSchema),
    outputSchema: zodSchema(webFetchOutputSchema),
    execute: async ({ url, prompt, max_bytes }) => {
        let html: string;
        let contentType: string | null;

        try {
            // Try Playwright first to get JS-rendered content
            const result = await fetchWithPlaywright(url);
            html = result.html;
            contentType = result.contentType;
        } catch {
            // Fallback to simple fetch if Playwright fails
            const response = await networkFetch(url);
            if (!response.ok) {
                throw new Error(`Failed to fetch ${url}: ${response.status} ${response.statusText}`);
            }
            const buffer = await response.arrayBuffer();
            const truncatedBuffer = buffer.byteLength > max_bytes;
            const limited = truncatedBuffer ? buffer.slice(0, max_bytes) : buffer;
            html = new TextDecoder('utf8').decode(limited);
            contentType = response.headers.get('content-type');
        }

        const markdown = contentType?.toLowerCase().includes('html') ? htmlToMarkdown(html) : html;
        const truncated = markdown.length > MAX_MARKDOWN_CHARS;
        const slicedMarkdown = truncated ? `${markdown.slice(0, MAX_MARKDOWN_CHARS)}\n…` : markdown;
        const highlights = extractHighlights(slicedMarkdown, prompt);
        return {
            url,
            contentType,
            markdown: slicedMarkdown,
            truncated,
            summary: buildSummary(slicedMarkdown),
            highlights,
            retrievedAt: new Date().toISOString(),
        };
    },
});
