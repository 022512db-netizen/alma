import { app } from 'electron';
import { WebSocket } from 'ws';
import { createRequire } from 'node:module';
import { readFileSync, existsSync, mkdirSync, copyFileSync, writeFileSync, readdirSync } from 'node:fs';
import path from 'node:path';
import os from 'node:os';
import { randomBytes } from 'node:crypto';
import { execFile } from 'node:child_process';
import { databaseService } from '../database-sqlite';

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
const REQUEST_TIMEOUT_MS = 30_000;

let readabilityBundle: string | null = null;
const getReadabilityBundle = (): string => {
    if (readabilityBundle) return readabilityBundle;
    const readabilityPath = _require.resolve('@mozilla/readability/Readability.js');
    const source = readFileSync(readabilityPath, 'utf8');
    readabilityBundle = `(() => { const module = { exports: {} }; const exports = module.exports; ${source} window.Readability = module.exports || exports; })();`;
    return readabilityBundle;
};

const htmlToMarkdown = (html: string): string => {
    const markdown = turndown.turndown(html);
    return markdown
        .split('\n')
        .map((line: string) => line.trimEnd())
        .join('\n')
        .replace(/\n{3,}/g, '\n\n')
        .trim();
};

// --- Token management ---
let authToken: string | null = null;

interface ChromeTab {
    id: number;
    url: string;
    title: string;
    active: boolean;
    windowId: number;
}

interface PendingRequest {
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    resolve: (value: any) => void;
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    reject: (reason: any) => void;
    timer: ReturnType<typeof setTimeout>;
}

// eslint-disable-next-line @typescript-eslint/no-explicit-any
type CDPEventListener = (params: any) => void;

class ChromeRelayManager {
    private ws: WebSocket | null = null;
    private pendingRequests: Map<string, PendingRequest> = new Map();
    private requestIdCounter = 0;
    private cdpEventListeners: Map<string, Set<CDPEventListener>> = new Map();
    private attachedTabs: number[] = [];

    // -------------------------
    // WebSocket connection management
    // -------------------------

    handleConnection(ws: WebSocket): void {
        // If there is an existing connection, close it
        if (this.ws && this.ws.readyState === WebSocket.OPEN) {
            this.ws.close();
        }
        this.ws = ws;
        this.attachedTabs = [];
    }

    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    handleMessage(data: any): void {
        // Response to a pending request
        if (data.id && this.pendingRequests.has(data.id)) {
            const pending = this.pendingRequests.get(data.id)!;
            this.pendingRequests.delete(data.id);
            clearTimeout(pending.timer);

            if (data.error) {
                pending.reject(new Error(data.error.message || JSON.stringify(data.error)));
            } else {
                pending.resolve(data.result);
            }
            return;
        }

        // Status update from extension
        if (data.type === 'status' && Array.isArray(data.attachedTabs)) {
            this.attachedTabs = data.attachedTabs;
            return;
        }

        // Ping/pong
        if (data.type === 'ping') {
            if (this.ws && this.ws.readyState === WebSocket.OPEN) {
                this.ws.send(JSON.stringify({ type: 'pong' }));
            }
            return;
        }

        // CDP event forwarding
        if (data.type === 'cdp_event' && data.method) {
            const listeners = this.cdpEventListeners.get(data.method);
            if (listeners) {
                for (const listener of listeners) {
                    try {
                        listener(data.params);
                    } catch {
                        // Ignore listener errors
                    }
                }
            }
        }
    }

    handleDisconnect(): void {
        this.ws = null;
        this.attachedTabs = [];

        // Reject all pending requests
        for (const [id, pending] of this.pendingRequests) {
            clearTimeout(pending.timer);
            pending.reject(new Error('Chrome extension disconnected'));
            this.pendingRequests.delete(id);
        }
    }

    isConnected(): boolean {
        return this.ws !== null && this.ws.readyState === WebSocket.OPEN;
    }

    getAttachedTabs(): number[] {
        return this.attachedTabs;
    }

    // -------------------------
    // Request/response tracking
    // -------------------------

