// IabManager — drives the artifact-sidebar in-app browser (<webview> guest) via CDP.
//
// Unlike Chrome Relay (which talks to the user's real Chrome through the bundled
// extension over a WebSocket), the in-app browser lives inside this Electron app.
// The <webview> guest exposes a full Chrome DevTools Protocol surface through
// `webContents.debugger`, so we attach to it directly in the main process — no
// extension, no socket. This is the same embedding strategy Codex's in-app
// browser uses (an Electron <webview> driven by webContents.debugger).
//
// The renderer binds a guest by calling `iab:register` with the value of
// `<webview>.getWebContentsId()` once the guest is ready; we resolve that id to a
// WebContents, attach the debugger, and keep a per-workspace mapping.

import { webContents as electronWebContents, type WebContents, type Debugger } from 'electron';

export interface IabTarget {
    workspaceId: string;
    webContentsId: number;
    wc: WebContents;
    dbg: Debugger;
    // Whether the Playwright-facade engine has been injected for the current document.
    engineInstalled: boolean;
    // Live inspect-element session (comment mode), if any.
    inspectSession?: IabInspectSession;
}

interface IabStyleSheetHeader {
    styleSheetId: string;
    sourceURL?: string;
    isInline?: boolean;
    startLine?: number;
}

interface IabInspectSession {
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    onPicked: (payload: any) => void;
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    msgHandler: (event: unknown, method: string, params: any) => void;
    // styleSheetId → header, harvested from CSS.styleSheetAdded so matched
    // rules can be attributed back to their source file (CSS provenance).
    styleSheets: Map<string, IabStyleSheetHeader>;
}

export interface IabActionResult {
    success: boolean;
    error?: string;
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    value?: any;
}

export interface IabPageInfo {
    url: string;
    title: string;
    canGoBack: boolean;
    canGoForward: boolean;
}

// A Playwright-style locator chain sent from the CLI.
// steps build the locator (locator/getByRole/getByText/...), then `action` runs.
export interface IabLocatorStep {
    m: string; // method name: 'locator' | 'getByRole' | 'getByText' | 'getByLabel' | 'getByPlaceholder' | 'getByTestId' | 'first' | 'last' | 'nth' | 'filter'
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    args?: any[];
}
export interface IabLocatorAction {
    m: string; // 'click' | 'dblclick' | 'fill' | 'type' | 'press' | 'check' | 'uncheck' | 'selectOption' | 'textContent' | 'innerText' | 'getAttribute' | 'count' | 'isVisible' | 'isEnabled' | 'waitFor' | 'boundingBox' | 'scrollIntoView'
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    args?: any[];
}

const PROTOCOL_VERSION = '1.3';

export class IabManager {
    private targets = new Map<string, IabTarget>();

    // ---------------------------------------------------------------------
    // Binding / lifecycle
    // ---------------------------------------------------------------------

    /** Bind (or rebind) a workspace's in-app browser to a guest WebContents id. */
    bindGuest(workspaceId: string, webContentsId: number): { success: boolean; error?: string } {
        try {
            const wc = electronWebContents.fromId(webContentsId);
            if (!wc || wc.isDestroyed()) {
                return { success: false, error: `No live WebContents for id ${webContentsId}` };
            }

            // If we already track this workspace bound to a *different* guest, release it.
            const existing = this.targets.get(workspaceId);
            if (existing && existing.webContentsId !== webContentsId) {
                this.releaseTarget(existing);
            }
            if (existing && existing.webContentsId === webContentsId && !wc.isDestroyed()) {
                // Same guest re-announced (e.g. dom-ready fired again); keep it.
                existing.engineInstalled = false;
                return { success: true };
            }

            const dbg = wc.debugger;
            if (!dbg.isAttached()) {
                dbg.attach(PROTOCOL_VERSION);
            }

            const target: IabTarget = { workspaceId, webContentsId, wc, dbg, engineInstalled: false };
            this.targets.set(workspaceId, target);

            // Re-install the page engine on every navigation; drop the target when the guest dies.
            wc.on('did-finish-load', () => {
                target.engineInstalled = false;
            });
            wc.once('destroyed', () => {
                this.targets.delete(workspaceId);
            });

            return { success: true };
        } catch (e) {
            return { success: false, error: e instanceof Error ? e.message : String(e) };
        }
    }

    /** Unbind a workspace's in-app browser (renderer unmount / webview teardown). */
    unbindGuest(workspaceId: string): void {
        const t = this.targets.get(workspaceId);
        if (t) {
            this.releaseTarget(t);
            this.targets.delete(workspaceId);
        }
    }

    private releaseTarget(t: IabTarget): void {
        if (t.inspectSession) {
            try {
                t.dbg.removeListener('message', t.inspectSession.msgHandler);
            } catch {
                // best effort
            }
            t.inspectSession = undefined;
        }
        try {
            if (!t.wc.isDestroyed() && t.dbg.isAttached()) {
                t.dbg.detach();
            }
        } catch {
            // best effort
        }
    }

