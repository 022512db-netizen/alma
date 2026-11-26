/**
 * `alma iab fetch` (POST /api/iab/fetch) in the headless server.
 *
 * Electron loads each URL in a hidden BrowserWindow (IabManager.fetchUrls).
 * The headless server has no BrowserWindow (the electron shim's is a no-op
 * whose webContents has no getTitle, so every fetch failed with
 * "webContents.getTitle is not a function", alma-releases#710). Here:
 *
 * - with the native app connected on /ws/iab-host, each URL loads in a
 *   hidden web view of the app's own (the "scrape" host op, desktop-native
 *   br_iab_scrape.go: never a tab, the in-app browser's session and proxy),
 *   which answers the page's title, final URL and text, then closes it;
 * - with no app, or an app that cannot (no web view, an older app that only
 *   reads https), the page comes over plain HTTP and its text is read out of
 *   the parsed HTML.
 *
 * The result shape is Electron's: [{url, finalUrl, title, text, html?}] or
 * [{url, error}] per URL, in the order asked.
 */
import { createRequire } from 'node:module';
import type { NativeIabHost } from './nativeIabBrowser';
import { networkFetch, TOOL_BROWSER_USER_AGENT } from '../network';
import { toolCookieJar } from '../toolCookieJar';

const _require = createRequire(import.meta.url);

export interface IabFetchOptions {
    html?: boolean;
    waitMs?: number;
    timeoutMs?: number;
    /** A browser environment's name (already checked by the route). */
    env?: string;
    workspaceId?: string;
}

export interface IabFetchResult {
    url: string;
    finalUrl?: string;
    title?: string;
    text?: string;
    html?: string;
    error?: string;
}

/** As IabManager.fetchUrls: body.innerText and outerHTML, cut. */
export const IAB_FETCH_TEXT_MAX = 40_000;
export const IAB_FETCH_HTML_MAX = 200_000;
const DEFAULT_TIMEOUT_MS = 30_000;
/** br_iab_scrape.go's brScrapeMaxTimeout: a longer one is cut to it there. */
const HOST_MAX_TIMEOUT_MS = 45_000;
/** br_iab_scrape.go's brScrapeMaxConcurrent: hidden views alive at once. */
const PARALLEL = 3;
/** What is read of an HTTP body. */
const HTTP_MAX_BYTES = 5_000_000;

/** Loaded: the view has left the blank page it starts on, and the page's load event has fired. */
export const IAB_FETCH_READY_JS = `location.protocol !== 'about:' && document.readyState === 'complete'`;

const clampMs = (v: unknown, def: number, max: number): number => (typeof v === 'number' && Number.isFinite(v) && v > 0 ? Math.min(Math.round(v), max) : def);

/** The page script that reads the loaded page: an expression (the host runs it inside an async function). */
export const iabFetchExtractJs = (opts: Pick<IabFetchOptions, 'html' | 'waitMs'> = {}): string => {
    const wait = clampMs(opts.waitMs, 0, HOST_MAX_TIMEOUT_MS);
    return `(async () => {${wait ? ` await new Promise(r => setTimeout(r, ${wait}));` : ''} return { url: location.href, title: document.title, text: document.body ? document.body.innerText.slice(0, ${IAB_FETCH_TEXT_MAX}) : ''${
        opts.html ? `, html: document.documentElement ? document.documentElement.outerHTML.slice(0, ${IAB_FETCH_HTML_MAX}) : ''` : ''
    } }; })()`;
};

/** The "scrape" request that fetches url in a hidden web view of the app. */
export const iabFetchHostRequest = (url: string, opts: IabFetchOptions, env?: string) => ({
    url,
    ready: IAB_FETCH_READY_JS,
    extract: iabFetchExtractJs(opts),
    timeoutMs: clampMs(opts.timeoutMs, DEFAULT_TIMEOUT_MS, HOST_MAX_TIMEOUT_MS),
    ...(env ? { env } : {}),
});