    private generateRequestId(): string {
        this.requestIdCounter++;
        return `req_${this.requestIdCounter}_${Date.now()}`;
    }

    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    sendRequest(method: string, params?: any): Promise<any> {
        return new Promise((resolve, reject) => {
            if (!this.ws || this.ws.readyState !== WebSocket.OPEN) {
                reject(new Error('Chrome extension is not connected'));
                return;
            }

            const id = this.generateRequestId();

            const timer = setTimeout(() => {
                this.pendingRequests.delete(id);
                reject(new Error(`Request timed out after ${REQUEST_TIMEOUT_MS}ms: ${method}`));
            }, REQUEST_TIMEOUT_MS);

            this.pendingRequests.set(id, { resolve, reject, timer });

            const message = JSON.stringify({ id, method, params: params || {} });
            this.ws.send(message);
        });
    }

    // -------------------------
    // Tab operations
    // -------------------------

    async listTabs(): Promise<ChromeTab[]> {
        return this.sendRequest('tabs.list');
    }

    async createTab(url?: string): Promise<ChromeTab> {
        return this.sendRequest('tabs.create', url ? { url } : {});
    }

    async navigate(tabId: number, url: string): Promise<{ url: string; title: string }> {
        return this.sendRequest('tabs.navigate', { tabId, url });
    }

    async screenshot(tabId?: number): Promise<{
        success: boolean;
        image_base64?: string;
        width?: number;
        height?: number;
        url?: string;
        title?: string;
        error?: string;
    }> {
        return this.sendRequest('tabs.screenshot', tabId !== undefined ? { tabId } : {});
    }

    // -------------------------
    // CDP passthrough
    // -------------------------

    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    async sendCDP(tabId: number, method: string, params?: any): Promise<any> {
        return this.sendRequest('cdp.send', { tabId, method, params: params || {} });
    }

    // -------------------------
    // CDP event forwarding
    // -------------------------

    onCDPEvent(method: string, listener: CDPEventListener): void {
        if (!this.cdpEventListeners.has(method)) {
            this.cdpEventListeners.set(method, new Set());
        }
        this.cdpEventListeners.get(method)!.add(listener);
    }

    offCDPEvent(method: string, listener: CDPEventListener): void {
        const listeners = this.cdpEventListeners.get(method);
        if (listeners) {
            listeners.delete(listener);
            if (listeners.size === 0) {
                this.cdpEventListeners.delete(method);
            }
        }
    }

    // -------------------------
    // High-level operations
    // -------------------------

    async click(tabId: number, selector: string): Promise<{ success: boolean; error?: string }> {
        try {
            const result = await this.sendCDP(tabId, 'Runtime.evaluate', {
                expression: `(function() {
                    const el = document.querySelector(${JSON.stringify(selector)});
                    if (!el) return { success: false, error: 'Element not found: ' + ${JSON.stringify(selector)} };
                    el.scrollIntoView({ behavior: 'smooth', block: 'center' });
                    el.click();
                    return { success: true };
                })()`,
                returnByValue: true,
            });
            return result?.result?.value ?? { success: false, error: 'No result from evaluate' };
        } catch (e) {
            return { success: false, error: e instanceof Error ? e.message : String(e) };
        }
    }

    async type(tabId: number, selector: string, text: string, pressEnter = false): Promise<{ success: boolean; error?: string }> {
        try {
            // Step 1: Focus the element and detect if it's contenteditable
            const focusResult = await this.sendCDP(tabId, 'Runtime.evaluate', {
                expression: `(function() {
                    const el = document.querySelector(${JSON.stringify(selector)});
                    if (!el) return { success: false, error: 'Element not found: ' + ${JSON.stringify(selector)} };
                    el.focus();
                    el.scrollIntoView({ behavior: 'smooth', block: 'center' });
                    const isContentEditable = el.isContentEditable || el.getAttribute('contenteditable') === 'true' || el.getAttribute('role') === 'textbox';
                    const isInput = el.tagName === 'INPUT' || el.tagName === 'TEXTAREA';
                    return { success: true, isContentEditable, isInput };
                })()`,
                returnByValue: true,
            });

            const focusEval = focusResult?.result?.value ?? { success: false, error: 'No result from focus' };
            if (!focusEval.success) return focusEval;

            if (focusEval.isContentEditable) {
                // For contenteditable elements (React apps like Twitter/X):
                // Use CDP Input.insertText which triggers proper input events
                // that React's synthetic event system can pick up
                await this.sendCDP(tabId, 'Input.insertText', { text });
            } else {
                // For regular input/textarea elements: set value + dispatch events
                const result = await this.sendCDP(tabId, 'Runtime.evaluate', {
                    expression: `(function() {
                        const el = document.querySelector(${JSON.stringify(selector)});
                        if (!el) return { success: false, error: 'Element not found' };
                        // Use native setter to bypass React's controlled component override
                        const nativeSetter = Object.getOwnPropertyDescriptor(
                            el.tagName === 'TEXTAREA' ? HTMLTextAreaElement.prototype : HTMLInputElement.prototype,
                            'value'
                        )?.set;
                        if (nativeSetter) {
                            nativeSetter.call(el, ${JSON.stringify(text)});
                        } else {
                            el.value = ${JSON.stringify(text)};
                        }
                        el.dispatchEvent(new Event('input', { bubbles: true }));
                        el.dispatchEvent(new Event('change', { bubbles: true }));
                        return { success: true };
                    })()`,
                    returnByValue: true,
                });
                const inputResult = result?.result?.value ?? { success: false, error: 'No result' };
                if (!inputResult.success) return inputResult;
            }

            if (pressEnter) {
                // Send Enter key via CDP Input.dispatchKeyEvent
                await this.sendCDP(tabId, 'Input.dispatchKeyEvent', {
                    type: 'keyDown',
                    key: 'Enter',
                    code: 'Enter',
                    windowsVirtualKeyCode: 13,
                    nativeVirtualKeyCode: 13,
                });
                await this.sendCDP(tabId, 'Input.dispatchKeyEvent', {
                    type: 'keyUp',
                    key: 'Enter',
                    code: 'Enter',
                    windowsVirtualKeyCode: 13,
                    nativeVirtualKeyCode: 13,
                });
            }

            return { success: true };
        } catch (e) {
            return { success: false, error: e instanceof Error ? e.message : String(e) };
        }
    }

