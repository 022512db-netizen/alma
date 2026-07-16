import { app, BrowserWindow, session } from 'electron';
import { readFileSync } from 'node:fs';
import { createRequire } from 'node:module';
import { applyProxyToSession, setupProxyAuth, TOOL_BROWSER_PARTITION, TOOL_BROWSER_USER_AGENT } from '../network';
import { toolHooksContext } from './toolHooks';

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
// All browser windows now share defaultSession for cookie consistency
const MAX_NAV_TIMEOUT_MS = 30_000;
const MAX_MARKDOWN_CHARS = 60_000;
const MAX_SCREENSHOT_WIDTH = 1024;

const ANTI_DETECTION_SCRIPT = `
    Object.defineProperty(navigator, 'webdriver', {
        get: () => undefined,
        configurable: true
    });
    if (!window.chrome) {
        window.chrome = {
            runtime: {},
            loadTimes: function() {},
            csi: function() {},
            app: {}
        };
    }
    const originalQuery = window.navigator.permissions?.query?.bind(window.navigator.permissions);
    if (originalQuery) {
        window.navigator.permissions.query = (parameters) => {
            if (parameters.name === 'notifications') {
                return Promise.resolve({ state: Notification.permission });
            }
            return originalQuery(parameters);
        };
    }
    delete navigator.__proto__.webdriver;
`;