/** The environment the agent's tab is in, as Electron's fetch uses when none is named. */
export const boundEnvOf = (host: NativeIabHost, workspaceId?: string): string | undefined => {
    const targets = host.listTargets();
    const t = workspaceId ? targets.find(x => x.workspaceId === workspaceId) : targets.length === 1 ? targets[0] : undefined;
    return t?.env || undefined;
};

const str = (v: unknown): string => (typeof v === 'string' ? v : '');

// Answers that say the app cannot fetch this at all (rather than that the
// page failed): no web view (no window yet), no in-app browser (an app that
// does not know the op), or an older app that reads https only (400).
const HOST_CANNOT_RE = /^(No web view is available|No in-app browser)/;

/** The host's answer as a result; null when the app cannot fetch it, so it comes over HTTP instead. */
export const resultFromHost = (url: string, reply: { status: number; body: unknown }, opts: IabFetchOptions = {}): IabFetchResult | null => {
    const body = (reply.body && typeof reply.body === 'object' ? reply.body : {}) as Record<string, unknown>;
    if (reply.status === 504) return { url, error: str(body.error) || 'The page did not load in time.' };
    if (reply.status !== 200) return null;
    if (body.success !== true) {
        const error = str(body.error);
        if (HOST_CANNOT_RE.test(error)) return null;
        return { url, error: error || 'The page failed to load.' };
    }
    const v = (body.value && typeof body.value === 'object' ? body.value : {}) as Record<string, unknown>;
    return {
        url,
        finalUrl: str(v.url) || str(body.url) || url,
        title: str(v.title),
        text: str(v.text).slice(0, IAB_FETCH_TEXT_MAX),
        ...(opts.html ? { html: str(v.html).slice(0, IAB_FETCH_HTML_MAX) } : {}),
    };
};

// ---------------------------------------------------------------------------
// Over HTTP: the page's text read out of its HTML (domino, the DOM turndown
// ships with), as innerText would lay it out: blocks on their own lines,
// what is never shown left out.
// ---------------------------------------------------------------------------

type DominoModule = { createWindow(html: string, address?: string): { document: Document } };
let domino: DominoModule | null = null;
const parseHtml = (html: string, url: string): Document => {
    domino ??= _require('@mixmark-io/domino') as DominoModule;
    return domino.createWindow(html, url).document;
};

const SKIP_TAGS = new Set([
    'SCRIPT',
    'STYLE',
    'NOSCRIPT',
    'TEMPLATE',
    'HEAD',
    'TITLE',
    'META',
    'LINK',
    'SVG',
    'CANVAS',
    'IFRAME',
    'OBJECT',
    'EMBED',
    'SELECT',
    'DATALIST',
]);
const BLOCK_TAGS = new Set([
    'ADDRESS',
    'ARTICLE',
    'ASIDE',
    'BLOCKQUOTE',
    'BODY',
    'CAPTION',
    'DD',
    'DETAILS',
    'DIALOG',
    'DIV',
    'DL',
    'DT',
    'FIELDSET',
    'FIGCAPTION',
    'FIGURE',
    'FOOTER',
    'FORM',
    'HEADER',
    'HGROUP',
    'HR',
    'LEGEND',
    'LI',
    'MAIN',
    'MENU',
    'NAV',
    'OL',
    'PRE',
    'SECTION',
    'SUMMARY',
    'TABLE',
    'TBODY',
    'TFOOT',
    'THEAD',
    'TR',
    'UL',
]);
// innerText's two-line break around a paragraph and a heading.
const PARAGRAPH_TAGS = new Set(['P', 'H1', 'H2', 'H3', 'H4', 'H5', 'H6']);

const isHidden = (el: Element): boolean =>
    el.hasAttribute('hidden') ||
    /(^|;)\s*display\s*:\s*none/i.test(el.getAttribute('style') ?? '') ||
    (el.tagName === 'INPUT' && (el.getAttribute('type') ?? '').toLowerCase() === 'hidden');