    async readContent(tabId: number): Promise<{ url: string; title: string; markdown: string; truncated: boolean }> {
        // Inject Readability bundle
        await this.sendCDP(tabId, 'Runtime.evaluate', {
            expression: getReadabilityBundle(),
            returnByValue: true,
        });

        // Parse page with Readability
        const articleResult = await this.sendCDP(tabId, 'Runtime.evaluate', {
            expression: `(function() {
                const Readability = window.Readability;
                if (typeof Readability !== 'function') return null;
                const reader = new Readability(document.cloneNode(true));
                const parsed = reader.parse();
                if (!parsed) return null;
                return { title: parsed.title, content: parsed.content };
            })()`,
            returnByValue: true,
        });

        const article = articleResult?.result?.value ?? null;

        let html: string;
        if (article?.content) {
            html = article.content;
        } else {
            const fallbackResult = await this.sendCDP(tabId, 'Runtime.evaluate', {
                expression: `(function() {
                    const selectors = ['main', 'article', '[role="main"]', '.content', '#content', '.post', '.article'];
                    for (const sel of selectors) {
                        const el = document.querySelector(sel);
                        if (el && el.innerHTML.length > 500) return el.innerHTML;
                    }
                    return document.body ? document.body.innerHTML : '';
                })()`,
                returnByValue: true,
            });
            html = fallbackResult?.result?.value ?? '';
        }

        const markdown = htmlToMarkdown(html);
        const truncated = markdown.length > MAX_MARKDOWN_CHARS;
        const sliced = truncated ? markdown.slice(0, MAX_MARKDOWN_CHARS) + '\n...' : markdown;

        // Get title and URL
        const titleResult = await this.sendCDP(tabId, 'Runtime.evaluate', {
            expression: 'document.title',
            returnByValue: true,
        });
        const urlResult = await this.sendCDP(tabId, 'Runtime.evaluate', {
            expression: 'window.location.href',
            returnByValue: true,
        });

        const title = article?.title ?? titleResult?.result?.value ?? '';
        const url = urlResult?.result?.value ?? '';

        return { url, title, markdown: sliced, truncated };
    }

