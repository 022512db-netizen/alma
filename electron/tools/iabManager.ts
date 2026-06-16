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
}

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

export const iabManager = new IabManager();
