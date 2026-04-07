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
                const msg = typeof data.error === 'string' ? data.error : data.error.message || JSON.stringify(data.error);
                pending.reject(new Error(msg));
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

    async readDom(tabId: number, filter: 'all' | 'interactive' = 'interactive'): Promise<{ url: string; title: string; elements: string }> {
        // Use CDP Accessibility.getFullAXTree for a compact, token-efficient DOM representation
        // Inspired by actionbook/pinchtab approach
        const SKIP_ROLES = new Set(['none', 'generic', 'InlineTextBox', 'ignored']);
        const INTERACTIVE_ROLES = new Set([
            'button',
            'link',
            'textbox',
            'searchbox',
            'combobox',
            'listbox',
            'option',
            'checkbox',
            'radio',
            'switch',
            'slider',
            'spinbutton',
            'menuitem',
            'menuitemcheckbox',
            'menuitemradio',
            'tab',
            'treeitem',
        ]);
        const STRUCTURAL_ROLES = new Set([
            'generic',
            'group',
            'list',
            'table',
            'row',
            'rowgroup',
            'grid',
            'treegrid',
            'menu',
            'menubar',
            'toolbar',
            'tablist',
            'tree',
            'directory',
            'document',
            'application',
            'presentation',
            'none',
        ]);

        try {
            const axTree = await this.sendCDP(tabId, 'Accessibility.getFullAXTree', {});
            const nodes = axTree?.nodes || [];

            // Build parent→depth map
            const parentMap = new Map<string, string>();
            for (const node of nodes) {
                const nid = node.nodeId;
                if (node.childIds) {
                    for (const cid of node.childIds) {
                        parentMap.set(cid, nid);
                    }
                }
            }
            const depthCache = new Map<string, number>();
            const getDepth = (nodeId: string): number => {
                if (depthCache.has(nodeId)) return depthCache.get(nodeId)!;
                const parent = parentMap.get(nodeId);
                const d = parent ? getDepth(parent) + 1 : 0;
                depthCache.set(nodeId, d);
                return d;
            };

            // Extract and format nodes
            type A11yEntry = {
                ref: string;
                role: string;
                name: string;
                value?: string;
                depth: number;
                focused?: boolean;
                disabled?: boolean;
                backendNodeId: number;
            };
            const entries: A11yEntry[] = [];
            let refCounter = 0;

            for (const node of nodes) {
                if (node.ignored?.value) continue;
                const role = node.role?.value || '';
                const name = node.name?.value || '';
                if (SKIP_ROLES.has(role)) continue;
                if (role === 'StaticText' && !name) continue;
                if (filter === 'interactive' && !INTERACTIVE_ROLES.has(role)) continue;

                const depth = getDepth(node.nodeId || '');
                if (depth > 15) continue; // Safety depth limit

                const backendNodeId = node.backendDOMNodeId || 0;
                const value = node.value?.value;
                let focused = false;
                let disabled = false;
                if (node.properties) {
                    for (const prop of node.properties) {
                        if (prop.name === 'focused') focused = !!prop.value?.value;
                        if (prop.name === 'disabled') disabled = !!prop.value?.value;
                    }
                }

                entries.push({
                    ref: `e${refCounter++}`,
                    role,
                    name,
                    value: value || undefined,
                    depth,
                    focused: focused || undefined,
                    disabled: disabled || undefined,
                    backendNodeId,
                });
            }

            // Compact tree: remove empty structural nodes without meaningful descendants
            const hasDescendant = new Array(entries.length).fill(false);
            for (let i = entries.length - 1; i >= 0; i--) {
                const d = entries[i].depth;
                for (let j = i + 1; j < entries.length; j++) {
                    if (entries[j].depth <= d) break;
                    if (INTERACTIVE_ROLES.has(entries[j].role) || entries[j].name || hasDescendant[j]) {
                        hasDescendant[i] = true;
                        break;
                    }
                }
            }
            const compacted = entries.filter((e, i) => {
                if (!STRUCTURAL_ROLES.has(e.role)) return true;
                if (INTERACTIVE_ROLES.has(e.role)) return true;
                if (e.name) return true;
                return hasDescendant[i];
            });

            // Format as compact one-line-per-node (60-70% fewer tokens than JSON)
            // Max 4000 chars output
            const MAX_CHARS = 4000;
            let output = '';

            for (const e of compacted) {
                let line = `${'  '.repeat(Math.min(e.depth, 6))}${e.ref} ${e.role}`;
                if (e.name) line += ` "${e.name.substring(0, 80)}"`;
                if (e.value) line += ` val="${e.value.substring(0, 40)}"`;
                const flags: string[] = [];
                if (e.focused) flags.push('focused');
                if (e.disabled) flags.push('disabled');
                if (flags.length) line += ` [${flags.join(',')}]`;
                line += '\n';
                if (output.length + line.length > MAX_CHARS) {
                    output += '... (truncated)\n';

                    break;
                }
                output += line;
            }

            // Get title and URL
            const titleResult = await this.sendCDP(tabId, 'Runtime.evaluate', { expression: 'document.title', returnByValue: true });
            const urlResult = await this.sendCDP(tabId, 'Runtime.evaluate', { expression: 'window.location.href', returnByValue: true });

            const title = titleResult?.result?.value ?? '';
            const url = urlResult?.result?.value ?? '';

            return { url, title, elements: output || '(no interactive elements found)' };
        } catch (err) {
            // Fallback: use simple JS extraction if AX tree fails
            console.warn('[ChromeRelay] AX tree failed, falling back to JS extraction:', err);
            const result = await this.sendCDP(tabId, 'Runtime.evaluate', {
                expression: `(function() {
                    const results = [];
                    const els = document.querySelectorAll('a, button, input, textarea, select, [role="button"], [role="link"], [onclick], [tabindex]');
                    els.forEach((el, i) => {
                        if (i >= 100) return;
                        const rect = el.getBoundingClientRect();
                        if (rect.width === 0 || rect.height === 0) return;
                        const text = (el.textContent || '').trim().substring(0, 60);
                        const tag = el.tagName.toLowerCase();
                        let sel = el.id ? '#' + el.id : (el.getAttribute('aria-label') ? tag + '[aria-label="' + el.getAttribute('aria-label') + '"]' : tag);
                        results.push(sel + (text ? ' "' + text + '"' : ''));
                    });
                    return results.join('\\n');
                })()`,
                returnByValue: true,
            });
            const titleResult = await this.sendCDP(tabId, 'Runtime.evaluate', { expression: 'document.title', returnByValue: true });
            const urlResult = await this.sendCDP(tabId, 'Runtime.evaluate', { expression: 'window.location.href', returnByValue: true });
            return {
                url: urlResult?.result?.value ?? '',
                title: titleResult?.result?.value ?? '',
                elements: result?.result?.value ?? '(empty)',
            };
        }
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

    async uploadFile(tabId: number, selector: string, filePath: string): Promise<{ success: boolean; error?: string }> {
        try {
            // Find the file input element using DOM.querySelector
            const docResult = await this.sendCDP(tabId, 'DOM.getDocument', { depth: 0 });
            const rootNodeId = docResult?.root?.nodeId;
            if (!rootNodeId) {
                return { success: false, error: 'Could not get document root' };
            }

            const queryResult = await this.sendCDP(tabId, 'DOM.querySelector', {
                nodeId: rootNodeId,
                selector,
            });
            const nodeId = queryResult?.nodeId;
            if (!nodeId || nodeId === 0) {
                // Try creating a file input if selector not found (for drag-drop style uploads)
                const createResult = await this.sendCDP(tabId, 'Runtime.evaluate', {
                    expression: `(() => {
                        let input = document.querySelector('${selector.replace(/'/g, "\\'")}');
                        if (!input) {
                            // Look for any file input on the page
                            input = document.querySelector('input[type="file"]');
                        }
                        if (input) {
                            input.style.display = 'block';
                            input.style.opacity = '1';
                            return true;
                        }
                        return false;
                    })()`,
                    returnByValue: true,
                });
                if (!createResult?.result?.value) {
                    return { success: false, error: `Element not found: ${selector}` };
                }
                // Re-query after making visible
                const retryResult = await this.sendCDP(tabId, 'DOM.querySelector', {
                    nodeId: rootNodeId,
                    selector: selector === 'input[type="file"]' ? selector : 'input[type="file"]',
                });
                if (!retryResult?.nodeId || retryResult.nodeId === 0) {
                    return { success: false, error: 'File input not found even after retry' };
                }
                await this.sendCDP(tabId, 'DOM.setFileInputFiles', {
                    nodeId: retryResult.nodeId,
                    files: [filePath],
                });
                return { success: true };
            }

            // Set the file on the input element
            await this.sendCDP(tabId, 'DOM.setFileInputFiles', {
                nodeId,
                files: [filePath],
            });
            return { success: true };
        } catch (err) {
            return { success: false, error: err instanceof Error ? err.message : String(err) };
        }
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