    async readDom(tabId: number): Promise<{ url: string; title: string; elements: string }> {
        const result = await this.sendCDP(tabId, 'Runtime.evaluate', {
            expression: `(function() {
                const results = [];
                const selectors = 'a, button, input, textarea, select, [role="button"], [role="link"], [role="tab"], [role="menuitem"], [role="option"], [role="switch"], [role="checkbox"], [role="radio"], [onclick], [tabindex]';
                const els = document.querySelectorAll(selectors);
                els.forEach((el, i) => {
                    if (i >= 200) return;
                    const rect = el.getBoundingClientRect();
                    if (rect.width === 0 || rect.height === 0) return;
                    const style = window.getComputedStyle(el);
                    if (style.display === 'none' || style.visibility === 'hidden') return;
                    const tag = el.tagName.toLowerCase();
                    const entry = { tag };
                    if (el.id) entry.id = el.id;
                    if (el.name) entry.name = el.name;
                    if (el.type) entry.type = el.type;
                    const text = (el.textContent || '').trim().substring(0, 100);
                    if (text) entry.text = text;
                    if (el.href) entry.href = el.href;
                    if (el.placeholder) entry.placeholder = el.placeholder;
                    const ariaLabel = el.getAttribute('aria-label');
                    if (ariaLabel) entry.ariaLabel = ariaLabel;
                    if (el.value !== undefined && el.value !== '') entry.value = el.value;
                    // Build selector hint
                    if (el.id) entry.selector = '#' + el.id;
                    else if (el.name) entry.selector = tag + '[name="' + el.name + '"]';
                    else if (ariaLabel) entry.selector = tag + '[aria-label="' + ariaLabel + '"]';
                    else entry.selector = tag + ':nth-of-type(' + (Array.from(el.parentNode.children).filter(c => c.tagName === el.tagName).indexOf(el) + 1) + ')';
                    results.push(entry);
                });
                return JSON.stringify(results, null, 2);
            })()`,
            returnByValue: true,
        });

        const elements = result?.result?.value ?? '[]';

        const titleResult = await this.sendCDP(tabId, 'Runtime.evaluate', {
            expression: 'document.title',
            returnByValue: true,
        });
        const urlResult = await this.sendCDP(tabId, 'Runtime.evaluate', {
            expression: 'window.location.href',
            returnByValue: true,
        });

        const title = titleResult?.result?.value ?? '';
        const url = urlResult?.result?.value ?? '';

        return { url, title, elements };
    }

    async evaluate(tabId: number, code: string): Promise<{ result: string; error?: string }> {
        try {
            const evalResult = await this.sendCDP(tabId, 'Runtime.evaluate', {
                expression: code,
                returnByValue: true,
            });

            if (evalResult?.exceptionDetails) {
                const errorText = evalResult.exceptionDetails.exception?.description || evalResult.exceptionDetails.text || 'Unknown evaluation error';
                return { result: '', error: errorText };
            }

            const value = evalResult?.result?.value;
            const resultStr = typeof value === 'string' ? value : JSON.stringify(value, null, 2);
            return { result: resultStr ?? '' };
        } catch (e) {
            return { result: '', error: e instanceof Error ? e.message : String(e) };
        }
    }

    async scroll(tabId: number, direction: 'up' | 'down', amount = 500): Promise<{ success: boolean }> {
        const pixels = direction === 'up' ? -amount : amount;
        await this.sendCDP(tabId, 'Runtime.evaluate', {
            expression: `window.scrollBy(0, ${pixels})`,
            returnByValue: true,
        });
        return { success: true };
    }

    async goBack(tabId: number): Promise<{ success: boolean }> {
        await this.sendCDP(tabId, 'Runtime.evaluate', {
            expression: 'history.back()',
            returnByValue: true,
        });
        return { success: true };
    }

    async goForward(tabId: number): Promise<{ success: boolean }> {
        await this.sendCDP(tabId, 'Runtime.evaluate', {
            expression: 'history.forward()',
            returnByValue: true,
        });
        return { success: true };
    }

    // -------------------------
    // Token management
    // -------------------------

    generateToken(): string {
        authToken = randomBytes(32).toString('hex');
        this.persistToken(authToken);
        return authToken;
    }

    validateToken(token: string): boolean {
        if (!authToken) {
            this.loadToken();
        }
        if (!authToken) return false;
        return token === authToken;
    }

    getToken(): string {
        if (!authToken) {
            this.loadToken();
        }
        if (!authToken) {
            this.generateToken();
        }
        return authToken!;
    }

    private loadToken(): void {
        try {
            const settings = databaseService.getSettings();
            if (settings) {
                const data = JSON.parse(settings.settingsData);
                if (data.chromeRelayAuthToken) {
                    authToken = data.chromeRelayAuthToken;
                }
            }
        } catch {
            // Ignore errors during load
        }
    }

    private persistToken(token: string): void {
        try {
            const settings = databaseService.getSettings();
            const data = settings ? JSON.parse(settings.settingsData) : {};
            data.chromeRelayAuthToken = token;
            databaseService.saveSettings(JSON.stringify(data));
        } catch {
            // Ignore errors during persist
        }
    }