/** The visible text of root, laid out roughly as innerText does. */
export const visibleText = (root: Node | null | undefined): string => {
    if (!root) return '';
    let out = '';
    let pending = 0; // line breaks owed before the next text
    const breakLine = (n: number) => {
        pending = Math.max(pending, n);
    };
    const emit = (s: string) => {
        if (!s) return;
        if (pending > 0) {
            if (out) out = out.replace(/[ \t]+$/, '') + '\n'.repeat(pending);
            pending = 0;
        }
        out += s;
    };
    const walk = (node: Node, pre: boolean) => {
        for (let c = node.firstChild; c; c = c.nextSibling) {
            if (c.nodeType === 3) {
                const raw = c.nodeValue ?? '';
                if (pre) emit(raw);
                else {
                    let s = raw.replace(/\s+/g, ' ');
                    if (s === ' ' || (s.startsWith(' ') && (out === '' || pending > 0 || /\s$/.test(out)))) s = s.trimStart();
                    if (s) emit(s);
                    else if (raw && out && pending === 0 && !/\s$/.test(out)) out += ' ';
                }
                continue;
            }
            if (c.nodeType !== 1) continue;
            const el = c as Element;
            const tag = el.tagName.toUpperCase();
            if (SKIP_TAGS.has(tag) || isHidden(el)) continue;
            if (tag === 'BR') {
                out = out.replace(/[ \t]+$/, '');
                if (pending > 0) emit('');
                out += '\n';
                continue;
            }
            if (tag === 'TD' || tag === 'TH') {
                if (el.previousElementSibling) emit('\t');
                walk(el, pre);
                continue;
            }
            const block = BLOCK_TAGS.has(tag) ? 1 : PARAGRAPH_TAGS.has(tag) ? 2 : 0;
            if (block) breakLine(block);
            walk(el, pre || tag === 'PRE' || tag === 'TEXTAREA');
            if (block) breakLine(block);
        }
    };
    walk(root, false);
    return out
        .split('\n')
        .map(l => l.replace(/[ \t]+$/, ''))
        .join('\n')
        .replace(/\n{3,}/g, '\n\n')
        .trim();
};