    /** List bound workspaces (for `alma iab status`). */
    listTargets(): Array<{ workspaceId: string; webContentsId: number; url: string }> {
        const out: Array<{ workspaceId: string; webContentsId: number; url: string }> = [];
        for (const t of this.targets.values()) {
            if (t.wc.isDestroyed()) continue;
            out.push({ workspaceId: t.workspaceId, webContentsId: t.webContentsId, url: safeUrl(t.wc) });
        }
        return out;
    }

    /**
     * Resolve the target webview. If `workspaceId` is given, use it. Otherwise, if
     * exactly one in-app browser is bound, use it (the common single-panel case).
     */
    private resolve(workspaceId?: string): IabTarget {
        if (workspaceId) {
            const t = this.targets.get(workspaceId);
            if (!t || t.wc.isDestroyed()) {
                throw new Error(`No in-app browser bound for workspace ${workspaceId}. Open the Preview panel first.`);
            }
            return t;
        }
        const live = [...this.targets.values()].filter(t => !t.wc.isDestroyed());
        if (live.length === 0) {
            throw new Error('No in-app browser is open. Open the artifact Preview panel first.');
        }
        if (live.length > 1) {
            throw new Error(`Multiple in-app browsers open; pass --workspace <id>. Bound: ${live.map(t => t.workspaceId).join(', ')}`);
        }
        return live[0];
    }

    // ---------------------------------------------------------------------
    // Raw CDP
    // ---------------------------------------------------------------------

    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    async cdp(workspaceId: string | undefined, method: string, params?: any): Promise<any> {
        const t = this.resolve(workspaceId);
        return t.dbg.sendCommand(method, params || {});
    }

    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    private async evalInPage(t: IabTarget, expression: string, awaitPromise = true): Promise<any> {
        const res = await t.dbg.sendCommand('Runtime.evaluate', {
            expression,
            returnByValue: true,
            awaitPromise,
            userGesture: true,
        });
        if (res?.exceptionDetails) {
            const msg = res.exceptionDetails.exception?.description || res.exceptionDetails.text || 'evaluate failed';
            throw new Error(msg);
        }
        return res?.result?.value;
    }

    // ---------------------------------------------------------------------
    // Navigation & page info
    // ---------------------------------------------------------------------

    async navigate(workspaceId: string | undefined, url: string): Promise<IabPageInfo> {
        const t = this.resolve(workspaceId);
        await t.wc.loadURL(url);
        return this.info(workspaceId);
    }

    async reload(workspaceId?: string): Promise<void> {
        this.resolve(workspaceId).wc.reload();
    }

    async back(workspaceId?: string): Promise<{ success: boolean }> {
        const t = this.resolve(workspaceId);
        // Electron 30: navigationHistory API; fall back to canGoBack/goBack.
        // eslint-disable-next-line @typescript-eslint/no-explicit-any
        const nav = (t.wc as any).navigationHistory;
        if (nav?.canGoBack?.()) {
            nav.goBack();
            return { success: true };
        }
        // eslint-disable-next-line @typescript-eslint/no-explicit-any
        const wcAny = t.wc as any;
        if (wcAny.canGoBack?.()) {
            wcAny.goBack();
            return { success: true };
        }
        return { success: false };
    }

    async forward(workspaceId?: string): Promise<{ success: boolean }> {
        const t = this.resolve(workspaceId);
        // eslint-disable-next-line @typescript-eslint/no-explicit-any
        const nav = (t.wc as any).navigationHistory;
        if (nav?.canGoForward?.()) {
            nav.goForward();
            return { success: true };
        }
        // eslint-disable-next-line @typescript-eslint/no-explicit-any
        const wcAny = t.wc as any;
        if (wcAny.canGoForward?.()) {
            wcAny.goForward();
            return { success: true };
        }
        return { success: false };
    }

    async info(workspaceId?: string): Promise<IabPageInfo> {
        const t = this.resolve(workspaceId);
        // eslint-disable-next-line @typescript-eslint/no-explicit-any
        const nav = (t.wc as any).navigationHistory;
        // eslint-disable-next-line @typescript-eslint/no-explicit-any
        const wcAny = t.wc as any;
        return {
            url: safeUrl(t.wc),
            title: t.wc.getTitle(),
            canGoBack: nav?.canGoBack?.() ?? wcAny.canGoBack?.() ?? false,
            canGoForward: nav?.canGoForward?.() ?? wcAny.canGoForward?.() ?? false,
        };
    }

    // ---------------------------------------------------------------------
    // Screenshot
    // ---------------------------------------------------------------------

    async screenshot(
        workspaceId: string | undefined,
        opts?: { fullPage?: boolean }
    ): Promise<{ image_base64: string; width: number; height: number; url: string; title: string }> {
        const t = this.resolve(workspaceId);
        // eslint-disable-next-line @typescript-eslint/no-explicit-any
        let clip: any = undefined;
        let captureBeyondViewport = false;
        if (opts?.fullPage) {
            const metrics = await t.dbg.sendCommand('Page.getLayoutMetrics');
            const cs = metrics.cssContentSize || metrics.contentSize;
            if (cs) {
                clip = { x: 0, y: 0, width: cs.width, height: cs.height, scale: 1 };
                captureBeyondViewport = true;
            }
        }
        const shot = await t.dbg.sendCommand('Page.captureScreenshot', {
            format: 'png',
            ...(clip ? { clip, captureBeyondViewport } : {}),
        });
        const img = await t.wc.capturePage();
        const size = img.getSize();
        return {
            image_base64: shot.data,
            width: clip?.width ?? size.width,
            height: clip?.height ?? size.height,
            url: safeUrl(t.wc),
            title: t.wc.getTitle(),
        };
    }