    // -------------------------
    // Extension path management
    // -------------------------

    private getBundledExtensionPath(): string {
        if (app.isPackaged) {
            return path.join(process.resourcesPath, 'chrome-extension');
        }
        // In dev mode, __dirname is out/main/ (compiled output), but source files
        // are at electron/chrome-extension/ relative to the project root.
        const candidates = [path.join(app.getAppPath(), 'electron', 'chrome-extension'), path.join(app.getAppPath(), '..', 'electron', 'chrome-extension')];
        for (const candidate of candidates) {
            if (existsSync(path.join(candidate, 'manifest.json'))) {
                return candidate;
            }
        }
        return candidates[0];
    }

    private getStablePath(): string {
        return path.join(os.homedir(), 'alma', 'chrome-extension');
    }

    getExtensionPath(): string {
        // Always return the user-friendly stable path (~/.alma/chrome-extension/)
        // Auto-copy from bundled path if not yet copied
        const stablePath = this.getStablePath();
        if (!existsSync(path.join(stablePath, 'manifest.json'))) {
            this.copyExtensionToStablePath(23001);
        }
        return stablePath;
    }

    copyExtensionToStablePath(port: number): string {
        const stablePath = this.getStablePath();

        // Ensure target directory exists
        mkdirSync(stablePath, { recursive: true });

        const sourcePath = this.getBundledExtensionPath();

        if (existsSync(sourcePath)) {
            // Copy all files from source to stable path
            const copyRecursive = (src: string, dest: string): void => {
                if (!existsSync(dest)) {
                    mkdirSync(dest, { recursive: true });
                }
                const entries = readdirSync(src, { withFileTypes: true });
                for (const entry of entries) {
                    const srcPath = path.join(src, entry.name);
                    const destPath = path.join(dest, entry.name);
                    if (entry.isDirectory()) {
                        copyRecursive(srcPath, destPath);
                    } else {
                        copyFileSync(srcPath, destPath);
                    }
                }
            };
            copyRecursive(sourcePath, stablePath);
        }

        // Write config.json with connection details
        const config = {
            port,
            token: this.getToken(),
        };
        writeFileSync(path.join(stablePath, 'config.json'), JSON.stringify(config, null, 2));

        return stablePath;
    }

    launchChromeWithExtension(): Promise<void> {
        return new Promise((resolve, reject) => {
            const extensionPath = this.copyExtensionToStablePath(23001);

            let chromePath: string | null = null;

            if (process.platform === 'darwin') {
                const candidates = [
                    '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
                    '/Applications/Google Chrome Canary.app/Contents/MacOS/Google Chrome Canary',
                    path.join(os.homedir(), 'Applications', 'Google Chrome.app', 'Contents', 'MacOS', 'Google Chrome'),
                ];
                for (const candidate of candidates) {
                    if (existsSync(candidate)) {
                        chromePath = candidate;
                        break;
                    }
                }
            } else if (process.platform === 'win32') {
                const candidates = [
                    path.join(process.env['PROGRAMFILES'] || 'C:\\Program Files', 'Google', 'Chrome', 'Application', 'chrome.exe'),
                    path.join(process.env['PROGRAMFILES(X86)'] || 'C:\\Program Files (x86)', 'Google', 'Chrome', 'Application', 'chrome.exe'),
                    path.join(process.env['LOCALAPPDATA'] || '', 'Google', 'Chrome', 'Application', 'chrome.exe'),
                ];
                for (const candidate of candidates) {
                    if (existsSync(candidate)) {
                        chromePath = candidate;
                        break;
                    }
                }
            } else {
                // Linux
                const candidates = [
                    '/usr/bin/google-chrome',
                    '/usr/bin/google-chrome-stable',
                    '/usr/bin/chromium',
                    '/usr/bin/chromium-browser',
                    '/snap/bin/chromium',
                ];
                for (const candidate of candidates) {
                    if (existsSync(candidate)) {
                        chromePath = candidate;
                        break;
                    }
                }
            }

            if (!chromePath) {
                reject(new Error('Could not find Chrome installation'));
                return;
            }

            const args = [`--load-extension=${extensionPath}`];

            // Use spawn-like behavior: resolve immediately since Chrome runs independently
            const child = execFile(chromePath, args, () => {
                // Chrome process exited - nothing to do
            });
            child.unref?.();

            // Resolve immediately since Chrome will run independently
            resolve();
        });
    }
}

export const chromeRelayManager = new ChromeRelayManager();