let readabilityBundle: string | null = null;
const getReadabilityBundle = (): string => {
    if (readabilityBundle) return readabilityBundle;
    const readabilityPath = _require.resolve('@mozilla/readability/Readability.js');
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
 * Wait for page to be fully loaded by tracking network requests and DOM stability.
 * Reuses the proven pattern from webFetch.ts.
 */
const waitForPageLoad = (win: BrowserWindow, maxWaitMs = 15_000): Promise<void> => {
    return new Promise(resolve => {
        const startTime = Date.now();
        const networkIdleThreshold = 2000;
        const domStableThreshold = 1500;
        const checkInterval = 300;

        let pendingRequests = 0;
        let lastNetworkActivity = Date.now();
        let lastDomSize = 0;
        let domStableSince = 0;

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

        const ses = win.webContents.session;
        ses.webRequest.onBeforeRequest({ urls: ['*://*/*'] }, onBeforeRequest);
        ses.webRequest.onCompleted({ urls: ['*://*/*'] }, onCompleted);
        ses.webRequest.onErrorOccurred({ urls: ['*://*/*'] }, onErrorOccurred);

        const cleanup = () => {
            ses.webRequest.onBeforeRequest({ urls: ['*://*/*'] }, null);
            ses.webRequest.onCompleted({ urls: ['*://*/*'] }, null);
            ses.webRequest.onErrorOccurred({ urls: ['*://*/*'] }, null);
        };

        const checkStability = async () => {
            if (Date.now() - startTime >= maxWaitMs) {
                cleanup();
                resolve();
                return;
            }

            try {
                const domSize = await win.webContents.executeJavaScript('document.body ? document.body.innerHTML.length : 0');
                const now = Date.now();
                const networkIdle = pendingRequests === 0 && now - lastNetworkActivity >= networkIdleThreshold;

                if (domSize === lastDomSize) {
                    if (domStableSince === 0) domStableSince = now;
                } else {
                    domStableSince = 0;
                    lastDomSize = domSize;
                }

                const domStable = domStableSince > 0 && now - domStableSince >= domStableThreshold;

                if (networkIdle && domStable) {
                    cleanup();
                    resolve();
                    return;
                }
            } catch {
                // Page might be navigating, continue waiting
            }

            setTimeout(checkStability, checkInterval);
        };

        setTimeout(checkStability, 500);
    });
};

class BrowserManager {
    // One hidden window PER thread, so two concurrent turns (or a subagent + its
    // parent) don't fight over the same window's navigation. Keyed by threadId;
    // ad-hoc/CLI calls with no thread context share a 'default' window.
    private windows = new Map<string, BrowserWindow>();

    /** The window key for the current tool-execution thread (or 'default'). */
    private currentKey(): string {
        return toolHooksContext.getContext()?.threadId || 'default';
    }

    async ensureWindow(): Promise<BrowserWindow> {
        if (process.env.ALMA_HEADLESS === '1') {
            throw new Error('Browser tools require Electron desktop mode. ' + 'They are not available in headless server mode.');
        }

        await app.whenReady();

        const key = this.currentKey();
        const existing = this.windows.get(key);
        if (existing && !existing.isDestroyed()) {
            return existing;
        }

        // Shared tool partition — inherits the sidebar browser's imported Chrome
        // logins and keeps traffic off the main app's defaultSession.
        const browserSession = session.fromPartition(TOOL_BROWSER_PARTITION);
        await applyProxyToSession(browserSession);

        // Create window off-screen so it doesn't disrupt the user's view
        const winW = 1280;
        const winH = 800;

        const win = new BrowserWindow({
            width: winW,
            height: winH,
            x: -winW - 100,
            y: -winH - 100,
            show: false,
            title: 'Alma Browser',
            webPreferences: {
                nodeIntegration: false,
                contextIsolation: true,
                session: browserSession,
            },
        });
        this.windows.set(key, win);

        setupProxyAuth(win.webContents);
        // Per-webContents UA spoof — scoped to this window, never leaks onto the
        // shared partition's user-facing sidebar browser.
        win.webContents.setUserAgent(TOOL_BROWSER_USER_AGENT);
        win.webContents.setAudioMuted(true);

        // Anti-detection on every navigation
        win.webContents.on('did-start-navigation', () => {
            if (!win.isDestroyed()) {
                win.webContents.executeJavaScript(ANTI_DETECTION_SCRIPT).catch(() => {});
            }
        });

        win.on('closed', () => {
            if (this.windows.get(key) === win) this.windows.delete(key);
        });

        return win;
    }

    isOpen(): boolean {
        const win = this.windows.get(this.currentKey());
        return win !== undefined && !win.isDestroyed();
    }

    private getWindowOrThrow(): BrowserWindow {
        const win = this.windows.get(this.currentKey());
        if (!win || win.isDestroyed()) {
            throw new Error('Browser window is not open. Use BrowserOpen first.');
        }
        return win;
    }

    async navigate(url: string): Promise<{ url: string; title: string }> {
        const win = await this.ensureWindow();

        const loadTimeout = setTimeout(() => {
            if (!win.isDestroyed()) win.webContents.stop();
        }, MAX_NAV_TIMEOUT_MS);

        try {
            await win.loadURL(url);
        } finally {
            clearTimeout(loadTimeout);
        }

        await waitForPageLoad(win);

        const title = await win.webContents.executeJavaScript('document.title');
        const currentUrl = win.webContents.getURL();
        return { url: currentUrl, title };
    }

    async click(selector: string): Promise<{ success: boolean; error?: string }> {
        const win = this.getWindowOrThrow();
        try {
            const result = await win.webContents.executeJavaScript(`
                (function() {
                    const el = document.querySelector(${JSON.stringify(selector)});
                    if (!el) return { success: false, error: 'Element not found: ' + ${JSON.stringify(selector)} };
                    el.scrollIntoView({ behavior: 'smooth', block: 'center' });
                    el.click();
                    return { success: true };
                })()
            `);
            await new Promise(r => setTimeout(r, 500));
            return result;
        } catch (e) {
            return { success: false, error: e instanceof Error ? e.message : String(e) };
        }
    }

    async type(selector: string, text: string, pressEnter = false): Promise<{ success: boolean; error?: string }> {
        const win = this.getWindowOrThrow();
        try {
            const result = await win.webContents.executeJavaScript(`
                (function() {
                    const el = document.querySelector(${JSON.stringify(selector)});
                    if (!el) return { success: false, error: 'Element not found: ' + ${JSON.stringify(selector)} };
                    el.focus();
                    el.value = ${JSON.stringify(text)};
                    el.dispatchEvent(new Event('input', { bubbles: true }));
                    el.dispatchEvent(new Event('change', { bubbles: true }));
                    return { success: true };
                })()
            `);
            if (pressEnter && result.success) {
                await win.webContents.executeJavaScript(`
                    document.querySelector(${JSON.stringify(selector)}).dispatchEvent(
                        new KeyboardEvent('keydown', { key: 'Enter', code: 'Enter', keyCode: 13, which: 13, bubbles: true })
                    );
                    document.querySelector(${JSON.stringify(selector)}).dispatchEvent(
                        new KeyboardEvent('keypress', { key: 'Enter', code: 'Enter', keyCode: 13, which: 13, bubbles: true })
                    );
                    document.querySelector(${JSON.stringify(selector)}).dispatchEvent(
                        new KeyboardEvent('keyup', { key: 'Enter', code: 'Enter', keyCode: 13, which: 13, bubbles: true })
                    );
                `);
                // Also submit the form if the element is inside one
                await win.webContents
                    .executeJavaScript(
                        `
                    (function() {
                        const el = document.querySelector(${JSON.stringify(selector)});
                        if (el && el.form) el.form.requestSubmit();
                    })()
                `
                    )
                    .catch(() => {});
            }
            await new Promise(r => setTimeout(r, 300));
            return result;
        } catch (e) {
            return { success: false, error: e instanceof Error ? e.message : String(e) };
        }
    }

    async screenshot(): Promise<{
        success: boolean;
        image_base64?: string;
        width?: number;
        height?: number;
        url?: string;
        title?: string;
        error?: string;
    }> {
        const win = this.getWindowOrThrow();
        try {
            const image = await win.webContents.capturePage();
            const size = image.getSize();

            let imageBuffer: Buffer;
            if (size.width > MAX_SCREENSHOT_WIDTH) {
                const ratio = MAX_SCREENSHOT_WIDTH / size.width;
                const resized = image.resize({
                    width: MAX_SCREENSHOT_WIDTH,
                    height: Math.round(size.height * ratio),
                });
                imageBuffer = resized.toJPEG(60);
            } else {
                imageBuffer = image.toJPEG(80);
            }

            const url = win.webContents.getURL();
            const title = await win.webContents.executeJavaScript('document.title');

            return {
                success: true,
                image_base64: imageBuffer.toString('base64'),
                width: size.width,
                height: size.height,
                url,
                title,
            };
        } catch (e) {
            return { success: false, error: e instanceof Error ? e.message : String(e) };
        }
    }

    async readContent(): Promise<{ url: string; title: string; markdown: string; truncated: boolean }> {
        const win = this.getWindowOrThrow();

        // Inject Readability on a cloned document to preserve the live DOM
        await win.webContents.executeJavaScript(getReadabilityBundle());

        const article = await win.webContents.executeJavaScript(`
            (function() {
                const Readability = window.Readability;
                if (typeof Readability !== 'function') return null;
                const reader = new Readability(document.cloneNode(true));
                const parsed = reader.parse();
                if (!parsed) return null;
                return { title: parsed.title, content: parsed.content };
            })()
        `);

        const html =
            article?.content ??
            (await win.webContents.executeJavaScript(`
                (function() {
                    const selectors = ['main', 'article', '[role="main"]', '.content', '#content', '.post', '.article'];
                    for (const sel of selectors) {
                        const el = document.querySelector(sel);
                        if (el && el.innerHTML.length > 500) return el.innerHTML;
                    }
                    return document.body ? document.body.innerHTML : '';
                })()
            `));

        const markdown = htmlToMarkdown(html);
        const truncated = markdown.length > MAX_MARKDOWN_CHARS;
        const sliced = truncated ? markdown.slice(0, MAX_MARKDOWN_CHARS) + '\n...' : markdown;
        const title = article?.title ?? (await win.webContents.executeJavaScript('document.title'));
        const url = win.webContents.getURL();

        return { url, title, markdown: sliced, truncated };
    }

    async goBack(): Promise<{ success: boolean; url: string; title: string }> {
        const win = this.getWindowOrThrow();
        if (!win.webContents.canGoBack()) {
            return { success: false, url: win.webContents.getURL(), title: await win.webContents.executeJavaScript('document.title') };
        }
        win.webContents.goBack();
        await waitForPageLoad(win);
        const url = win.webContents.getURL();
        const title = await win.webContents.executeJavaScript('document.title');
        return { success: true, url, title };
    }

    async goForward(): Promise<{ success: boolean; url: string; title: string }> {
        const win = this.getWindowOrThrow();
        if (!win.webContents.canGoForward()) {
            return { success: false, url: win.webContents.getURL(), title: await win.webContents.executeJavaScript('document.title') };
        }
        win.webContents.goForward();
        await waitForPageLoad(win);
        const url = win.webContents.getURL();
        const title = await win.webContents.executeJavaScript('document.title');
        return { success: true, url, title };
    }

    async reload(): Promise<{ url: string; title: string }> {
        const win = this.getWindowOrThrow();
        win.webContents.reload();
        await waitForPageLoad(win);
        const url = win.webContents.getURL();
        const title = await win.webContents.executeJavaScript('document.title');
        return { url, title };
    }

    async readDom(): Promise<{ url: string; title: string; elements: string }> {
        const win = this.getWindowOrThrow();
        const elements = await win.webContents.executeJavaScript(`
            (function() {
                const results = [];
                const interactiveSelectors = 'a, button, input, textarea, select, [role="button"], [role="link"], [role="tab"], [role="menuitem"], [onclick], [contenteditable="true"]';
                const els = document.querySelectorAll(interactiveSelectors);
                els.forEach((el, i) => {
                    if (i >= 200) return; // limit to 200 elements
                    const rect = el.getBoundingClientRect();
                    // Skip invisible elements
                    if (rect.width === 0 && rect.height === 0) return;
                    if (window.getComputedStyle(el).display === 'none') return;
                    if (window.getComputedStyle(el).visibility === 'hidden') return;

                    const tag = el.tagName.toLowerCase();
                    const entry = { tag };

                    if (el.id) entry.id = el.id;
                    if (el.name) entry.name = el.name;
                    if (el.type) entry.type = el.type;
                    if (el.className && typeof el.className === 'string') {
                        const cls = el.className.trim();
                        if (cls) entry.class = cls.length > 80 ? cls.slice(0, 80) + '...' : cls;
                    }
                    if (el.href) entry.href = el.href;
                    if (el.placeholder) entry.placeholder = el.placeholder;
                    if (el.getAttribute('aria-label')) entry.ariaLabel = el.getAttribute('aria-label');
                    if (el.getAttribute('role')) entry.role = el.getAttribute('role');

                    const text = (el.textContent || '').trim();
                    if (text && text.length <= 80) entry.text = text;
                    else if (text) entry.text = text.slice(0, 80) + '...';

                    if (el.value !== undefined && el.value !== '') entry.value = String(el.value).slice(0, 80);
                    if (el.checked !== undefined) entry.checked = el.checked;
                    if (el.disabled) entry.disabled = true;

                    // Build a unique selector hint
                    if (el.id) {
                        entry.selector = '#' + el.id;
                    } else if (el.name) {
                        entry.selector = tag + '[name="' + el.name + '"]';
                    } else if (el.getAttribute('aria-label')) {
                        entry.selector = tag + '[aria-label="' + el.getAttribute('aria-label') + '"]';
                    }

                    results.push(entry);
                });
                return JSON.stringify(results, null, 2);
            })()
        `);
        const url = win.webContents.getURL();
        const title = await win.webContents.executeJavaScript('document.title');
        return { url, title, elements };
    }

    async evaluate(code: string): Promise<{ result: string; error?: string }> {
        const win = this.getWindowOrThrow();
        try {
            const result = await win.webContents.executeJavaScript(code);
            return { result: typeof result === 'string' ? result : JSON.stringify(result, null, 2) };
        } catch (e) {
            return { result: '', error: e instanceof Error ? e.message : String(e) };
        }
    }

    close(): void {
        const key = this.currentKey();
        const win = this.windows.get(key);
        if (win && !win.isDestroyed()) {
            win.destroy();
        }
        this.windows.delete(key);
    }
}

export const browserManager = new BrowserManager();