    // ---------------------------------------------------------------------
    // Simple selector-based ops (parity with Chrome Relay convenience commands)
    // ---------------------------------------------------------------------

    async evaluate(workspaceId: string | undefined, code: string): Promise<IabActionResult> {
        try {
            const t = this.resolve(workspaceId);
            const value = await this.evalInPage(t, `(async () => { return (${code}); })()`);
            return { success: true, value };
        } catch (e) {
            return { success: false, error: e instanceof Error ? e.message : String(e) };
        }
    }

    async scroll(workspaceId: string | undefined, direction: 'up' | 'down', amount = 500): Promise<IabActionResult> {
        try {
            const t = this.resolve(workspaceId);
            const dy = direction === 'up' ? -amount : amount;
            await this.evalInPage(t, `window.scrollBy({ top: ${dy}, behavior: 'instant' }); true`);
            return { success: true };
        } catch (e) {
            return { success: false, error: e instanceof Error ? e.message : String(e) };
        }
    }

    async clickSelector(workspaceId: string | undefined, selector: string): Promise<IabActionResult> {
        return this.locator(workspaceId, [{ m: 'locator', args: [selector] }], { m: 'click' });
    }

    async typeSelector(workspaceId: string | undefined, selector: string, text: string, pressEnter = false): Promise<IabActionResult> {
        const res = await this.locator(workspaceId, [{ m: 'locator', args: [selector] }], { m: 'fill', args: [text] });
        if (res.success && pressEnter) {
            return this.locator(workspaceId, [{ m: 'locator', args: [selector] }], { m: 'press', args: ['Enter'] });
        }
        return res;
    }

    /** Read interactive DOM elements (lightweight, ref-style snapshot). */
    async readDom(workspaceId?: string): Promise<IabActionResult> {
        try {
            const t = this.resolve(workspaceId);
            await this.ensureEngine(t);
            const value = await this.evalInPage(t, `window.__almaIab.snapshot()`);
            return { success: true, value };
        } catch (e) {
            return { success: false, error: e instanceof Error ? e.message : String(e) };
        }
    }

    async readText(workspaceId?: string): Promise<IabActionResult> {
        try {
            const t = this.resolve(workspaceId);
            const value = await this.evalInPage(
                t,
                `(() => ({ url: location.href, title: document.title, text: (document.body && document.body.innerText || '').slice(0, 40000) }))()`
            );
            return { success: true, value };
        } catch (e) {
            return { success: false, error: e instanceof Error ? e.message : String(e) };
        }
    }

    // ---------------------------------------------------------------------
    // Device / viewport emulation (responsive + mobile testing)
    // ---------------------------------------------------------------------

    async setViewport(
        workspaceId: string | undefined,
        opts: { width: number; height: number; mobile?: boolean; deviceScaleFactor?: number; userAgent?: string }
    ): Promise<IabActionResult> {
        try {
            const t = this.resolve(workspaceId);
            await t.dbg.sendCommand('Emulation.setDeviceMetricsOverride', {
                width: opts.width,
                height: opts.height,
                deviceScaleFactor: opts.deviceScaleFactor ?? (opts.mobile ? 3 : 1),
                mobile: opts.mobile ?? false,
                screenWidth: opts.width,
                screenHeight: opts.height,
            });
            if (opts.mobile) {
                await t.dbg.sendCommand('Emulation.setTouchEmulationEnabled', { enabled: true, maxTouchPoints: 5 });
            }
            if (opts.userAgent) {
                await t.dbg.sendCommand('Emulation.setUserAgentOverride', { userAgent: opts.userAgent });
            }
            return { success: true };
        } catch (e) {
            return { success: false, error: e instanceof Error ? e.message : String(e) };
        }
    }

    async clearViewport(workspaceId?: string): Promise<IabActionResult> {
        try {
            const t = this.resolve(workspaceId);
            await t.dbg.sendCommand('Emulation.clearDeviceMetricsOverride');
            await t.dbg.sendCommand('Emulation.setTouchEmulationEnabled', { enabled: false }).catch(() => {});
            return { success: true };
        } catch (e) {
            return { success: false, error: e instanceof Error ? e.message : String(e) };
        }
    }

    // ---------------------------------------------------------------------
    // Playwright-facade locator engine
    // ---------------------------------------------------------------------

    private async ensureEngine(t: IabTarget): Promise<void> {
        if (t.engineInstalled) return;
        await this.evalInPage(t, IAB_PAGE_ENGINE, false);
        t.engineInstalled = true;
    }

