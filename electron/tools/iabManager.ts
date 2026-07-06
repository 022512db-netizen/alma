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

    // ---------------------------------------------------------------------
    // Hover highlight: when the user hovers an element in the chat's
    // picked-elements card, draw the native DevTools node highlight over the
    // matching element in the preview. Uses the CDP Overlay domain, so there's
    // no injected DOM to inject/clean up.
    // ---------------------------------------------------------------------

    /** Highlight the element matching `selector` with the inspector overlay. */
    async highlightSelector(workspaceId: string | undefined, selector: string): Promise<IabActionResult> {
        try {
            const t = this.resolve(workspaceId);
            await t.dbg.sendCommand('DOM.enable').catch(() => {});
            await t.dbg.sendCommand('Overlay.enable').catch(() => {});
            const doc = await t.dbg.sendCommand('DOM.getDocument', { depth: 0 });
            const rootNodeId = doc?.root?.nodeId;
            if (!rootNodeId) return { success: false, error: 'no document' };
            const found = await t.dbg.sendCommand('DOM.querySelector', { nodeId: rootNodeId, selector });
            const nodeId = found?.nodeId;
            if (!nodeId) {
                await t.dbg.sendCommand('Overlay.hideHighlight').catch(() => {});
                return { success: false, error: 'element not found' };
            }
            await t.dbg.sendCommand('Overlay.highlightNode', {
                highlightConfig: {
                    showInfo: false,
                    contentColor: { r: 91, g: 155, b: 255, a: 0.28 },
                    paddingColor: { r: 91, g: 155, b: 255, a: 0.12 },
                    borderColor: { r: 91, g: 155, b: 255, a: 0.65 },
                    marginColor: { r: 91, g: 155, b: 255, a: 0.08 },
                },
                nodeId,
            });
            return { success: true };
        } catch (e) {
            return { success: false, error: e instanceof Error ? e.message : String(e) };
        }
    }

    /** Clear any hover highlight drawn by highlightSelector. */
    async clearHighlight(workspaceId?: string): Promise<IabActionResult> {
        try {
            const t = this.resolve(workspaceId);
            await t.dbg.sendCommand('Overlay.hideHighlight').catch(() => {});
            return { success: true };
        } catch {
            return { success: true };
        }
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

        // The panel reports a batch: { items: [{ ...element, message }] }. The
        // element refs live in `window.__almaIabInspectPickedEls`, aligned by
        // index, so we can pull CSS provenance for each. No screenshot — the
        // agent edits by provenance, not pixels.
        // eslint-disable-next-line @typescript-eslint/no-explicit-any
        const rawItems: any[] = Array.isArray(parsed.items) ? parsed.items : [parsed];
        // getDocument once so backend ids can be pushed for every item below.
        await t.dbg.sendCommand('DOM.getDocument', { depth: 0 }).catch(() => {});

        // eslint-disable-next-line @typescript-eslint/no-explicit-any
        const items: any[] = [];
        for (let i = 0; i < rawItems.length; i++) {
            const el = rawItems[i] || {};
            const message = typeof el.message === 'string' ? el.message : '';
            delete el.message;
            const prov = await this.resolveCssProvenance(t, s, `window.__almaIabInspectPickedEls[${i}]`);
            items.push({ element: el, message, cssRules: prov.cssRules, inlineStyle: prov.inlineStyle });
        }

        const result = {
            workspaceId: t.workspaceId,
            cancelled: false,
            url: safeUrl(t.wc),
            title: t.wc.getTitle(),
            items,
        };
        await this.stopInspect(t.workspaceId);
        s.onPicked(result);
    }

    /**
     * Resolve a picked element (referenced by an in-page JS expression) to its
     * matched CSS rules + inline style, with source-file attribution. Best
     * effort — the selector/classes alone are still useful on failure.
     */
    private async resolveCssProvenance(
        t: IabTarget,
        s: IabInspectSession,
        expression: string
    ): Promise<{ cssRules: Array<{ selector: string; source?: string; cssText: string }>; inlineStyle: string | null }> {
        const out: { cssRules: Array<{ selector: string; source?: string; cssText: string }>; inlineStyle: string | null } = {
            cssRules: [],
            inlineStyle: null,
        };
        try {
            const evalRes = await t.dbg.sendCommand('Runtime.evaluate', { expression, returnByValue: false });
            const objectId = evalRes?.result?.objectId;
            if (!objectId) return out;
            const desc = await t.dbg.sendCommand('DOM.describeNode', { objectId });
            const backendNodeId = desc?.node?.backendNodeId;
            if (!backendNodeId) return out;
            const pushed = await t.dbg.sendCommand('DOM.pushNodesByBackendIdsToFrontend', { backendNodeIds: [backendNodeId] });
            const nodeId = pushed?.nodeIds?.[0];
            if (!nodeId) return out;
            const matched = await t.dbg.sendCommand('CSS.getMatchedStylesForNode', { nodeId });
            out.inlineStyle = matched?.inlineStyle?.cssText?.trim() || null;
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
            // Cascade order = least→most specific; keep the tail (the rules that
            // actually win) if a utility framework matches dozens.
            out.cssRules = rules.slice(-24);
        } catch {
            // provenance is best-effort
        }
        return out;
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

// The inspect-mode picker overlay. Injected on startInspect. Two-phase, in-page:
//   1. hover  — a highlight box tracks the cursor; the first click *locks* onto
//               an element (it does NOT report yet).
//   2. compose — a floating "describe what should change" input is anchored to
//               the locked element. Submit reports { ...element, message }
//               through the Runtime.addBinding bridge and tears the overlay
//               down; Cancel returns to hover to re-pick; Escape cancels.
// All page pointer/key events are swallowed in the capture phase so the guest
// page's own handlers never fire while picking — except events aimed at our
// own panel, which are let through so the textarea and buttons work.
const IAB_INSPECT_SCRIPT = `(() => {
  if (window.__almaIabInspect) { try { window.__almaIabInspect.cleanup(); } catch (e) {} }
  const Z = 2147483647;
  const box = document.createElement('div');
  box.style.cssText = 'position:fixed;z-index:' + Z + ';pointer-events:none;border:1.5px solid rgba(91,155,255,0.9);background:rgba(91,155,255,0.10);border-radius:4px;display:none;box-sizing:border-box;margin:0;padding:0;box-shadow:0 0 0 3px rgba(91,155,255,0.14),0 6px 20px rgba(59,110,220,0.22);';
  const badge = document.createElement('div');
  badge.style.cssText = 'position:fixed;z-index:' + Z + ';pointer-events:none;background:rgba(15,19,30,0.9);color:#cdd6e6;font:600 11px/1.6 ui-monospace,SFMono-Regular,Menlo,monospace;padding:2px 8px;border-radius:7px;border:1px solid rgba(255,255,255,0.08);display:none;max-width:70vw;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;box-shadow:0 6px 18px rgba(0,0,0,0.45);-webkit-backdrop-filter:blur(8px);backdrop-filter:blur(8px);margin:0;';
  document.documentElement.appendChild(box);
  document.documentElement.appendChild(badge);
  const prevCursor = document.documentElement.style.cursor;
  document.documentElement.style.cursor = 'crosshair';
  let current = null;   // element under the cursor (pick phase)
  let picked = null;    // element being annotated right now
  let editIndex = -1;   // queue index the panel is editing, or -1 for a new one
  let phase = 'pick';   // 'pick' = choosing an element · 'edit' = writing a note
  const queue = [];     // [{ el, message }] — the batch of changes to send

  // Floating review panel. In 'edit' it anchors to the element being annotated
  // (icon + selector + textarea); after "Add" it drops to a docked bar at the
  // bottom listing the queued changes with a Send button, so the user can mark
  // several elements and submit them together. Styling lives in a scoped
  // <style> (all rules prefixed .alma-eip-*) for :hover / :focus / ::placeholder
  // states + entrance animation; frosted glass + layered shadows for a refined,
  // native-feeling surface.
  try { const stale = document.getElementById('__almaIabInspectStyle'); if (stale) stale.remove(); } catch (e) {}
  const styleEl = document.createElement('style');
  styleEl.id = '__almaIabInspectStyle';
  styleEl.textContent = [
    '.alma-eip-panel{position:fixed;z-index:2147483647;display:none;flex-direction:column;gap:11px;width:302px;max-width:92vw;padding:14px;box-sizing:border-box;color:#e6eaf2;text-align:left;font-family:-apple-system,BlinkMacSystemFont,"SF Pro Text","Segoe UI",Roboto,sans-serif;font-size:13px;line-height:1.5;background:rgba(21,26,39,0.94);border:1px solid rgba(255,255,255,0.11);border-radius:16px;box-shadow:0 24px 64px -16px rgba(0,0,0,0.72),0 10px 24px -12px rgba(0,0,0,0.55);-webkit-backdrop-filter:blur(24px) saturate(1.4);backdrop-filter:blur(24px) saturate(1.4);}',
    '.alma-eip-panel.alma-eip-dock{left:0;right:0;bottom:18px;top:auto;margin-inline:auto;}',
    '.alma-eip-panel.alma-eip-in{animation:almaEipIn .22s cubic-bezier(0.16,1,0.3,1);}',
    '@keyframes almaEipIn{from{opacity:0;transform:translateY(9px) scale(0.965);}to{opacity:1;transform:none;}}',
    '.alma-eip-head{display:flex;align-items:center;gap:8px;min-width:0;padding:0 2px;}',
    '.alma-eip-ico{flex:none;display:inline-flex;align-items:center;justify-content:center;width:15px;height:15px;color:#5b9bff;}',
    '.alma-eip-ico svg{width:15px;height:15px;display:block;}',
    '.alma-eip-panel.alma-eip-dock .alma-eip-ico{animation:almaEipPulse 1.9s ease-in-out infinite;}',
    '@keyframes almaEipPulse{0%,100%{opacity:1;transform:scale(1);}50%{opacity:0.5;transform:scale(0.88);}}',
    '.alma-eip-tag{flex:1;min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;font-family:ui-monospace,"SF Mono",Menlo,monospace;font-size:11.5px;letter-spacing:0.2px;color:#9db6e6;}',
    '.alma-eip-panel.alma-eip-dock .alma-eip-tag{font-family:inherit;font-size:12.5px;letter-spacing:0.1px;color:#c7d2e6;}',
    '.alma-eip-close{flex:none;width:22px;height:22px;margin-right:-3px;padding:0;border-radius:7px;display:inline-flex;align-items:center;justify-content:center;color:#8b93a7;background:transparent;border:none;cursor:pointer;font-size:17px;line-height:1;transition:background .14s ease,color .14s ease;}',
    '.alma-eip-close:hover{background:rgba(255,255,255,0.09);color:#eef1f7;}',
    '.alma-eip-input{width:100%;box-sizing:border-box;resize:none;min-height:68px;max-height:180px;background:rgba(255,255,255,0.045);color:#eef1f7;caret-color:#5b9bff;border:1px solid rgba(255,255,255,0.11);border-radius:11px;padding:10px 12px;font:inherit;outline:none;transition:border-color .16s ease,box-shadow .16s ease,background .16s ease;}',
    '.alma-eip-input::placeholder{color:#6f7a91;}',
    '.alma-eip-input:focus{border-color:rgba(91,155,255,0.7);background:rgba(255,255,255,0.065);box-shadow:0 0 0 3px rgba(91,155,255,0.17);}',
    '.alma-eip-panel.alma-eip-dock .alma-eip-input,.alma-eip-panel.alma-eip-dock .alma-eip-add{display:none;}',
    '.alma-eip-list{display:none;flex-direction:column;gap:5px;max-height:150px;overflow-y:auto;margin:-1px 0;}',
    '.alma-eip-row{display:flex;align-items:center;gap:8px;padding:6px 6px 6px 8px;border-radius:9px;background:rgba(255,255,255,0.04);border:1px solid rgba(255,255,255,0.06);cursor:pointer;transition:background .14s ease,border-color .14s ease;}',
    '.alma-eip-row:hover{background:rgba(255,255,255,0.075);border-color:rgba(91,155,255,0.4);}',
    '.alma-eip-rn{flex:none;width:18px;height:18px;border-radius:6px;display:inline-flex;align-items:center;justify-content:center;font:700 10.5px/1 inherit;color:#cfe0ff;background:rgba(91,155,255,0.18);border:1px solid rgba(91,155,255,0.32);}',
    '.alma-eip-rsel{flex:none;max-width:92px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;font-family:ui-monospace,"SF Mono",Menlo,monospace;font-size:11px;color:#9db6e6;}',
    '.alma-eip-rnote{flex:1;min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;color:#aeb7c9;font-size:12px;}',
    '.alma-eip-rx{flex:none;width:19px;height:19px;border-radius:6px;display:inline-flex;align-items:center;justify-content:center;color:#8b93a7;background:transparent;border:none;cursor:pointer;font-size:15px;line-height:1;transition:background .14s ease,color .14s ease;}',
    '.alma-eip-rx:hover{background:rgba(255,90,99,0.16);color:#ff7a85;}',
    '.alma-eip-foot{display:flex;align-items:center;gap:8px;justify-content:flex-end;}',
    '.alma-eip-btn{display:inline-flex;align-items:center;gap:6px;appearance:none;-webkit-appearance:none;cursor:pointer;font:600 12.5px/1 inherit;letter-spacing:0.2px;border-radius:9px;padding:8px 13px;border:1px solid transparent;transition:transform .12s ease,background .16s ease,color .16s ease,box-shadow .16s ease,opacity .16s ease,filter .16s ease;}',
    '.alma-eip-btn:active{transform:translateY(0.5px);}',
    '.alma-eip-btn:disabled{cursor:default;opacity:0.4;}',
    '.alma-eip-add{margin-right:auto;}',
    '.alma-eip-ghost{background:transparent;color:#aab3c7;}',
    '.alma-eip-ghost:hover:not(:disabled){background:rgba(255,255,255,0.07);color:#eef1f7;}',
    '.alma-eip-primary{color:#fff;background:#3b82f6;box-shadow:0 3px 11px -1px rgba(37,99,235,0.45);}',
    '.alma-eip-primary:hover:not(:disabled){background:#4f92ff;transform:translateY(-1px);box-shadow:0 7px 18px -3px rgba(37,99,235,0.55);}',
    '.alma-eip-primary:disabled{transform:none;box-shadow:none;}',
    '.alma-eip-btn svg{width:13px;height:13px;display:block;}'
  ].join('');
  (document.head || document.documentElement).appendChild(styleEl);

  const panel = document.createElement('div');
  panel.className = 'alma-eip-panel';
  const head = document.createElement('div');
  head.className = 'alma-eip-head';
  const ico = document.createElement('span');
  ico.className = 'alma-eip-ico';
  ico.innerHTML = '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M12.034 12.681a.498.498 0 0 1 .647-.647l9 3.5a.5.5 0 0 1-.033.943l-3.444 1.068a1 1 0 0 0-.66.66l-1.067 3.443a.5.5 0 0 1-.943.033z"/><path d="M5 3a2 2 0 0 0-2 2"/><path d="M19 3a2 2 0 0 1 2 2"/><path d="M5 21a2 2 0 0 1-2-2"/><path d="M9 3h1"/><path d="M9 21h2"/><path d="M14 3h1"/><path d="M3 9v1"/><path d="M21 9v2"/><path d="M3 14v1"/></svg>';
  const title = document.createElement('span');
  title.className = 'alma-eip-tag';
  const closeBtn = document.createElement('button');
  closeBtn.type = 'button';
  closeBtn.className = 'alma-eip-close';
  closeBtn.setAttribute('aria-label', 'Close');
  closeBtn.textContent = '\\u00d7';
  head.appendChild(ico); head.appendChild(title); head.appendChild(closeBtn);
  const ta = document.createElement('textarea');
  ta.className = 'alma-eip-input';
  ta.setAttribute('placeholder', 'Describe what should change\\u2026');
  ta.rows = 3;
  const list = document.createElement('div');
  list.className = 'alma-eip-list';
  const foot = document.createElement('div');
  foot.className = 'alma-eip-foot';
  const addBtn = document.createElement('button');
  addBtn.type = 'button';
  addBtn.className = 'alma-eip-btn alma-eip-ghost alma-eip-add';
  addBtn.innerHTML = '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round"><path d="M12 5v14"/><path d="M5 12h14"/></svg><span>Add</span>';
  const sendBtn = document.createElement('button');
  sendBtn.type = 'button';
  sendBtn.className = 'alma-eip-btn alma-eip-primary';
  sendBtn.innerHTML = '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round"><path d="M5 12h14"/><path d="M13 6l6 6-6 6"/></svg><span>Send</span>';
  const sendLabel = sendBtn.querySelector('span');
  foot.appendChild(addBtn); foot.appendChild(sendBtn);
  panel.appendChild(head); panel.appendChild(ta); panel.appendChild(list); panel.appendChild(foot);
  document.documentElement.appendChild(panel);

  function syncButtons() {
    const curLen = ta.value.trim().length;
    addBtn.disabled = curLen === 0;
    // In edit mode a fresh element (editIndex < 0) with text counts as +1;
    // when editing an existing item it's already in the queue.
    const pending = queue.length + (phase === 'edit' && editIndex < 0 && curLen > 0 ? 1 : 0);
    sendBtn.disabled = pending === 0;
    if (sendLabel) sendLabel.textContent = pending > 1 ? 'Send ' + pending : 'Send';
  }

  function renderList() {
    list.textContent = '';
    if (!queue.length) { list.style.display = 'none'; return; }
    list.style.display = 'flex';
    queue.forEach(function (q, i) {
      const r = document.createElement('div'); r.className = 'alma-eip-row';
      const n = document.createElement('span'); n.className = 'alma-eip-rn'; n.textContent = String(i + 1);
      const sel = document.createElement('span'); sel.className = 'alma-eip-rsel'; sel.textContent = shortLabel(q.el);
      const note = document.createElement('span'); note.className = 'alma-eip-rnote'; note.textContent = q.message;
      const x = document.createElement('button'); x.type = 'button'; x.className = 'alma-eip-rx'; x.textContent = '\\u00d7';
      x.addEventListener('click', function (e) { e.preventDefault(); e.stopPropagation(); removeItem(i); });
      r.addEventListener('click', function (e) { e.stopPropagation(); enterEdit(q.el); });
      r.appendChild(n); r.appendChild(sel); r.appendChild(note); r.appendChild(x);
      list.appendChild(r);
    });
  }

  function shortLabel(el) {
    let s = el.tagName.toLowerCase();
    if (el.id) s += '#' + el.id;
    else if (el.classList.length) s += '.' + [...el.classList].slice(0, 3).join('.');
    return s;
  }

  function boxTo(el) {
    const r = el.getBoundingClientRect();
    box.style.display = 'block';
    box.style.left = r.left + 'px'; box.style.top = r.top + 'px';
    box.style.width = r.width + 'px'; box.style.height = r.height + 'px';
    return r;
  }

  function positionPanel(r) {
    panel.style.display = 'flex';
    const pw = panel.offsetWidth || 302;
    const ph = panel.offsetHeight || 140;
    let left = r.left;
    if (left + pw > innerWidth - 8) left = innerWidth - pw - 8;
    if (left < 8) left = 8;
    let top = r.bottom + 8;
    if (top + ph > innerHeight - 8) top = r.top - ph - 8;
    if (top < 8) top = 8;
    panel.style.left = left + 'px';
    panel.style.top = top + 'px';
  }

  // Restart the entrance animation (replays each time the panel (re)appears).
  function playIn() {
    panel.classList.remove('alma-eip-in');
    void panel.offsetWidth;
    panel.classList.add('alma-eip-in');
  }

  function paintBadge(el, r) {
    badge.style.display = 'block';
    badge.textContent = shortLabel(el) + ' \\u00b7 ' + Math.round(r.width) + '\\u00d7' + Math.round(r.height);
    badge.style.left = Math.max(4, r.left) + 'px';
    badge.style.top = (r.top > 26 ? r.top - 24 : Math.min(innerHeight - 24, r.bottom + 4)) + 'px';
  }

  function onMove(e) {
    if (phase !== 'pick') return;
    const el = e.target;
    if (!(el instanceof Element) || el === box || el === badge || el === document.documentElement) return;
    if (panel.contains(el)) { box.style.display = 'none'; badge.style.display = 'none'; return; }
    current = el;
    paintBadge(el, boxTo(el));
  }

  // Figma-layers-style DOM navigation (after @flowstated): with an element
  // highlighted, walk the tree by keyboard instead of hunting with the mouse —
  // Tab/Shift+Tab across siblings, Enter into the first child, Shift+Enter out
  // to the parent. Our own overlay nodes are skipped.
  function isOwn(n) { return n === box || n === badge || n === panel; }
  function firstEl(n) { let c = n && n.firstElementChild; while (c && isOwn(c)) c = c.nextElementSibling; return c || null; }
  function nextEl(n) { let s = n && n.nextElementSibling; while (s && isOwn(s)) s = s.nextElementSibling; return s || null; }
  function prevEl(n) { let s = n && n.previousElementSibling; while (s && isOwn(s)) s = s.previousElementSibling; return s || null; }
  function parentEl(n) { const p = n && n.parentElement; return (!p || p === document.documentElement) ? null : p; }

  function navTo(el) {
    if (!el || isOwn(el)) return;
    current = el;
    // behavior:instant so the box is drawn against the settled rect even on
    // pages that set scroll-behavior:smooth.
    try { el.scrollIntoView({ block: 'nearest', inline: 'nearest', behavior: 'instant' }); } catch (e) {}
    paintBadge(el, boxTo(el));
  }

  // Anchor the panel to an element and open its note editor. If the element is
  // already queued, load its note so the user edits in place.
  function enterEdit(el) {
    phase = 'edit';
    picked = el;
    current = el;
    editIndex = queue.findIndex(function (q) { return q.el === el; });
    badge.style.display = 'none';
    document.documentElement.style.cursor = prevCursor;
    panel.classList.remove('alma-eip-dock');
    title.textContent = shortLabel(el);
    ta.value = editIndex >= 0 ? queue[editIndex].message : '';
    renderList();
    syncButtons();
    positionPanel(boxTo(el));
    playIn();
    setTimeout(function () { try { ta.focus(); } catch (e) {} }, 0);
  }

  function hidePanel() {
    panel.classList.remove('alma-eip-in');
    panel.style.display = 'none';
  }

  // Leave edit mode. With a queue, drop to the docked review bar (Send button +
  // the queued changes); with nothing queued, just hide and keep picking.
  function toPick() {
    phase = 'pick';
    picked = null;
    editIndex = -1;
    box.style.display = 'none';
    document.documentElement.style.cursor = 'crosshair';
    if (!queue.length) { hidePanel(); return; }
    title.textContent = 'Click an element to add a change';
    renderList();
    syncButtons();
    panel.style.left = ''; panel.style.top = '';
    panel.classList.add('alma-eip-dock');
    panel.style.display = 'flex';
    playIn();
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
  function inPanel(t) { return t instanceof Node && panel.contains(t); }

  function cleanup() {
    window.removeEventListener('mousemove', onMove, true);
    window.removeEventListener('pointerdown', onDown, true);
    window.removeEventListener('mousedown', onDown, true);
    window.removeEventListener('mouseup', onDown, true);
    window.removeEventListener('click', onClick, true);
    window.removeEventListener('keydown', onKey, true);
    window.removeEventListener('scroll', repositionAll, true);
    window.removeEventListener('resize', repositionAll, true);
    try { box.remove(); badge.remove(); panel.remove(); styleEl.remove(); } catch (e) {}
    document.documentElement.style.cursor = prevCursor;
    delete window.__almaIabInspect;
  }

  function repositionAll() {
    if (phase === 'edit' && picked) positionPanel(boxTo(picked));
  }

  // Commit the textarea to the queue — updating the item being edited, or
  // appending a new one. Returns false when there's nothing to commit.
  function commitCurrent() {
    const msg = ta.value.trim();
    if (!msg || !picked) return false;
    if (editIndex >= 0) queue[editIndex].message = msg;
    else { queue.push({ el: picked, message: msg }); editIndex = queue.length - 1; }
    renderList();
    return true;
  }

  function addAnother() { if (commitCurrent()) toPick(); }

  function removeItem(i) {
    queue.splice(i, 1);
    if (editIndex === i) editIndex = -1; else if (editIndex > i) editIndex -= 1;
    renderList();
    if (phase === 'pick' && !queue.length) { hidePanel(); return; }
    syncButtons();
  }

  function sendAll() {
    if (phase === 'edit') commitCurrent();
    if (!queue.length) return;
    // Stash the element refs by index so the main process can pull CSS
    // provenance for each; then report the whole batch.
    window.__almaIabInspectPickedEls = queue.map(function (q) { return q.el; });
    const items = queue.map(function (q) { const p = payloadFor(q.el); p.message = q.message; return p; });
    cleanup();
    report({ items: items });
  }

  function cancelAll() { cleanup(); report({ cancelled: true }); }

  // Capture-phase page guards: swallow everything the guest page would react
  // to, but let anything aimed at our panel through so the inputs work.
  function onDown(e) { if (inPanel(e.target)) return; swallow(e); }

  function onClick(e) {
    if (inPanel(e.target)) return;
    swallow(e);
    if (phase !== 'pick') return;   // in edit mode, clicking the page is a no-op
    // Commit the highlighted element (set by hover OR keyboard navigation), so a
    // click confirms wherever the highlight is, not only what's under the cursor.
    const el = current || (e.target instanceof Element && e.target !== box && e.target !== badge ? e.target : null);
    if (!el || panel.contains(el)) return;
    enterEdit(el);
  }

  function onKey(e) {
    if (inPanel(e.target)) return;   // typing is handled by the panel itself
    // Progressive escape: from edit, drop back to picking (keep the queue);
    // from picking, exit inspect entirely (discard the queue).
    if (e.key === 'Escape') { swallow(e); if (phase === 'edit') toPick(); else cancelAll(); return; }
    if (phase !== 'pick') return;
    // Figma-layers DOM navigation: Tab/Shift+Tab = siblings, Enter/Shift+Enter =
    // child/parent. Space (or a click) commits the highlighted element.
    if (e.key === 'Tab') {
      swallow(e);
      if (!current) { navTo(document.body); return; }
      navTo(e.shiftKey ? prevEl(current) : nextEl(current));
      return;
    }
    if (e.key === 'Enter' && !e.isComposing) {
      swallow(e);
      if (!current) { navTo(document.body); return; }
      navTo(e.shiftKey ? parentEl(current) : firstEl(current));
      return;
    }
    if ((e.key === ' ' || e.key === 'Spacebar') && current && !isOwn(current)) {
      swallow(e);
      enterEdit(current);
    }
  }

  closeBtn.addEventListener('click', function (e) { e.preventDefault(); e.stopPropagation(); cancelAll(); });
  addBtn.addEventListener('click', function (e) { e.preventDefault(); e.stopPropagation(); addAnother(); });
  sendBtn.addEventListener('click', function (e) { e.preventDefault(); e.stopPropagation(); sendAll(); });
  ta.addEventListener('input', syncButtons);
  ta.addEventListener('keydown', function (e) {
    e.stopPropagation();   // don't let the guest page's global shortcuts see it
    if (e.key === 'Escape') { e.preventDefault(); toPick(); return; }
    if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) { e.preventDefault(); addAnother(); return; }
    if (e.key === 'Enter' && !e.shiftKey && !e.isComposing) { e.preventDefault(); sendAll(); }
  });
  // Keep bubble-phase pointer events inside the panel from reaching the page.
  panel.addEventListener('mousedown', function (e) { e.stopPropagation(); });
  panel.addEventListener('click', function (e) { e.stopPropagation(); });

  window.addEventListener('mousemove', onMove, true);
  window.addEventListener('pointerdown', onDown, true);
  window.addEventListener('mousedown', onDown, true);
  window.addEventListener('mouseup', onDown, true);
  window.addEventListener('click', onClick, true);
  window.addEventListener('keydown', onKey, true);
  window.addEventListener('scroll', repositionAll, true);
  window.addEventListener('resize', repositionAll, true);

  window.__almaIabInspect = { cleanup };
  return true;
})()`;

export const iabManager = new IabManager();
