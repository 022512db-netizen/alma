import { tool, zodSchema } from 'ai';
import { BrowserWindow, session } from 'electron';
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
const MAX_VISIT_TIMEOUT_MS = 20_000;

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

/**
 * Create a BrowserWindow for fetching web content
 * Uses the default session to share cookies with the debug window for authenticated content.
 */
const createFetchWindow = (): BrowserWindow => {
    const fetchWindow = new BrowserWindow({
        width: 1280,
        height: 800,
        // DEBUG: Show window for debugging - remove this later
        show: true,
        title: 'WebFetch (Debug)',
        webPreferences: {
            nodeIntegration: false,
            contextIsolation: true,
            session: session.defaultSession, // Explicitly use default session to share cookies
        },
    });

    // Mute audio
    fetchWindow.webContents.setAudioMuted(true);

    return fetchWindow;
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

/**
 * Wait for page to be fully loaded by tracking:
 * 1. Network requests via Electron's webRequest API
 * 2. DOM stability (no changes for a period)
 */
const waitForPageLoad = async (window: BrowserWindow, maxWaitMs: number = 20000): Promise<void> => {
    return new Promise(resolve => {
        const startTime = Date.now();
        const networkIdleThreshold = 2000; // No network activity for 2 seconds
        const domStableThreshold = 1500; // DOM must be stable for 1.5 seconds
        const checkInterval = 300;

        let pendingRequests = 0;
        let lastNetworkActivity = Date.now();
        let lastDomSize = 0;
        let domStableSince = 0;

        // Track network requests using Electron's webRequest API
        const onBeforeRequest = () => {
            pendingRequests++;
            lastNetworkActivity = Date.now();
        };

        const onCompleted = () => {
            pendingRequests = Math.max(0, pendingRequests - 1);
            lastNetworkActivity = Date.now();
        };

        const onErrorOccurred = () => {
            pendingRequests = Math.max(0, pendingRequests - 1);
            lastNetworkActivity = Date.now();
        };

        // Register listeners
        const ses = window.webContents.session;
        ses.webRequest.onBeforeRequest({ urls: ['*://*/*'] }, onBeforeRequest);
        ses.webRequest.onCompleted({ urls: ['*://*/*'] }, onCompleted);
        ses.webRequest.onErrorOccurred({ urls: ['*://*/*'] }, onErrorOccurred);

        const cleanup = () => {
            // Remove listeners by setting null handlers
            ses.webRequest.onBeforeRequest({ urls: ['*://*/*'] }, null);
            ses.webRequest.onCompleted({ urls: ['*://*/*'] }, null);
            ses.webRequest.onErrorOccurred({ urls: ['*://*/*'] }, null);
        };

        const checkStability = async () => {
            // Timeout check
            if (Date.now() - startTime >= maxWaitMs) {
                console.log('[WebFetch] Max wait time reached, proceeding anyway');
                cleanup();
                resolve();
                return;
            }

            try {
                // Check DOM size
                const domSize = await window.webContents.executeJavaScript('document.body ? document.body.innerHTML.length : 0');

                const now = Date.now();
                const networkIdle = pendingRequests === 0 && now - lastNetworkActivity >= networkIdleThreshold;

                // Check DOM stability
                if (domSize === lastDomSize) {
                    if (domStableSince === 0) {
                        domStableSince = now;
                    }
                } else {
                    domStableSince = 0;
                    lastDomSize = domSize;
                }

                const domStable = domStableSince > 0 && now - domStableSince >= domStableThreshold;

                // Both network idle and DOM stable
                if (networkIdle && domStable) {
                    console.log(`[WebFetch] Page loaded and stable (DOM size: ${domSize}, waited: ${now - startTime}ms)`);
                    cleanup();
                    resolve();
                    return;
                }
            } catch {
                // Page might be navigating, continue waiting
            }

            setTimeout(checkStability, checkInterval);
        };

        // Start checking after initial delay to let page start loading
        setTimeout(checkStability, 500);
    });
};

const fetchWithElectron = async (url: string): Promise<{ html: string; contentType: string | null }> => {
    const window = createFetchWindow();

    try {
        // Load URL with timeout
        const loadTimeout = setTimeout(() => {
            window.webContents.stop();
        }, MAX_VISIT_TIMEOUT_MS);

        try {
            await window.loadURL(url);
        } catch (error) {
            console.error('[WebFetch] Failed to load URL:', error);
            throw error;
        } finally {
            clearTimeout(loadTimeout);
        }

        // Wait for page to be fully loaded (dynamic content, network idle, DOM stable)
        await waitForPageLoad(window);

        // Debug: log page info
        const pageInfo = await window.webContents.executeJavaScript(`
            (function() {
                return {
                    url: window.location.href,
                    title: document.title,
                    bodyLength: document.body ? document.body.innerHTML.length : 0,
                    textLength: document.body ? document.body.innerText.length : 0,
                };
            })()
        `);
        console.log('[WebFetch] Page info:', pageInfo);

        // Remove unwanted elements
        await window.webContents.executeJavaScript(`
            (function() {
                const selectors = ${JSON.stringify(SELECTORS_TO_REMOVE)};
                selectors.forEach(selector => {
                    document.querySelectorAll(selector).forEach(el => el.remove());
                });
            })()
        `);

        // Inject Readability and extract article
        await window.webContents.executeJavaScript(getReadabilityBundle());

        const article = await window.webContents.executeJavaScript(`
            (function() {
                const Readability = window.Readability;
                if (typeof Readability !== 'function') return null;
                const reader = new Readability(document.cloneNode(true));
                const parsed = reader.parse();
                if (!parsed) return null;
                return {
                    title: parsed.title,
                    content: parsed.content,
                    textContent: parsed.textContent,
                    contentLength: parsed.content ? parsed.content.length : 0,
                };
            })()
        `);

        console.log('[WebFetch] Readability result:', article ? { title: article.title, contentLength: article.contentLength } : 'null');

        // Try site-specific extraction first, then Readability, then fallback
        let html: string;

        // Site-specific content extraction
        const siteSpecificContent = await window.webContents.executeJavaScript(`
            (function() {
                const url = window.location.href;

                // Xiaohongshu (小红书)
                if (url.includes('xiaohongshu.com')) {
                    console.log('[WebFetch XHS] Detected xiaohongshu URL');

                    // Debug: log what elements we can find
                    const noteContainer = document.querySelector('.note-content');
                    const detailTitle = document.querySelector('#detail-title');
                    const detailDesc = document.querySelector('#detail-desc');
                    const noteText = document.querySelector('.note-text');

                    console.log('[WebFetch XHS] Elements found:', {
                        noteContainer: noteContainer ? noteContainer.innerHTML.substring(0, 200) : null,
                        detailTitle: detailTitle ? detailTitle.innerText : null,
                        detailDesc: detailDesc ? detailDesc.innerHTML.substring(0, 200) : null,
                        noteText: noteText ? noteText.innerText.substring(0, 200) : null,
                    });

                    // Try to get content from various selectors
                    let content = '';

                    // Title
                    if (detailTitle) {
                        content += '# ' + detailTitle.innerText.trim() + '\\n\\n';
                    }

                    // Main text content - try multiple approaches
                    if (noteText && noteText.innerText.trim()) {
                        content += noteText.innerText.trim() + '\\n\\n';
                    } else if (detailDesc && detailDesc.innerText.trim()) {
                        content += detailDesc.innerText.trim() + '\\n\\n';
                    } else if (noteContainer && noteContainer.innerText.trim()) {
                        content += noteContainer.innerText.trim() + '\\n\\n';
                    }

                    // If still nothing, try getting all text from the page
                    if (content.length < 50) {
                        const mainContent = document.querySelector('.note-detail, .detail-content, [class*="note"], [class*="detail"]');
                        if (mainContent) {
                            content = mainContent.innerText.trim();
                        }
                    }

                    console.log('[WebFetch XHS] Extracted content length:', content.length);
                    if (content.length > 50) return content;
                }

                // Weibo
                if (url.includes('weibo.com') || url.includes('weibo.cn')) {
                    const weiboContent = document.querySelector('.Feed_body, .weibo-text, [node-type="feed_content"]');
                    if (weiboContent) return weiboContent.innerHTML;
                }

                // Zhihu
                if (url.includes('zhihu.com')) {
                    const zhihuContent = document.querySelector('.Post-RichText, .RichText, .QuestionRichText');
                    if (zhihuContent) return zhihuContent.innerHTML;
                }

                return null;
            })()
        `);

        if (siteSpecificContent && siteSpecificContent.length > 100) {
            console.log('[WebFetch] Using site-specific extraction, length:', siteSpecificContent.length);
            html = siteSpecificContent;
        } else if (article?.content) {
            html = article.content;
        } else {
            // Try to get main content area first, then fall back to body
            html = await window.webContents.executeJavaScript(`
                (function() {
                    // Try common content selectors
                    const selectors = ['main', 'article', '[role="main"]', '.content', '#content', '.post', '.article'];
                    for (const sel of selectors) {
                        const el = document.querySelector(sel);
                        if (el && el.innerHTML.length > 500) {
                            return el.innerHTML;
                        }
                    }
                    return document.body ? document.body.innerHTML : '';
                })()
            `);
            console.log('[WebFetch] Fallback content length:', html.length);
        }

        const contentType = 'text/html';

        return { html, contentType };
    } finally {
        window.destroy();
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
    description: 'Fetch a URL using hidden browser window to capture JS-rendered content, convert HTML to markdown, and return prompt-aligned highlights.',
    inputSchema: zodSchema(webFetchInputSchema),
    outputSchema: zodSchema(webFetchOutputSchema),
    execute: async ({ url, prompt, max_bytes }) => {
        let html: string;
        let contentType: string | null;

        try {
            // Try Electron BrowserWindow first to get JS-rendered content
            const result = await fetchWithElectron(url);
            html = result.html;
            contentType = result.contentType;
        } catch {
            // Fallback to simple fetch if Electron fails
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