    /** Run a Playwright-style locator chain + terminal action in the page. */
    async locator(workspaceId: string | undefined, steps: IabLocatorStep[], action: IabLocatorAction): Promise<IabActionResult> {
        try {
            const t = this.resolve(workspaceId);
            await this.ensureEngine(t);
            const payload = JSON.stringify({ steps, action });
            const value = await this.evalInPage(t, `window.__almaIab.run(${JSON.stringify(payload)})`);
            // The engine returns { success, value?, error? }.
            if (value && typeof value === 'object' && 'success' in value) {
                return value as IabActionResult;
            }
            return { success: true, value };
        } catch (e) {
            return { success: false, error: e instanceof Error ? e.message : String(e) };
        }
    }
    // ---------------------------------------------------------------------
    // Inspect mode (comment mode): hover-highlight overlay in the guest page,
    // click → element handoff with CSS provenance + cropped screenshot.
    // ---------------------------------------------------------------------

    /**
     * Enter inspect mode: inject a picker overlay into the page. When the user
     * clicks an element, `onPicked` fires once with the enriched payload
     * (selector / matched CSS rules with source attribution / element
     * screenshot) and the session ends. Escape cancels (payload.cancelled).
     */
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    async startInspect(workspaceId: string | undefined, onPicked: (payload: any) => void): Promise<IabActionResult> {
        try {
            const t = this.resolve(workspaceId);
            if (t.inspectSession) {
                await this.stopInspect(t.workspaceId);
            }

            const styleSheets = new Map<string, IabStyleSheetHeader>();
            // eslint-disable-next-line @typescript-eslint/no-explicit-any
            const msgHandler = (_event: unknown, method: string, params: any) => {
                if (method === 'CSS.styleSheetAdded' && params?.header?.styleSheetId) {
                    styleSheets.set(params.header.styleSheetId, params.header);
                } else if (method === 'Runtime.bindingCalled' && params?.name === INSPECT_BINDING) {
                    void this.handleInspectPick(t, String(params.payload ?? ''));
                }
            };
            t.dbg.on('message', msgHandler);
            t.inspectSession = { onPicked, msgHandler, styleSheets };

            // Order matters: the message listener must be live before CSS.enable
            // so we catch the styleSheetAdded burst for already-loaded sheets.
            await t.dbg.sendCommand('Runtime.enable').catch(() => {});
            await t.dbg.sendCommand('DOM.enable').catch(() => {});
            await t.dbg.sendCommand('CSS.enable').catch(() => {});
            await t.dbg.sendCommand('Page.enable').catch(() => {});
            await t.dbg.sendCommand('Runtime.addBinding', { name: INSPECT_BINDING }).catch(() => {
                // Binding already registered from a previous session — fine.
            });
            await this.evalInPage(t, IAB_INSPECT_SCRIPT, false);
            return { success: true };
        } catch (e) {
            return { success: false, error: e instanceof Error ? e.message : String(e) };
        }
    }

    /** Leave inspect mode (user toggled off, panel unmounted, or pick done). */
    async stopInspect(workspaceId?: string): Promise<IabActionResult> {
        let t: IabTarget;
        try {
            t = this.resolve(workspaceId);
        } catch {
            return { success: true };
        }
        const s = t.inspectSession;
        if (!s) return { success: true };
        t.inspectSession = undefined;
        try {
            t.dbg.removeListener('message', s.msgHandler);
        } catch {
            // best effort
        }
        try {
            await this.evalInPage(t, `window.__almaIabInspect ? (window.__almaIabInspect.cleanup(), true) : true`, false);
        } catch {
            // page may have navigated away — nothing to clean
        }
        return { success: true };
    }