/** The charset the response names, else the one its HTML declares near the top. */
const charsetOf = (contentType: string, head: Uint8Array): string => {
    const fromHeader = /charset\s*=\s*["']?([\w.:-]+)/i.exec(contentType)?.[1];
    if (fromHeader) return fromHeader;
    const sniff = new TextDecoder('latin1').decode(head.subarray(0, 4096));
    return /<meta[^>]+charset\s*=\s*["']?([\w.:-]+)/i.exec(sniff)?.[1] ?? 'utf-8';
};

const decode = (bytes: Uint8Array, charset: string): string => {
    try {
        return new TextDecoder(charset).decode(bytes);
    } catch {
        return new TextDecoder('utf-8').decode(bytes);
    }
};

/** A fetch error with its cause: undici's "fetch failed" alone says nothing. */
const fetchErrorMessage = (e: unknown, timeoutMs: number): string => {
    if (e instanceof Error) {
        if (e.name === 'TimeoutError' || e.name === 'AbortError') return `The page did not load in ${Math.round(timeoutMs / 1000)}s.`;
        const cause = (e as { cause?: unknown }).cause;
        const why = cause instanceof Error ? cause.message : typeof cause === 'string' ? cause : '';
        return why && !e.message.includes(why) ? `${e.message}: ${why}` : e.message;
    }
    return String(e);
};

export interface IabFetchHttpDeps {
    fetch?: typeof fetch;
    /** The Cookie header for url (the tool cookie jar: the in-app browser's default sign-ins). */
    cookieFor?: (url: string) => string;
}

/** url over plain HTTP, its text read out of the HTML. */
export const fetchUrlOverHttp = async (url: string, opts: IabFetchOptions = {}, deps: IabFetchHttpDeps = {}): Promise<IabFetchResult> => {
    const doFetch = deps.fetch ?? networkFetch;
    const defaultEnv = !opts.env || opts.env.trim().toLowerCase() === 'default';
    const cookie = defaultEnv ? (deps.cookieFor ?? ((u: string) => toolCookieJar.headerFor(u)))(url) : '';
    const timeoutMs = clampMs(opts.timeoutMs, DEFAULT_TIMEOUT_MS, 10 * 60_000);
    try {
        const response = await doFetch(url, {
            headers: {
                'User-Agent': TOOL_BROWSER_USER_AGENT,
                Accept: 'text/html,application/xhtml+xml,application/xml;q=0.9,text/plain;q=0.8,*/*;q=0.5',
                'Accept-Language': 'en-US,en;q=0.9',
                ...(cookie ? { Cookie: cookie } : {}),
            },
            redirect: 'follow',
            signal: AbortSignal.timeout(timeoutMs),
        });
        const finalUrl = response.url || url;
        const contentType = response.headers.get('content-type') ?? '';
        const ct = contentType.toLowerCase();
        const isHtml = ct === '' || ct.includes('html');
        const isText = isHtml || ct.startsWith('text/') || ct.includes('json') || ct.includes('xml') || ct.includes('javascript');
        if (!isText) {
            await response.body?.cancel().catch(() => undefined);
            return { url, error: `Not a page with text (${contentType.split(';')[0].trim()}).` };
        }
        const buf = new Uint8Array(await response.arrayBuffer());
        const bytes = buf.byteLength > HTTP_MAX_BYTES ? buf.subarray(0, HTTP_MAX_BYTES) : buf;
        const source = decode(bytes, charsetOf(contentType, bytes));
        if (!isHtml) {
            return { url, finalUrl, title: '', text: source.slice(0, IAB_FETCH_TEXT_MAX), ...(opts.html ? { html: source.slice(0, IAB_FETCH_HTML_MAX) } : {}) };
        }
        const doc = parseHtml(source, finalUrl);
        return {
            url,
            finalUrl,
            title: (doc.title ?? '').trim(),
            text: visibleText(doc.body ?? doc.documentElement).slice(0, IAB_FETCH_TEXT_MAX),
            ...(opts.html ? { html: source.slice(0, IAB_FETCH_HTML_MAX) } : {}),
        };
    } catch (e) {
        return { url, error: fetchErrorMessage(e, timeoutMs) };
    }
};

/** Runs fn over items, at most limit at once, results in order. */
const mapLimit = async <T, R>(items: T[], limit: number, fn: (item: T) => Promise<R>): Promise<R[]> => {
    const out: R[] = new Array(items.length);
    let next = 0;
    const worker = async () => {
        while (next < items.length) {
            const i = next++;
            out[i] = await fn(items[i]);
        }
    };
    await Promise.all(Array.from({ length: Math.min(limit, items.length) }, worker));
    return out;
};

export interface IabFetchDeps {
    host: NativeIabHost;
    http?: (url: string, opts: IabFetchOptions) => Promise<IabFetchResult>;
}

/** POST /api/iab/fetch without Electron: the app's hidden web views, else HTTP. */
export const fetchUrlsHeadless = async (urls: unknown[], opts: IabFetchOptions, deps: IabFetchDeps): Promise<IabFetchResult[]> => {
    const http = deps.http ?? ((url: string, o: IabFetchOptions) => fetchUrlOverHttp(url, o));
    const env = opts.env || (deps.host.isConnected() ? boundEnvOf(deps.host, opts.workspaceId) : undefined);
    return mapLimit(urls, PARALLEL, async raw => {
        const url = typeof raw === 'string' ? raw.trim() : String(raw);
        let parsed: URL;
        try {
            parsed = new URL(url);
        } catch {
            return { url, error: `Invalid URL: ${url}` };
        }
        if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:')
            return { url, error: `Only http and https URLs can be fetched (got ${parsed.protocol}).` };
        if (deps.host.isConnected()) {
            const result = resultFromHost(url, await deps.host.request('scrape', iabFetchHostRequest(url, opts, env)), opts);
            if (result) return result;
        }
        return http(url, { ...opts, env });
    });
};