    private async handleInspectPick(t: IabTarget, payloadJson: string): Promise<void> {
        const s = t.inspectSession;
        if (!s) return;
        // eslint-disable-next-line @typescript-eslint/no-explicit-any
        let parsed: any = null;
        try {
            parsed = JSON.parse(payloadJson);
        } catch {
            // fall through to cancel
        }
        if (!parsed || parsed.cancelled) {
            await this.stopInspect(t.workspaceId);
            s.onPicked({ workspaceId: t.workspaceId, cancelled: true });
            return;
        }

        // eslint-disable-next-line @typescript-eslint/no-explicit-any
        const result: any = {
            workspaceId: t.workspaceId,
            cancelled: false,
            url: safeUrl(t.wc),
            title: t.wc.getTitle(),
            element: parsed,
            cssRules: [],
            inlineStyle: null,
            screenshot: null,
        };

        // CSS provenance: resolve the picked element (stashed by the picker
        // script) to a DOM nodeId, then ask Blink which rules matched it.
        try {
            const evalRes = await t.dbg.sendCommand('Runtime.evaluate', {
                expression: 'window.__almaIabInspectPickedEl',
                returnByValue: false,
            });
            const objectId = evalRes?.result?.objectId;
            if (objectId) {
                const desc = await t.dbg.sendCommand('DOM.describeNode', { objectId });
                const backendNodeId = desc?.node?.backendNodeId;
                // getDocument primes the DOM agent so backend ids can be pushed.
                await t.dbg.sendCommand('DOM.getDocument', { depth: 0 });
                if (backendNodeId) {
                    const pushed = await t.dbg.sendCommand('DOM.pushNodesByBackendIdsToFrontend', { backendNodeIds: [backendNodeId] });
                    const nodeId = pushed?.nodeIds?.[0];
                    if (nodeId) {
                        const matched = await t.dbg.sendCommand('CSS.getMatchedStylesForNode', { nodeId });
                        result.inlineStyle = matched?.inlineStyle?.cssText?.trim() || null;
                        const rules: Array<{ selector: string; source?: string; cssText: string }> = [];
                        for (const rm of matched?.matchedCSSRules ?? []) {
                            const rule = rm?.rule;
                            if (!rule || rule.origin === 'user-agent') continue;
                            const header = rule.styleSheetId ? s.styleSheets.get(rule.styleSheetId) : undefined;
                            let source: string | undefined;
                            if (header?.sourceURL) {
                                const line = rule.style?.range ? (header.startLine ?? 0) + rule.style.range.startLine + 1 : undefined;
                                source = header.sourceURL + (line ? `:${line}` : '');
                            } else if (header?.isInline) {
                                source = 'inline <style>';
                            }
                            const cssText = String(rule.style?.cssText ?? '')
                                .trim()
                                .replace(/\s+/g, ' ')
                                .slice(0, 500);
                            if (!cssText) continue;
                            rules.push({ selector: rule.selectorList?.text ?? '', source, cssText });
                        }
                        // Cascade order = least→most specific; keep the tail (the
                        // rules that actually win) if a utility framework matches dozens.
                        result.cssRules = rules.slice(-24);
                    }
                }
            }
        } catch {
            // provenance is best-effort — the selector/classes alone are useful
        }

        // Cropped element screenshot (the picker overlay is already removed).
        try {
            const pr = parsed.pageRect || parsed.rect;
            if (pr && pr.width >= 1 && pr.height >= 1) {
                const pad = 8;
                const clip = {
                    x: Math.max(0, pr.x - pad),
                    y: Math.max(0, pr.y - pad),
                    width: Math.min(pr.width + pad * 2, 4000),
                    height: Math.min(pr.height + pad * 2, 4000),
                    scale: 1,
                };
                const shot = await t.dbg.sendCommand('Page.captureScreenshot', {
                    format: 'png',
                    clip,
                    captureBeyondViewport: true,
                });
                if (shot?.data) {
                    result.screenshot = { base64: shot.data, width: Math.round(clip.width), height: Math.round(clip.height) };
                }
            }
        } catch {
            // screenshot is best-effort too
        }

        await this.stopInspect(t.workspaceId);
        s.onPicked(result);
    }
}

const INSPECT_BINDING = '__almaIabInspectReport';

function safeUrl(wc: WebContents): string {
    try {
        return wc.getURL();
    } catch {
        return '';
    }
}

// The in-page Playwright-facade engine. Injected once per document. Implements a
// pragmatic subset of Playwright's locator + action API against the real DOM, so
// the agent gets familiar semantics (getByRole/getByText/locator → click/fill/
// textContent/waitFor/...). Resolution is deliberately forgiving (substring name
// match by default, visible-first) to match how Codex's facade behaves.
const IAB_PAGE_ENGINE = `(() => {
  if (window.__almaIab) return true;

  const IMPLICIT_ROLE = {
    A: 'link', BUTTON: 'button', INPUT_text: 'textbox', INPUT_search: 'searchbox',
    INPUT_checkbox: 'checkbox', INPUT_radio: 'radio', INPUT_submit: 'button',
    INPUT_button: 'button', TEXTAREA: 'textbox', SELECT: 'combobox', IMG: 'img',
    H1: 'heading', H2: 'heading', H3: 'heading', H4: 'heading', H5: 'heading', H6: 'heading',
    NAV: 'navigation', MAIN: 'main', HEADER: 'banner', FOOTER: 'contentinfo',
    UL: 'list', OL: 'list', LI: 'listitem', TABLE: 'table'
  };

  function implicitRole(el) {
    if (el.hasAttribute('role')) return el.getAttribute('role');
    if (el.tagName === 'INPUT') return IMPLICIT_ROLE['INPUT_' + (el.getAttribute('type') || 'text')] || 'textbox';
    return IMPLICIT_ROLE[el.tagName] || null;
  }

  function accName(el) {
    const al = el.getAttribute('aria-label');
    if (al) return al.trim();
    const lb = el.getAttribute('aria-labelledby');
    if (lb) {
      const t = lb.split(/\\s+/).map(id => { const n = document.getElementById(id); return n ? n.textContent : ''; }).join(' ').trim();
      if (t) return t;
    }
    if (el.tagName === 'INPUT' || el.tagName === 'TEXTAREA' || el.tagName === 'SELECT') {
      if (el.id) { const l = document.querySelector('label[for="' + CSS.escape(el.id) + '"]'); if (l) return l.textContent.trim(); }
      const wrap = el.closest('label'); if (wrap) return wrap.textContent.trim();
      if (el.getAttribute('placeholder')) return el.getAttribute('placeholder').trim();
    }
    if (el.tagName === 'IMG') return (el.getAttribute('alt') || '').trim();
    return (el.textContent || '').trim().replace(/\\s+/g, ' ');
  }

  function isVisible(el) {
    if (!el || !el.getClientRects) return false;
    if (el.getClientRects().length === 0) return false;
    const s = getComputedStyle(el);
    return s.visibility !== 'hidden' && s.display !== 'none' && s.opacity !== '0';
  }

  function matchText(matcher, actual, exact) {
    if (matcher == null) return true;
    actual = (actual || '').trim().replace(/\\s+/g, ' ');
    if (matcher && typeof matcher === 'object' && matcher.__regex) {
      try { return new RegExp(matcher.source, matcher.flags || '').test(actual); } catch (e) { return false; }
    }
    const m = String(matcher).trim().replace(/\\s+/g, ' ');
    return exact ? actual === m : actual.toLowerCase().includes(m.toLowerCase());
  }

  function rootList() { return [document]; }

  function queryAll(scopes, selector) {
    const out = [];
    for (const s of scopes) { try { out.push(...s.querySelectorAll(selector)); } catch (e) {} }
    return out;
  }

  function applyStep(els, step) {
    const a = step.args || [];
    switch (step.m) {
      case 'locator': return queryAll(els.length ? els : rootList(), a[0]);
      case 'getByRole': {
        const role = a[0]; const opts = a[1] || {};
        const scope = els.length ? els : [document.documentElement];
        const all = [];
        for (const sc of scope) all.push(...sc.querySelectorAll('*'));
        return all.filter(el => implicitRole(el) === role && (opts.name == null || matchText(opts.name, accName(el), opts.exact)));
      }
      case 'getByText': {
        const scope = els.length ? els : [document.documentElement];
        const all = []; for (const sc of scope) all.push(...sc.querySelectorAll('*'));
        return all.filter(el => el.children.length === 0 || el.matches('button,a,label,span,p,h1,h2,h3,h4,h5,h6,li,td,th,div')).filter(el => matchText(a[0], el.textContent, (a[1]||{}).exact));
      }
      case 'getByLabel': {
        const scope = els.length ? els : [document.documentElement];
        const all = []; for (const sc of scope) all.push(...sc.querySelectorAll('input,textarea,select,[role=textbox],[role=combobox]'));
        return all.filter(el => matchText(a[0], accName(el), (a[1]||{}).exact));
      }
      case 'getByPlaceholder': {
        const scope = els.length ? els : [document.documentElement];
        const all = []; for (const sc of scope) all.push(...sc.querySelectorAll('[placeholder]'));
        return all.filter(el => matchText(a[0], el.getAttribute('placeholder'), (a[1]||{}).exact));
      }
      case 'getByTestId': {
        const scope = els.length ? els : rootList();
        return queryAll(scope, '[data-testid="' + CSS.escape(String(a[0])) + '"]');
      }
      case 'filter': {
        const opts = a[0] || {};
        return els.filter(el => opts.hasText == null || matchText(opts.hasText, el.textContent, false));
      }
      case 'first': return els.slice(0, 1);
      case 'last': return els.slice(-1);
      case 'nth': return els.slice(a[0], a[0] + 1);
      case 'visible': return els.filter(isVisible);
      default: return els;
    }
  }

  function resolve(steps) {
    let els = [];
    for (const step of steps) els = applyStep(els, step);
    return els;
  }

  function setNativeValue(el, value) {
    const proto = el.tagName === 'TEXTAREA' ? HTMLTextAreaElement.prototype : HTMLInputElement.prototype;
    const setter = Object.getOwnPropertyDescriptor(proto, 'value');
    if (setter && setter.set) setter.set.call(el, value); else el.value = value;
    el.dispatchEvent(new Event('input', { bubbles: true }));
    el.dispatchEvent(new Event('change', { bubbles: true }));
  }

  async function doAction(els, action) {
    const a = action.args || [];
    const first = els[0];
    const needEl = ['click','dblclick','fill','type','press','check','uncheck','selectOption','textContent','innerText','getAttribute','isVisible','isEnabled','boundingBox','scrollIntoView','hover'];
    if (needEl.includes(action.m)) {
      if (!first) return { success: false, error: 'Locator resolved to 0 elements' };
    }
    switch (action.m) {
      case 'count': return { success: true, value: els.length };
      case 'click': first.scrollIntoView({ block: 'center' }); first.click(); return { success: true };
      case 'dblclick': first.scrollIntoView({ block: 'center' }); first.dispatchEvent(new MouseEvent('dblclick', { bubbles: true })); return { success: true };
      case 'hover': first.dispatchEvent(new MouseEvent('mouseover', { bubbles: true })); return { success: true };
      case 'fill': first.focus(); if (first.isContentEditable) { first.textContent = a[0]; first.dispatchEvent(new InputEvent('input', { bubbles: true })); } else { setNativeValue(first, a[0]); } return { success: true };
      case 'type': first.focus(); for (const ch of String(a[0])) { if (!first.isContentEditable) setNativeValue(first, (first.value||'') + ch); } return { success: true };
      case 'press': {
        first.focus();
        const key = a[0];
        const opts = { key, code: key, bubbles: true };
        first.dispatchEvent(new KeyboardEvent('keydown', opts));
        first.dispatchEvent(new KeyboardEvent('keyup', opts));
        if (key === 'Enter' && first.form && typeof first.form.requestSubmit === 'function') { try { first.form.requestSubmit(); } catch (e) {} }
        return { success: true };
      }
      case 'check': if (!first.checked) first.click(); return { success: true };
      case 'uncheck': if (first.checked) first.click(); return { success: true };
      case 'selectOption': { const v = a[0]; first.value = (v && v.value != null) ? v.value : v; first.dispatchEvent(new Event('change', { bubbles: true })); return { success: true }; }
      case 'textContent': return { success: true, value: first.textContent };
      case 'innerText': return { success: true, value: first.innerText };
      case 'getAttribute': return { success: true, value: first.getAttribute(a[0]) };
      case 'isVisible': return { success: true, value: isVisible(first) };
      case 'isEnabled': return { success: true, value: !first.disabled };
      case 'scrollIntoView': first.scrollIntoView({ block: 'center' }); return { success: true };
      case 'boundingBox': { const r = first.getBoundingClientRect(); return { success: true, value: { x: r.x, y: r.y, width: r.width, height: r.height } }; }
      case 'waitFor': {
        const state = (a[0] && a[0].state) || 'visible';
        const timeout = (a[0] && a[0].timeoutMs) || 5000;
        const start = Date.now();
        // steps are captured by the caller via re-resolve below
        return { success: true, value: { deferred: true, state, timeout, start } };
      }
      default: return { success: false, error: 'Unknown action: ' + action.m };
    }
  }

  async function run(json) {
    let parsed; try { parsed = JSON.parse(json); } catch (e) { return { success: false, error: 'bad payload' }; }
    const { steps, action } = parsed;
    // waitFor polls a re-resolution of the locator.
    if (action.m === 'waitFor') {
      const opts = (action.args && action.args[0]) || {};
      const state = opts.state || 'visible';
      const timeout = opts.timeoutMs || 5000;
      const start = Date.now();
      while (Date.now() - start < timeout) {
        const els = resolve(steps);
        const el = els[0];
        const ok = state === 'attached' ? !!el : state === 'detached' ? !el : state === 'hidden' ? (!el || !isVisible(el)) : (!!el && isVisible(el));
        if (ok) return { success: true };
        await new Promise(r => setTimeout(r, 100));
      }
      return { success: false, error: 'waitFor(' + state + ') timed out' };
    }
    const els = resolve(steps).filter(e => e && e.nodeType === 1);
    return doAction(els, action);
  }

  function snapshot() {
    const sel = 'a,button,input,textarea,select,[role=button],[role=link],[role=textbox],[role=checkbox],[role=tab],[onclick],summary';
    const els = [...document.querySelectorAll(sel)].filter(isVisible).slice(0, 200);
    return els.map((el, i) => {
      const r = el.getBoundingClientRect();
      return {
        ref: 'e' + (i + 1),
        role: implicitRole(el),
        name: accName(el).slice(0, 120),
        tag: el.tagName.toLowerCase(),
        type: el.getAttribute('type') || undefined,
        box: { x: Math.round(r.x), y: Math.round(r.y), w: Math.round(r.width), h: Math.round(r.height) }
      };
    });
  }

  window.__almaIab = { run, snapshot, resolve, version: 1 };
  return true;
})()`;

// The inspect-mode picker overlay. Injected on startInspect; one-shot — the
// first click reports the element through the Runtime.addBinding bridge
// (window.__almaIabInspectReport) and tears the overlay down, Escape cancels.
// All pointer events are swallowed in the capture phase so hovering/clicking
// never triggers the page's own handlers while picking.
const IAB_INSPECT_SCRIPT = `(() => {
  if (window.__almaIabInspect) { try { window.__almaIabInspect.cleanup(); } catch (e) {} }
  const Z = 2147483647;
  const box = document.createElement('div');
  box.style.cssText = 'position:fixed;z-index:' + Z + ';pointer-events:none;border:1.5px solid #3b82f6;background:rgba(59,130,246,0.10);border-radius:2px;display:none;box-sizing:border-box;margin:0;padding:0;';
  const badge = document.createElement('div');
  badge.style.cssText = 'position:fixed;z-index:' + Z + ';pointer-events:none;background:#1e293b;color:#f8fafc;font:11px/1.7 ui-monospace,SFMono-Regular,Menlo,monospace;padding:1px 7px;border-radius:4px;display:none;max-width:70vw;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;box-shadow:0 1px 4px rgba(0,0,0,0.35);margin:0;';
  document.documentElement.appendChild(box);
  document.documentElement.appendChild(badge);
  const prevCursor = document.documentElement.style.cursor;
  document.documentElement.style.cursor = 'crosshair';
  let current = null;

  function shortLabel(el) {
    let s = el.tagName.toLowerCase();
    if (el.id) s += '#' + el.id;
    else if (el.classList.length) s += '.' + [...el.classList].slice(0, 3).join('.');
    return s;
  }

  function onMove(e) {
    const el = e.target;
    if (!(el instanceof Element) || el === box || el === badge || el === document.documentElement) return;
    current = el;
    const r = el.getBoundingClientRect();
    box.style.display = 'block';
    box.style.left = r.left + 'px'; box.style.top = r.top + 'px';
    box.style.width = r.width + 'px'; box.style.height = r.height + 'px';
    badge.style.display = 'block';
    badge.textContent = shortLabel(el) + ' \\u00b7 ' + Math.round(r.width) + '\\u00d7' + Math.round(r.height);
    badge.style.left = Math.max(4, r.left) + 'px';
    badge.style.top = (r.top > 26 ? r.top - 24 : Math.min(innerHeight - 24, r.bottom + 4)) + 'px';
  }

  function cssPath(el) {
    if (el.id) return '#' + CSS.escape(el.id);
    const parts = [];
    let n = el;
    while (n && n.nodeType === 1 && n.tagName !== 'BODY' && n.tagName !== 'HTML' && parts.length < 7) {
      if (n.id) { parts.unshift('#' + CSS.escape(n.id)); break; }
      const dt = n.getAttribute && n.getAttribute('data-testid');
      if (dt) { parts.unshift('[data-testid="' + dt + '"]'); break; }
      let sel = n.tagName.toLowerCase();
      const parent = n.parentElement;
      if (parent) {
        const same = [...parent.children].filter(c => c.tagName === n.tagName);
        if (same.length > 1) sel += ':nth-of-type(' + (same.indexOf(n) + 1) + ')';
      }
      parts.unshift(sel);
      n = parent;
    }
    return parts.join(' > ');
  }

  function reactInfo(el) {
    try {
      let node = el;
      let fiberKey = null;
      // The fiber may live on an ancestor if the clicked node is text-ish.
      for (let hops = 0; node && hops < 4 && !fiberKey; hops++, node = node.parentElement) {
        fiberKey = Object.keys(node).find(k => k.startsWith('__reactFiber$')) || null;
        if (fiberKey) break;
      }
      if (!fiberKey || !node) return null;
      let fiber = node[fiberKey];
      const components = [];
      let source = null;
      while (fiber && components.length < 5) {
        const t = fiber.type;
        let name = null;
        if (typeof t === 'function') name = t.displayName || t.name || null;
        else if (t && typeof t === 'object') name = t.displayName || (t.render && t.render.name) || null;
        if (name && name !== components[components.length - 1]) components.push(name);
        if (!source && fiber._debugSource && fiber._debugSource.fileName) {
          source = fiber._debugSource.fileName + ':' + fiber._debugSource.lineNumber;
        }
        fiber = fiber.return;
      }
      if (components.length === 0 && !source) return null;
      return { components, source };
    } catch (e) { return null; }
  }

  function payloadFor(el) {
    const r = el.getBoundingClientRect();
    const attrs = {};
    try {
      for (const a of el.attributes) {
        if (a.name === 'class' || a.name === 'style' || a.name === 'id') continue;
        attrs[a.name] = String(a.value).slice(0, 120);
        if (Object.keys(attrs).length >= 8) break;
      }
    } catch (e) {}
    return {
      selector: cssPath(el),
      tag: el.tagName.toLowerCase(),
      id: el.id || null,
      classes: [...el.classList].slice(0, 24),
      role: el.getAttribute('role') || null,
      text: (el.innerText || el.textContent || '').trim().replace(/\\s+/g, ' ').slice(0, 200),
      html: el.outerHTML.slice(0, 600),
      rect: { x: r.x, y: r.y, width: r.width, height: r.height },
      pageRect: { x: r.x + scrollX, y: r.y + scrollY, width: r.width, height: r.height },
      attrs,
      react: reactInfo(el),
    };
  }

  function report(p) { try { window.${INSPECT_BINDING}(JSON.stringify(p)); } catch (e) {} }
  function swallow(e) { e.preventDefault(); if (e.stopImmediatePropagation) e.stopImmediatePropagation(); else e.stopPropagation(); }

  function cleanup() {
    window.removeEventListener('mousemove', onMove, true);
    window.removeEventListener('pointerdown', swallow, true);
    window.removeEventListener('mousedown', swallow, true);
    window.removeEventListener('mouseup', swallow, true);
    window.removeEventListener('click', onClick, true);
    window.removeEventListener('keydown', onKey, true);
    try { box.remove(); badge.remove(); } catch (e) {}
    document.documentElement.style.cursor = prevCursor;
    delete window.__almaIabInspect;
  }

  function onClick(e) {
    swallow(e);
    const el = (e.target instanceof Element && e.target !== box && e.target !== badge) ? e.target : current;
    if (!el) return;
    window.__almaIabInspectPickedEl = el;
    cleanup();
    report(payloadFor(el));
  }

  function onKey(e) {
    if (e.key === 'Escape') {
      swallow(e);
      cleanup();
      report({ cancelled: true });
    }
  }

  window.addEventListener('mousemove', onMove, true);
  window.addEventListener('pointerdown', swallow, true);
  window.addEventListener('mousedown', swallow, true);
  window.addEventListener('mouseup', swallow, true);
  window.addEventListener('click', onClick, true);
  window.addEventListener('keydown', onKey, true);

  window.__almaIabInspect = { cleanup };
  return true;
})()`;

export const iabManager = new IabManager();
