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

import {
    webContents as electronWebContents,
    clipboard as electronClipboard,
    nativeImage,
    BrowserWindow,
    app,
    screen,
    type WebContents,
    type Debugger,
    session,
} from 'electron';
import { withOperationTimeout } from './operationTimeout';
import { IAB_CDP_TIMEOUT_MS, sendDebuggerCommandWithTimeout } from './debuggerCommand';
import fs from 'fs';
import path from 'path';
import { environmentOfSession, resolveBrowserEnvironment } from '../browser-environments';
import { DEFAULT_BROWSER_ENV_ID, partitionForEnv } from '../../src/lib/browserEnvironments';
import { getMainWindow } from '../main-window-ref';
import { showPreviewPip } from '../preview-pip';
import { isBrowserPanelVisible } from '../browser-panel-state';
import { databaseService } from '../database-sqlite';
import { boundScreenshotSize } from './iabScreenshotBounds';
import { iabNativeHost } from '../iab-native-host';
import { fetchUrlsHeadless } from './iabFetch';

export interface IabTarget {
    workspaceId: string;
    webContentsId: number;
    wc: WebContents;
    dbg: Debugger;
    // Whether the Playwright-facade engine has been injected for the current document.
    engineInstalled: boolean;
    /**
     * The bound tab is one the user opened and is reading (has a page, not
     * agent-origin). The agent may read it, but `navigate` must not replace its
     * page: it asks the renderer for a tab of its own instead (Been: "Alma took
     * over the site I was reading to search for her own things").
     */
    userOwned?: boolean;
    // Live inspect-element session (comment mode), if any.
    inspectSession?: IabInspectSession;
    // Live JS-dialog capture session, if any.
    dialogSession?: IabDialogSession;
    // get_visible_dom ref → element viewport box (dom_cua), rebuilt each snapshot.
    domRefs?: Map<string, { x: number; y: number; w: number; h: number }>;
    // Live CDP screencast feeding the Picture-in-Picture mirror, if any.
    screencast?: IabScreencastSession;
    // Live bottom-edge pointer tracking for the focus-mode composer, if any.
    revealSession?: IabRevealSession;
    // The guest is being rendered at 2x for the HD viewers (see setHdRender).
    hdRender?: IabHdRender;
    // The agent is emulating a device (setViewport); the HD render stays out
    // of the way until it is cleared.
    viewportOverride?: boolean;
    // The agent's override as sent, so it can be re-asserted (see settleMetrics).
    viewportParams?: { width: number; height: number; deviceScaleFactor: number; mobile: boolean; screenWidth: number; screenHeight: number };
    hdShrinkWaiters?: Array<() => void>;
    metricsGen?: number;
    /** Page.captureScreenshot calls in flight (see sendCommand's metrics fence). */
    captureInflight?: Set<Promise<unknown>>;
    /** > 0 while a metrics override is being applied: HD captures wait. */
    metricsHold?: number;
}

interface IabHdRender {
    // How much larger the renderer draws the <webview> element (2 on a 1x
    // display, 1.33 on a 1.5x one), scaled back down with a CSS transform.
    factor: number;
    // The display's own scale factor the element started from.
    displayScale: number;
    // The device scale factor the guest is told to lay out at (always 2).
    dsf: number;
    // The element's CSS box before enlargement: the page's viewport size,
    // reported by the renderer and kept current as the sidebar resizes.
    width: number;
    height: number;
}

interface IabRevealSession {
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    msgHandler: (event: unknown, method: string, params: any) => void;
    onChange: (nearBottom: boolean) => void;
    scriptId?: string;
}

/** One CDP screencast frame: JPEG base64 plus the CSS-pixel viewport it shows. */
export interface IabFrame {
    data: string;
    // CSS viewport size the frame covers, so a viewer can map its own taps
    // back to page coordinates however it scales the image.
    width: number;
    height: number;
}

interface IabScreencastSession {
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    msgHandler: (event: unknown, method: string, params: any) => void;
    // Latest JPEG frame (base64), updated on every Page.screencastFrame.
    latest?: string;
    latestFrame?: IabFrame;
    // The floating PIP window is polling this stream.
    pip: boolean;
    // Live viewers (the phone's Browser tab) fed every frame as it lands.
    subscribers: Set<(frame: IabFrame) => void>;
    // Viewers that want the page at its full device resolution (a phone on
    // the WebRTC path, whose video is encoded from these frames). Chromium's
    // screencast never yields more than the CSS viewport in pixels, so these
    // get a Page.captureScreenshot (device pixels) taken whenever the
    // screencast says the page painted; everyone else gets the cast frame.
    hd: Set<(frame: IabFrame) => void>;
    // An HD capture is in flight / one more is owed once it lands.
    hdBusy?: boolean;
    hdDirty?: boolean;
    // Re-applies the white page background on every document while streaming.
    paintBackground?: () => void;
}

interface IabDialogSession {
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    msgHandler: (event: unknown, method: string, params: any) => void;
    // Auto-handling policy, if the caller armed one.
    auto?: 'accept' | 'dismiss';
    // The dialog currently open and awaiting a decision, if any.
    pending?: { type: string; message: string; defaultPrompt?: string; url?: string };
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
    /** The browser environment (separate cookies) the tab is in. */
    env?: string;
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

/**
 * A phone viewing a sidebar tab that is not the agent-bound one binds that
 * tab's guest under a per-tab key (electron/iab-tabs.ts). Viewer targets are
 * driven only by their key: they never count as "the" browser of a
 * workspace, so an unscoped `alma iab` call and the target listing skip them.
 */
const VIEWER_KEY_SEP = '#tab:';
export function viewerKey(workspaceId: string, tabId: string): string {
    return `${workspaceId}${VIEWER_KEY_SEP}${tabId}`;
}
export function isViewerKey(key: string): boolean {
    return key.includes(VIEWER_KEY_SEP);
}

const PROTOCOL_VERSION = '1.3';

/** `chat.browserAutoPip` (default on): the user can turn off the auto-shown PIP mirror. */
function isAutoPipEnabled(): boolean {
    try {
        const raw = databaseService.getSettings();
        const data = raw?.settingsData ? JSON.parse(raw.settingsData) : {};
        return data?.chat?.browserAutoPip !== false;
    } catch {
        return true;
    }
}

export class IabManager {
    private targets = new Map<string, IabTarget>();
    private targetListeners = new Set<() => void>();

    /** Called whenever a browser binds or goes away (the phone's live view re-attaches on it). */
    onTargetsChanged(cb: () => void): () => void {
        this.targetListeners.add(cb);
        return () => {
            this.targetListeners.delete(cb);
        };
    }

    private emitTargetsChanged(): void {
        for (const cb of [...this.targetListeners]) {
            try {
                cb();
            } catch {
                // a listener must not break binding
            }
        }
    }

    // ---------------------------------------------------------------------
    // Binding / lifecycle
    // ---------------------------------------------------------------------

    /** Bind (or rebind) a workspace's in-app browser to a guest WebContents id. */
    bindGuest(workspaceId: string, webContentsId: number, meta?: { userOwned?: boolean }): { success: boolean; error?: string } {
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
                // Same guest re-announced (e.g. dom-ready fired again, or the tab's
                // ownership changed because the user typed a URL into it); keep it.
                existing.engineInstalled = false;
                existing.userOwned = !!meta?.userOwned;
                return { success: true };
            }

            const dbg = wc.debugger;
            if (!dbg.isAttached()) {
                dbg.attach(PROTOCOL_VERSION);
            }

            const target: IabTarget = { workspaceId, webContentsId, wc, dbg, engineInstalled: false, userOwned: !!meta?.userOwned };
            this.targets.set(workspaceId, target);

            // Re-install the page engine on every navigation; drop the target when the guest dies.
            wc.on('did-finish-load', () => {
                target.engineInstalled = false;
            });
            wc.once('destroyed', () => {
                if (this.targets.get(workspaceId) === target) this.targets.delete(workspaceId);
                this.emitTargetsChanged();
            });

            this.emitTargetsChanged();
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
            this.emitTargetsChanged();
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
        if (t.dialogSession) {
            try {
                t.dbg.removeListener('message', t.dialogSession.msgHandler);
            } catch {
                // best effort
            }
            t.dialogSession = undefined;
        }
        if (t.revealSession) {
            try {
                t.dbg.removeListener('message', t.revealSession.msgHandler);
            } catch {
                // best effort
            }
            t.revealSession = undefined;
        }
        // The same guest can be bound twice: as the workspace's browser and
        // under a phone's viewer key. Releasing one must leave the other's
        // debugger session and screencast running.
        const shared = [...this.targets.values()].some(o => o !== t && o.webContentsId === t.webContentsId && !o.wc.isDestroyed());
        this.stopPipStream(t, { keepGuestStreaming: shared });
        try {
            if (!shared && !t.wc.isDestroyed() && t.dbg.isAttached()) {
                t.dbg.detach();
            }
        } catch {
            // best effort
        }
    }

    /** List bound workspaces (for `alma iab status`). */
    listTargets(): Array<{ workspaceId: string; webContentsId: number; url: string; env: string; hdRender?: IabHdRender; viewportOverride?: boolean }> {
        const out: Array<{ workspaceId: string; webContentsId: number; url: string; env: string; hdRender?: IabHdRender; viewportOverride?: boolean }> = [];
        for (const t of this.targets.values()) {
            if (t.wc.isDestroyed() || isViewerKey(t.workspaceId)) continue;
            out.push({
                workspaceId: t.workspaceId,
                webContentsId: t.webContentsId,
                url: safeUrl(t.wc),
                env: environmentOfSession(t.wc.session)?.name ?? 'Default',
                ...(t.hdRender ? { hdRender: { ...t.hdRender } } : {}),
                ...(t.viewportOverride ? { viewportOverride: true } : {}),
            });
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
        const live = [...this.targets.values()].filter(t => !t.wc.isDestroyed() && !isViewerKey(t.workspaceId));
        if (live.length === 0) {
            throw new Error('No in-app browser is open. Open the artifact Preview panel first.');
        }
        if (live.length > 1) {
            throw new Error(`Multiple in-app browsers open; pass --workspace <id>. Bound: ${live.map(t => t.workspaceId).join(', ')}`);
        }
        return live[0];
    }

    // Chromium's debugger API has no built-in deadline. A crashed or wedged
    // guest used to leave the caller (and its loading UI) pending forever.
    // Keep every user-facing CDP round-trip bounded at this single choke point.
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    private sendCommand(t: IabTarget, method: string, params: any = {}, timeoutMs = IAB_CDP_TIMEOUT_MS): Promise<any> {
        // Page.captureScreenshot snapshots the emulation params when it
        // starts and puts them back when it completes, so a metrics override
        // sent while a capture is in flight is undone by that capture; with
        // the HD capture running per paint (and each restore painting), one
        // such collision left the page stuck on the old metrics until the
        // phone detached (measured: clear, a different set and a neutral
        // set all had no effect). Fence the two: an override waits for
        // in-flight captures and holds new HD captures until it has landed.
        if (method === 'Page.captureScreenshot') {
            const inflight = (t.captureInflight ??= new Set());
            const p = sendDebuggerCommandWithTimeout(t.dbg, method, params, timeoutMs);
            inflight.add(p);
            void p.catch(() => {}).finally(() => inflight.delete(p));
            return p;
        }
        if (method === 'Emulation.setDeviceMetricsOverride' || method === 'Emulation.clearDeviceMetricsOverride') {
            return this.withMetricsHold(t, async () => {
                while (t.captureInflight?.size) await Promise.allSettled([...t.captureInflight]);
                return sendDebuggerCommandWithTimeout(t.dbg, method, params, timeoutMs);
            });
        }
        return sendDebuggerCommandWithTimeout(t.dbg, method, params, timeoutMs);
    }

    private async withMetricsHold<T>(t: IabTarget, fn: () => Promise<T>): Promise<T> {
        t.metricsHold = (t.metricsHold ?? 0) + 1;
        try {
            return await fn();
        } finally {
            t.metricsHold = (t.metricsHold ?? 1) - 1;
            if (t.metricsHold <= 0) {
                t.metricsHold = 0;
                // A paint deferred by the hold gets its capture now.
                if (t.screencast?.hdDirty) this.captureHdFrame(t);
            }
        }
    }

    // ---------------------------------------------------------------------
    // Raw CDP
    // ---------------------------------------------------------------------

    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    async cdp(workspaceId: string | undefined, method: string, params?: any): Promise<any> {
        const t = this.resolve(workspaceId);
        return this.sendCommand(t, method, params || {});
    }

    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    private async evalInPage(t: IabTarget, expression: string, awaitPromise = true): Promise<any> {
        const res = await this.sendCommand(t, 'Runtime.evaluate', {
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

    /**
     * Ask the renderer to open a NEW agent tab in the sidebar browser and wait
     * until it binds. Used when the agent starts browsing but no in-app browser
     * is open — so the agent gets its own visible tab (Codex-style) instead of
     * failing with "open the Preview panel first" — and when the bound tab is
     * the user's own page: the renderer then adds the agent's tab behind the
     * one the user is reading and binds that instead. `replacing` is the guest
     * currently bound, so "bound" here means a *different* guest showed up.
     * Returns true once bound.
     */
    async requestAgentTab(workspaceId: string | undefined, url: string, replacing?: number, threadId?: string, envId?: string): Promise<boolean> {
        const win = getMainWindow();
        if (!win || win.isDestroyed()) return false;
        // The thread lets the renderer recognize the thread on screen even while
        // its sidebar is still binding the (just provisioned) workspace.
        win.webContents.send('iab:open-tab', { workspaceId: workspaceId ?? null, url, threadId: threadId ?? null, envId: envId ?? null });
        // The tab binds on the page's dom-ready (a webview has no webContents id
        // before it), so a slow first load delays the bind. Too short a wait sends
        // the agent to the hidden window while its sidebar tab keeps loading.
        const deadline = Date.now() + 15000;
        while (Date.now() < deadline) {
            await new Promise(r => setTimeout(r, 150));
            const t = this.liveTarget(workspaceId);
            if (t && t.webContentsId !== replacing) return true;
        }
        return false;
    }

    private liveTarget(workspaceId?: string): IabTarget | null {
        try {
            return this.resolve(workspaceId);
        } catch {
            return null;
        }
    }

    /**
     * Wait for a different guest to bind for this workspace after `replaced`
     * died. Rebinding happens on the new page's dom-ready, so allow a cold load.
     */
    async waitForReplacement(workspaceId: string | undefined, replaced: number, timeoutMs = 15000): Promise<IabTarget | null> {
        const deadline = Date.now() + timeoutMs;
        while (Date.now() < deadline) {
            const t = this.liveTarget(workspaceId);
            if (t && t.webContentsId !== replaced) return t;
            await new Promise(r => setTimeout(r, 150));
        }
        return null;
    }

    /** Wait for the guest's main-frame load to stop (or the guest to die). */
    private settleLoad(t: IabTarget): Promise<void> {
        return withOperationTimeout(
            new Promise<void>((resolve, reject) => {
                if (t.wc.isDestroyed() || !t.wc.isLoadingMainFrame()) return resolve();
                const cleanup = () => {
                    t.wc.removeListener('did-stop-loading', done);
                    t.wc.removeListener('did-fail-load', failed);
                    t.wc.removeListener('destroyed', done);
                };
                const done = () => {
                    cleanup();
                    resolve();
                };
                const failed = (_event: unknown, errorCode: number, errorDescription: string, _validatedURL: string, isMainFrame: boolean) => {
                    if (!isMainFrame) return;
                    cleanup();
                    reject(new Error(`In-app browser navigation failed (${errorCode}): ${errorDescription}`));
                };
                t.wc.once('did-stop-loading', done);
                t.wc.on('did-fail-load', failed);
                t.wc.once('destroyed', done);
            }),
            20_000,
            'In-app browser navigation',
            () => {
                try {
                    if (!t.wc.isDestroyed()) t.wc.stop();
                } catch {
                    // Guest disappeared while timing out.
                }
            }
        );
    }

    async navigate(workspaceId: string | undefined, url: string, thread?: { id: string; title?: string }, env?: string): Promise<IabPageInfo> {
        // `env` names a browser environment (separate cookies). A tab's
        // environment is fixed, so asking for a different one than the bound
        // tab's opens a new agent tab in it; without `env` the agent keeps
        // browsing in whatever environment its tab is in (default for a new one).
        const envId = env ? resolveBrowserEnvironment(env) : undefined;
        // No browser open yet? Open a fresh agent tab in the sidebar and let it
        // load the URL, so the user watches the agent browse rather than hitting
        // "open the Preview panel first". A bound tab that is the USER's page
        // gets the same treatment: the agent never loads its URL over what the
        // user is reading — it gets a tab of its own beside it.
        let openedFreshTab = false;
        const current = this.liveTarget(workspaceId);
        const wrongEnv = !!current && !!envId && current.wc.session !== session.fromPartition(partitionForEnv(envId));
        if (current?.userOwned || wrongEnv) {
            openedFreshTab = await this.requestAgentTab(workspaceId, url, current!.webContentsId, thread?.id, envId);
            if (!openedFreshTab) {
                throw new Error(
                    wrongEnv
                        ? 'Could not open a tab in that browser environment.'
                        : 'The sidebar browser tab belongs to the user; could not open a tab for the agent.'
                );
            }
        } else if (!current) {
            openedFreshTab = await this.requestAgentTab(workspaceId, url, undefined, thread?.id, envId);
        }
        // A fresh tab never opens the dock; with the dock closed the PIP is the
        // only place the user sees the page, so show it while the page loads.
        if (openedFreshTab) this.maybeAutoShowPip(workspaceId, thread);
        // The renderer can re-create the guest under a navigation: it moves the
        // agent's tab from the background host (the thread was not on screen, or
        // its workspace binding was still catching up) into the sidebar, and the
        // old WebContents is destroyed mid-load. That is a handoff, not a
        // failure — wait for the replacement to bind and finish on it.
        let t = this.resolve(workspaceId);
        for (let attempt = 0; ; attempt++) {
            try {
                if (openedFreshTab) {
                    // The new tab's <webview> is already loading `url` from its src
                    // (a replacement reloads the tab's URL too); wait for it to settle
                    // instead of issuing a second navigation.
                    await this.settleLoad(t);
                } else {
                    await withOperationTimeout(t.wc.loadURL(url), 20_000, 'In-app browser navigation', () => {
                        try {
                            t.wc.stop();
                        } catch {
                            // Guest disappeared while timing out.
                        }
                    });
                }
            } catch (e) {
                if (!t.wc.isDestroyed()) throw e;
            }
            if (!t.wc.isDestroyed()) break;
            const next = attempt < 2 ? await this.waitForReplacement(workspaceId, t.webContentsId) : null;
            if (!next) throw new Error('The in-app browser tab was closed while the page was loading.');
            t = next;
        }
        this.maybeAutoShowPip(workspaceId, thread);
        return this.info(workspaceId);
    }

    /**
     * Auto-show the floating PIP mirror when the agent browses but that
     * workspace's Browser panel isn't visible to the user (Codex-style: watch it
     * while you work elsewhere, or while another thread is on screen). No-op if
     * the panel is already visible or nothing is bound.
     */
    private maybeAutoShowPip(workspaceId: string | undefined, thread?: { id: string; title?: string }): void {
        try {
            if (!this.hasLiveTarget(workspaceId)) return;
            const ws = workspaceId ?? this.soleWorkspaceId();
            if (isBrowserPanelVisible(ws)) return;
            if (!isAutoPipEnabled()) return;
            showPreviewPip(ws, thread, { auto: true });
        } catch {
            // best effort — the PIP is a nicety, never block navigation
        }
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
            env: environmentOfSession(t.wc.session)?.name ?? 'Default',
        };
    }

    // ---------------------------------------------------------------------
    // Screenshot
    // ---------------------------------------------------------------------

    async screenshot(
        workspaceId: string | undefined,
        opts?: { fullPage?: boolean }
    ): Promise<{ image_base64: string; width: number; height: number; url: string; title: string; bounded: boolean }> {
        const t = this.resolve(workspaceId);
        const metrics = await this.sendCommand(t, 'Page.getLayoutMetrics');
        const source = opts?.fullPage ? metrics.cssContentSize || metrics.contentSize : metrics.cssVisualViewport || metrics.visualViewport;
        // Content sizes carry width/height, viewports clientWidth/clientHeight.
        const dimensions = boundScreenshotSize(source?.width ?? source?.clientWidth ?? 1280, source?.height ?? source?.clientHeight ?? 720);
        // The HD render (a phone on video) lays the page out at 2x; the agent
        // keeps getting the picture it would get from the display itself.
        const hdScale = t.hdRender ? t.hdRender.displayScale / t.hdRender.dsf : 1;
        const clip = {
            x: opts?.fullPage ? 0 : (source?.pageX ?? 0),
            y: opts?.fullPage ? 0 : (source?.pageY ?? 0),
            width: dimensions.sourceWidth,
            height: dimensions.sourceHeight,
            scale: dimensions.scale * hdScale,
        };
        const shot = await this.sendCommand(t, 'Page.captureScreenshot', {
            format: 'png',
            clip,
            captureBeyondViewport: opts?.fullPage === true,
        });
        return {
            image_base64: shot.data,
            width: dimensions.outputWidth,
            height: dimensions.outputHeight,
            url: safeUrl(t.wc),
            title: t.wc.getTitle(),
            bounded: dimensions.bounded,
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
            // The agent's emulation owns the metrics override from here on.
            // Emulation applied on top of the HD render's enlarged element
            // ends up with the wrong input scale (measured), so the HD render
            // is fully torn down first and the agent's params go onto the
            // plain widget, the same way they do with no phone attached.
            t.viewportOverride = true;
            t.viewportParams = undefined;
            await this.setHdRender(t, false);
            await this.settleNow(t);
            t.viewportParams = {
                width: opts.width,
                height: opts.height,
                deviceScaleFactor: opts.deviceScaleFactor ?? (opts.mobile ? 3 : 1),
                mobile: opts.mobile ?? false,
                screenWidth: opts.width,
                screenHeight: opts.height,
            };
            await this.sendCommand(t, 'Emulation.setDeviceMetricsOverride', t.viewportParams);
            this.settleMetrics(t);
            if (opts.mobile) {
                await this.sendCommand(t, 'Emulation.setTouchEmulationEnabled', { enabled: true, maxTouchPoints: 5 });
            }
            if (opts.userAgent) {
                await this.sendCommand(t, 'Emulation.setUserAgentOverride', { userAgent: opts.userAgent });
            }
            return { success: true };
        } catch (e) {
            return { success: false, error: e instanceof Error ? e.message : String(e) };
        }
    }

    async clearViewport(workspaceId?: string): Promise<IabActionResult> {
        try {
            const t = this.resolve(workspaceId);
            await this.sendCommand(t, 'Emulation.clearDeviceMetricsOverride');
            await this.sendCommand(t, 'Emulation.setTouchEmulationEnabled', { enabled: false }).catch(() => {});
            t.viewportOverride = false;
            t.viewportParams = undefined;
            // Enlarging the element while the emulation is still unwinding
            // leaves the page stuck on it (measured), so wait for the native
            // state before a phone still on video gets its HD render back.
            await this.settleNow(t);
            this.applyScreencastDetail(t);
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
            await this.sendCommand(t, 'Runtime.enable').catch(() => {});
            await this.sendCommand(t, 'DOM.enable').catch(() => {});
            await this.sendCommand(t, 'CSS.enable').catch(() => {});
            await this.sendCommand(t, 'Page.enable').catch(() => {});
            await this.sendCommand(t, 'Runtime.addBinding', { name: INSPECT_BINDING }).catch(() => {
                // Binding already registered from a previous session — fine.
            });
            await this.evalInPage(t, IAB_INSPECT_SCRIPT, false);
            return { success: true };
        } catch (e) {
            return { success: false, error: e instanceof Error ? e.message : String(e) };
        }
    }

    // ---------------------------------------------------------------------
    // Bottom-edge pointer reveal (focus-mode floating composer)
    // ---------------------------------------------------------------------

    /**
     * Report when the pointer enters or leaves a band along the bottom of the
     * guest page. Idempotent: re-arming an already-tracked target just updates
     * the callback and band, so a re-render cannot stack listeners.
     */
    async startRevealTracking(
        workspaceId: string | undefined,
        bandPx: number,
        zoneWidthPx: number,
        onChange: (nearBottom: boolean) => void
    ): Promise<IabActionResult> {
        try {
            const t = this.resolve(workspaceId);
            if (t.revealSession) {
                t.revealSession.onChange = onChange;
                await this.evalInPage(t, revealScript(bandPx, zoneWidthPx), false).catch(() => {});
                return { success: true };
            }

            // eslint-disable-next-line @typescript-eslint/no-explicit-any
            const msgHandler = (_event: unknown, method: string, params: any) => {
                if (method === 'Runtime.bindingCalled' && params?.name === REVEAL_BINDING) {
                    t.revealSession?.onChange(String(params.payload ?? '') === '1');
                }
            };
            t.dbg.on('message', msgHandler);
            const session: IabRevealSession = { msgHandler, onChange };
            t.revealSession = session;

            await this.sendCommand(t, 'Runtime.enable').catch(() => {});
            await this.sendCommand(t, 'Page.enable').catch(() => {});
            await this.sendCommand(t, 'Runtime.addBinding', { name: REVEAL_BINDING }).catch(() => {});
            // Re-installed on every document, so a page the user navigates to
            // is tracked too — otherwise the composer stops revealing itself
            // the moment they follow a link, with no sign of why.
            const res = await this.sendCommand(t, 'Page.addScriptToEvaluateOnNewDocument', { source: revealScript(bandPx, zoneWidthPx) }).catch(() => null);
            if (res && typeof res.identifier === 'string') session.scriptId = res.identifier;
            await this.evalInPage(t, revealScript(bandPx, zoneWidthPx), false).catch(() => {});
            return { success: true };
        } catch (e) {
            return { success: false, error: e instanceof Error ? e.message : String(e) };
        }
    }

    /** Stop reporting pointer proximity and remove the in-page listeners. */
    async stopRevealTracking(workspaceId?: string): Promise<IabActionResult> {
        let t: IabTarget;
        try {
            t = this.resolve(workspaceId);
        } catch {
            return { success: true };
        }
        const s = t.revealSession;
        if (!s) return { success: true };
        t.revealSession = undefined;
        try {
            t.dbg.removeListener('message', s.msgHandler);
        } catch {
            // best effort
        }
        if (s.scriptId) {
            await this.sendCommand(t, 'Page.removeScriptToEvaluateOnNewDocument', { identifier: s.scriptId }).catch(() => {});
        }
        await this.evalInPage(t, `window.__almaIabReveal ? (window.__almaIabReveal.cleanup(), true) : true`, false).catch(() => {});
        return { success: true };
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

    /**
     * Highlight an arbitrary PAGE-coordinate rect (a picked region) with the
     * Overlay domain. Converts to viewport coordinates against the current
     * scroll so the box lands on the drawn area wherever the page sits.
     */
    async highlightRect(workspaceId: string | undefined, pageRect: { x: number; y: number; width: number; height: number }): Promise<IabActionResult> {
        try {
            if (!pageRect || !(pageRect.width > 0) || !(pageRect.height > 0)) return { success: false, error: 'empty rect' };
            const t = this.resolve(workspaceId);
            // A page-anchored DOM box, not Overlay.highlightRect: the overlay
            // protocol's coordinate space proved unreliable here, while an
            // absolutely-positioned element sits in plain page CSS pixels —
            // exactly the space the pick recorded — and scrolls with content.
            const x = Math.round(pageRect.x);
            const y = Math.round(pageRect.y);
            const w = Math.round(pageRect.width);
            const h = Math.round(pageRect.height);
            const js =
                `(() => {\n` +
                `  let el = document.getElementById('__almaRegionHi');\n` +
                `  if (!el) {\n` +
                `    el = document.createElement('div');\n` +
                `    el.id = '__almaRegionHi';\n` +
                `    el.style.cssText = 'position:absolute;z-index:2147483646;pointer-events:none;border:1.5px dashed rgba(97,175,239,0.95);background:rgba(97,175,239,0.16);box-sizing:border-box;margin:0;padding:0;';\n` +
                `    document.documentElement.appendChild(el);\n` +
                `  }\n` +
                `  el.style.left = '${x}px'; el.style.top = '${y}px';\n` +
                `  el.style.width = '${w}px'; el.style.height = '${h}px';\n` +
                `  el.style.display = 'block';\n` +
                `  return true;\n` +
                `})()`;
            await this.evalInPage(t, js, false);
            return { success: true };
        } catch (e) {
            return { success: false, error: e instanceof Error ? e.message : String(e) };
        }
    }

    /** Highlight the element matching `selector` with the inspector overlay. */
    async highlightSelector(workspaceId: string | undefined, selector: string): Promise<IabActionResult> {
        try {
            const t = this.resolve(workspaceId);
            await this.sendCommand(t, 'DOM.enable').catch(() => {});
            await this.sendCommand(t, 'Overlay.enable').catch(() => {});
            const doc = await this.sendCommand(t, 'DOM.getDocument', { depth: 0 });
            const rootNodeId = doc?.root?.nodeId;
            if (!rootNodeId) return { success: false, error: 'no document' };
            const found = await this.sendCommand(t, 'DOM.querySelector', { nodeId: rootNodeId, selector });
            const nodeId = found?.nodeId;
            if (!nodeId) {
                await this.sendCommand(t, 'Overlay.hideHighlight').catch(() => {});
                return { success: false, error: 'element not found' };
            }
            await this.sendCommand(t, 'Overlay.highlightNode', {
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
            await this.sendCommand(t, 'Overlay.hideHighlight').catch(() => {});
            // Also drop the injected region-highlight box, if present.
            await this.evalInPage(t, `(() => { const el = document.getElementById('__almaRegionHi'); if (el) el.remove(); return true; })()`, false).catch(
                () => {}
            );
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
        await this.sendCommand(t, 'DOM.getDocument', { depth: 0 }).catch(() => {});

        // eslint-disable-next-line @typescript-eslint/no-explicit-any
        const items: any[] = [];
        for (let i = 0; i < rawItems.length; i++) {
            const el = rawItems[i] || {};
            const message = typeof el.message === 'string' ? el.message : '';
            delete el.message;
            // A thumbnail of what the user actually marked. The card in their
            // message used to describe the pick in metadata alone (`h1 :19
            // 102×28`), which requires the reader to reconstruct from memory
            // what they clicked — a picture of it is the one thing that
            // needs no decoding.
            const cardShot = await this.captureRegionShot(t, el.rect, 360).catch(() => null);
            if (el.kind === 'region') {
                // A user-drawn region has no single DOM node: its provenance is
                // the container/anchors the page script sampled, plus a
                // screenshot of exactly the drawn box.
                const regionShot = await this.captureRegionShot(t, el.rect).catch(() => null);
                items.push({ element: el, message, cssRules: [], inlineStyle: null, regionShot, cardShot });
                continue;
            }
            const prov = await this.resolveCssProvenance(t, s, `window.__almaIabInspectPickedEls[${i}]`);
            items.push({ element: el, message, cssRules: prov.cssRules, inlineStyle: prov.inlineStyle, cardShot });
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
     * Screenshot the guest page cropped to a viewport rect (a picked region).
     * Runs right after the overlay tears itself down, so the capture is clean.
     * Returns a data URL, or null when the rect is off-viewport/empty.
     */
    private async captureRegionShot(
        t: IabTarget,
        rect: { x: number; y: number; width: number; height: number } | undefined,
        maxEdge = 1600
    ): Promise<string | null> {
        if (!rect || !(rect.width > 0) || !(rect.height > 0)) return null;
        // Exactly the picked box, with nothing around it.
        //
        // The thumbnail briefly padded small picks by up to 24px, on the theory
        // that a tiny element needs its surroundings to be recognisable. That
        // theory was wrong in the way that matters: picking a 30×37 emoji
        // captured 78×85 and pulled in the sentence next to it, so the picture
        // showed something the user had explicitly not selected. When the two
        // conflict, the crop follows the selection.
        const capture = await t.wc.capturePage({
            x: Math.max(0, Math.round(rect.x)),
            y: Math.max(0, Math.round(rect.y)),
            width: Math.max(1, Math.round(rect.width)),
            height: Math.max(1, Math.round(rect.height)),
        });
        if (capture.isEmpty()) return null;
        const size = capture.getSize();
        const image =
            Math.max(size.width, size.height) > maxEdge ? capture.resize(size.width >= size.height ? { width: maxEdge } : { height: maxEdge }) : capture;
        return `data:image/png;base64,${image.toPNG().toString('base64')}`;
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
            const evalRes = await this.sendCommand(t, 'Runtime.evaluate', { expression, returnByValue: false });
            const objectId = evalRes?.result?.objectId;
            if (!objectId) return out;
            const desc = await this.sendCommand(t, 'DOM.describeNode', { objectId });
            const backendNodeId = desc?.node?.backendNodeId;
            if (!backendNodeId) return out;
            const pushed = await this.sendCommand(t, 'DOM.pushNodesByBackendIdsToFrontend', { backendNodeIds: [backendNodeId] });
            const nodeId = pushed?.nodeIds?.[0];
            if (!nodeId) return out;
            const matched = await this.sendCommand(t, 'CSS.getMatchedStylesForNode', { nodeId });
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

    // =====================================================================
    // Codex-parity extensions: file upload/download, JS dialogs, clipboard,
    // page/GSuite export, background content fetch, CUA coordinate input,
    // dom_cua. Each mirrors a method on Codex's browser plugin api.json.
    // =====================================================================

    // ---------------------------------------------------------------------
    // File upload — set a <input type=file>'s files via CDP (no OS dialog).
    // ---------------------------------------------------------------------
    async uploadFiles(workspaceId: string | undefined, selector: string, files: string[]): Promise<IabActionResult> {
        try {
            const t = this.resolve(workspaceId);
            const abs = files.map(f => path.resolve(f));
            for (const f of abs) {
                if (!fs.existsSync(f)) return { success: false, error: `File not found: ${f}` };
            }
            await this.sendCommand(t, 'DOM.enable').catch(() => {});
            const doc = await this.sendCommand(t, 'DOM.getDocument', { depth: 0 });
            const rootNodeId = doc?.root?.nodeId;
            if (!rootNodeId) return { success: false, error: 'no document' };
            const found = await this.sendCommand(t, 'DOM.querySelector', { nodeId: rootNodeId, selector });
            const nodeId = found?.nodeId;
            if (!nodeId) return { success: false, error: `No element matches ${selector} (expected an <input type="file">)` };
            await this.sendCommand(t, 'DOM.setFileInputFiles', { files: abs, nodeId });
            return { success: true, value: { files: abs } };
        } catch (e) {
            return { success: false, error: e instanceof Error ? e.message : String(e) };
        }
    }

    // ---------------------------------------------------------------------
    // Download — save a URL to disk using the guest's own (logged-in) session,
    // so cookie-gated downloads work. `downloadMedia` resolves an element's
    // media URL first.
    // ---------------------------------------------------------------------
    private resolveOutPath(outPath: string | undefined, filename: string): string {
        const safe = (filename || 'download').replace(/[/\\]+/g, '_');
        if (outPath) {
            const looksDir = outPath.endsWith('/') || (fs.existsSync(outPath) && fs.statSync(outPath).isDirectory());
            const full = looksDir ? path.join(outPath, safe) : outPath;
            fs.mkdirSync(path.dirname(full), { recursive: true });
            return full;
        }
        const dir = app.getPath('downloads');
        return path.join(dir, safe);
    }

    async download(workspaceId: string | undefined, url: string, outPath?: string): Promise<IabActionResult> {
        let t: IabTarget;
        try {
            t = this.resolve(workspaceId);
        } catch (e) {
            return { success: false, error: e instanceof Error ? e.message : String(e) };
        }
        const sess = t.wc.session;
        return new Promise<IabActionResult>(resolve => {
            let settled = false;
            // eslint-disable-next-line @typescript-eslint/no-explicit-any
            const onWill = (_e: unknown, item: any) => {
                try {
                    const savePath = this.resolveOutPath(outPath, item.getFilename?.() || 'download');
                    item.setSavePath(savePath);
                    item.once('done', (_ev: unknown, state: string) => {
                        done(
                            state === 'completed'
                                ? { success: true, value: { path: savePath, bytes: item.getReceivedBytes?.(), mimeType: item.getMimeType?.() } }
                                : { success: false, error: `download ${state}` }
                        );
                    });
                } catch (err) {
                    done({ success: false, error: err instanceof Error ? err.message : String(err) });
                }
            };
            const done = (r: IabActionResult) => {
                if (settled) return;
                settled = true;
                try {
                    sess.removeListener('will-download', onWill);
                } catch {
                    // best effort
                }
                resolve(r);
            };
            sess.on('will-download', onWill);
            try {
                t.wc.downloadURL(url);
            } catch (err) {
                done({ success: false, error: err instanceof Error ? err.message : String(err) });
            }
            setTimeout(() => done({ success: false, error: 'download timed out (120s)' }), 120_000);
        });
    }

    async downloadMedia(workspaceId: string | undefined, selector: string, outPath?: string): Promise<IabActionResult> {
        try {
            const t = this.resolve(workspaceId);
            const url = await this.evalInPage(
                t,
                `(() => { const el = document.querySelector(${JSON.stringify(selector)}); if (!el) return null; const inner = el.querySelector && el.querySelector('img,video,audio,source'); const u = el.currentSrc || el.src || el.href || el.getAttribute('data-src') || (inner && (inner.currentSrc || inner.src)) || null; return u ? new URL(u, location.href).href : null; })()`
            );
            if (!url) return { success: false, error: `No media URL found on ${selector}` };
            return this.download(workspaceId, url, outPath);
        } catch (e) {
            return { success: false, error: e instanceof Error ? e.message : String(e) };
        }
    }

    // ---------------------------------------------------------------------
    // JavaScript dialogs — capture alert/confirm/prompt/beforeunload and
    // accept/dismiss them (or auto-handle). While watching, Page domain owns
    // dialogs, so an unhandled one blocks the page until `dialog accept|dismiss`.
    // ---------------------------------------------------------------------
    async dialogWatch(workspaceId: string | undefined, auto?: 'accept' | 'dismiss'): Promise<IabActionResult> {
        try {
            const t = this.resolve(workspaceId);
            if (t.dialogSession) {
                t.dialogSession.auto = auto;
                return { success: true, value: { watching: true, auto: auto ?? null } };
            }
            // eslint-disable-next-line @typescript-eslint/no-explicit-any
            const msgHandler = (_event: unknown, method: string, params: any) => {
                const s = t.dialogSession;
                if (!s) return;
                if (method === 'Page.javascriptDialogOpening') {
                    s.pending = { type: params?.type, message: params?.message ?? '', defaultPrompt: params?.defaultPrompt, url: params?.url };
                    if (s.auto) {
                        const accept = s.auto === 'accept';
                        void t.dbg
                            .sendCommand('Page.handleJavaScriptDialog', {
                                accept,
                                ...(accept && params?.type === 'prompt' ? { promptText: params?.defaultPrompt ?? '' } : {}),
                            })
                            .catch(() => {});
                        s.pending = undefined;
                    }
                } else if (method === 'Page.javascriptDialogClosed') {
                    s.pending = undefined;
                }
            };
            t.dbg.on('message', msgHandler);
            t.dialogSession = { msgHandler, auto };
            await this.sendCommand(t, 'Page.enable').catch(() => {});
            return { success: true, value: { watching: true, auto: auto ?? null } };
        } catch (e) {
            return { success: false, error: e instanceof Error ? e.message : String(e) };
        }
    }

    async dialogGet(workspaceId?: string): Promise<IabActionResult> {
        try {
            const t = this.resolve(workspaceId);
            return { success: true, value: t.dialogSession?.pending ?? null };
        } catch (e) {
            return { success: false, error: e instanceof Error ? e.message : String(e) };
        }
    }

    async dialogHandle(workspaceId: string | undefined, accept: boolean, promptText?: string): Promise<IabActionResult> {
        try {
            const t = this.resolve(workspaceId);
            if (!t.dialogSession) await this.dialogWatch(workspaceId);
            await this.sendCommand(t, 'Page.handleJavaScriptDialog', { accept, ...(promptText != null ? { promptText } : {}) });
            if (t.dialogSession) t.dialogSession.pending = undefined;
            return { success: true };
        } catch (e) {
            return { success: false, error: e instanceof Error ? e.message : String(e) };
        }
    }

    async dialogStop(workspaceId?: string): Promise<IabActionResult> {
        try {
            const t = this.resolve(workspaceId);
            const s = t.dialogSession;
            if (s) {
                try {
                    t.dbg.removeListener('message', s.msgHandler);
                } catch {
                    // best effort
                }
                t.dialogSession = undefined;
            }
            return { success: true };
        } catch {
            return { success: true };
        }
    }

    // ---------------------------------------------------------------------
    // Clipboard — read/write the OS clipboard (text + image).
    // ---------------------------------------------------------------------
    clipboardRead(): IabActionResult {
        try {
            const text = electronClipboard.readText();
            const img = electronClipboard.readImage();
            const hasImage = !!img && !img.isEmpty();
            return { success: true, value: { text, hasImage, image_base64: hasImage ? img.toPNG().toString('base64') : undefined } };
        } catch (e) {
            return { success: false, error: e instanceof Error ? e.message : String(e) };
        }
    }

    clipboardWrite(text?: string, imageBase64?: string): IabActionResult {
        try {
            if (imageBase64) {
                electronClipboard.writeImage(nativeImage.createFromBuffer(Buffer.from(imageBase64, 'base64')));
            } else {
                electronClipboard.writeText(text ?? '');
            }
            return { success: true };
        } catch (e) {
            return { success: false, error: e instanceof Error ? e.message : String(e) };
        }
    }

    // ---------------------------------------------------------------------
    // Export the current page to a file: pdf / html / mhtml / md.
    // ---------------------------------------------------------------------
    async exportPage(workspaceId: string | undefined, format: 'pdf' | 'html' | 'mhtml' | 'md', outPath?: string): Promise<IabActionResult> {
        try {
            const t = this.resolve(workspaceId);
            const title = (t.wc.getTitle() || 'page').replace(/[^\w.-]+/g, '_').slice(0, 80) || 'page';
            const dest = this.resolveOutPath(outPath, `${title}.${format}`);
            if (format === 'pdf') {
                const buf = await t.wc.printToPDF({ printBackground: true });
                await fs.promises.writeFile(dest, buf);
            } else if (format === 'mhtml') {
                const snap = await this.sendCommand(t, 'Page.captureSnapshot', { format: 'mhtml' });
                await fs.promises.writeFile(dest, String(snap?.data ?? ''), 'utf8');
            } else if (format === 'html') {
                const html = await this.evalInPage(t, `'<!DOCTYPE html>\\n' + document.documentElement.outerHTML`);
                await fs.promises.writeFile(dest, String(html ?? ''), 'utf8');
            } else {
                const text = await this.evalInPage(
                    t,
                    `(() => { const ttl = document.title || ''; const body = document.body ? document.body.innerText : ''; return (ttl ? '# ' + ttl + '\\n\\n' : '') + body; })()`
                );
                await fs.promises.writeFile(dest, String(text ?? ''), 'utf8');
            }
            return { success: true, value: { path: dest, format, url: safeUrl(t.wc) } };
        } catch (e) {
            return { success: false, error: e instanceof Error ? e.message : String(e) };
        }
    }

    // Export a Google Workspace doc (Docs/Sheets/Slides/Drawings) via its
    // /export URL, downloaded with the logged-in partition's cookies.
    async exportGsuite(workspaceId: string | undefined, type: string, outPath?: string): Promise<IabActionResult> {
        try {
            const t = this.resolve(workspaceId);
            const cur = safeUrl(t.wc);
            const m = cur.match(/https:\/\/docs\.google\.com\/(document|spreadsheets|presentation|drawings)\/d\/([^/]+)/);
            if (!m) return { success: false, error: `Current tab is not a Google Workspace doc (got ${cur || 'about:blank'})` };
            const kind = m[1];
            const id = m[2];
            const allowed: Record<string, string[]> = {
                document: ['pdf', 'docx', 'odt', 'rtf', 'txt', 'html', 'epub', 'md'],
                spreadsheets: ['xlsx', 'ods', 'csv', 'tsv', 'pdf'],
                presentation: ['pptx', 'odp', 'pdf', 'txt'],
                drawings: ['png', 'svg', 'pdf', 'jpeg'],
            };
            if (allowed[kind] && !allowed[kind].includes(type)) {
                return { success: false, error: `${kind} cannot export as "${type}"; allowed: ${allowed[kind].join(', ')}` };
            }
            const exportUrl = `https://docs.google.com/${kind}/d/${id}/export?format=${encodeURIComponent(type)}`;
            return this.download(workspaceId, exportUrl, outPath);
        } catch (e) {
            return { success: false, error: e instanceof Error ? e.message : String(e) };
        }
    }

    // ---------------------------------------------------------------------
    // Background content fetch — load URLs in hidden windows on the logged-in
    // preview partition and extract their content (WebFetch that carries the
    // user's login). Mirrors Codex `browser.tabs.content`.
    // ---------------------------------------------------------------------
    async fetchUrls(
        urls: string[],
        opts?: { html?: boolean; waitMs?: number; timeoutMs?: number; env?: string; workspaceId?: string }
    ): Promise<IabActionResult> {
        // The headless server has no BrowserWindow (the shim's loads nothing
        // and its webContents has no getTitle, alma-releases#710): the native
        // app's hidden web views fetch, else plain HTTP does.
        if (process.env.ALMA_HEADLESS === '1') {
            return { success: true, value: await fetchUrlsHeadless(urls, opts ?? {}, { host: iabNativeHost }) };
        }
        // Whose login: the named environment, else the one the agent's tab is
        // in (a fetch should see what that tab sees), else the default.
        let partition = partitionForEnv(opts?.env ? resolveBrowserEnvironment(opts.env) : DEFAULT_BROWSER_ENV_ID);
        if (!opts?.env) {
            const bound = this.liveTarget(opts?.workspaceId);
            const boundEnv = bound ? environmentOfSession(bound.wc.session) : null;
            if (boundEnv) partition = partitionForEnv(boundEnv.id);
        }
        // eslint-disable-next-line @typescript-eslint/no-explicit-any
        const out: any[] = [];
        for (const url of urls) {
            let win: BrowserWindow | null = null;
            try {
                win = new BrowserWindow({
                    show: false,
                    webPreferences: { partition, sandbox: true, contextIsolation: true },
                });
                const timeoutMs = opts?.timeoutMs ?? 30_000;
                await Promise.race([win.loadURL(url), new Promise((_r, rej) => setTimeout(() => rej(new Error('load timeout')), timeoutMs))]);
                if (opts?.waitMs) await new Promise(r => setTimeout(r, opts.waitMs));
                const title = win.webContents.getTitle();
                const finalUrl = win.webContents.getURL();
                const text = await win.webContents.executeJavaScript(`document.body ? document.body.innerText.slice(0, 40000) : ''`).catch(() => '');
                const html = opts?.html
                    ? await win.webContents.executeJavaScript(`document.documentElement.outerHTML.slice(0, 200000)`).catch(() => '')
                    : undefined;
                out.push({ url, finalUrl, title, text, ...(html !== undefined ? { html } : {}) });
            } catch (e) {
                out.push({ url, error: e instanceof Error ? e.message : String(e) });
            } finally {
                try {
                    win?.destroy();
                } catch {
                    // best effort
                }
            }
        }
        return { success: true, value: out };
    }

    // ---------------------------------------------------------------------
    // CUA (coordinate) input — pixel-precise mouse/keyboard via CDP Input.
    // ---------------------------------------------------------------------
    async cuaMouse(
        workspaceId: string | undefined,
        kind: 'click' | 'double_click' | 'move',
        x: number,
        y: number,
        button: 'left' | 'right' | 'middle' = 'left'
    ): Promise<IabActionResult> {
        try {
            const t = this.resolve(workspaceId);
            await this.sendCommand(t, 'Input.dispatchMouseEvent', { type: 'mouseMoved', x, y });
            if (kind === 'move') return { success: true };
            const clickCount = kind === 'double_click' ? 2 : 1;
            for (let i = 1; i <= clickCount; i++) {
                await this.sendCommand(t, 'Input.dispatchMouseEvent', { type: 'mousePressed', x, y, button, clickCount: i });
                await this.sendCommand(t, 'Input.dispatchMouseEvent', { type: 'mouseReleased', x, y, button, clickCount: i });
            }
            return { success: true };
        } catch (e) {
            return { success: false, error: e instanceof Error ? e.message : String(e) };
        }
    }

    async cuaScroll(workspaceId: string | undefined, x: number, y: number, deltaX: number, deltaY: number): Promise<IabActionResult> {
        try {
            const t = this.resolve(workspaceId);
            await this.sendCommand(t, 'Input.dispatchMouseEvent', { type: 'mouseWheel', x, y, deltaX, deltaY });
            return { success: true };
        } catch (e) {
            return { success: false, error: e instanceof Error ? e.message : String(e) };
        }
    }

    async cuaType(workspaceId: string | undefined, text: string): Promise<IabActionResult> {
        try {
            const t = this.resolve(workspaceId);
            await this.sendCommand(t, 'Input.insertText', { text });
            return { success: true };
        } catch (e) {
            return { success: false, error: e instanceof Error ? e.message : String(e) };
        }
    }

    async cuaKeypress(workspaceId: string | undefined, keys: string[]): Promise<IabActionResult> {
        try {
            const t = this.resolve(workspaceId);
            const MODS: Record<string, number> = { alt: 1, control: 2, ctrl: 2, meta: 4, cmd: 4, command: 4, shift: 8 };
            let modifiers = 0;
            const finalKeys: string[] = [];
            for (const raw of keys) {
                const k = raw.trim();
                if (!k) continue;
                const mod = MODS[k.toLowerCase()];
                if (mod) modifiers |= mod;
                else finalKeys.push(k);
            }
            if (finalKeys.length === 0) return { success: false, error: 'No non-modifier key to press' };
            for (const k of finalKeys) {
                const info = keyInfo(k);
                const base = { modifiers, key: info.key, code: info.code, windowsVirtualKeyCode: info.vk, nativeVirtualKeyCode: info.vk };
                await this.sendCommand(t, 'Input.dispatchKeyEvent', {
                    type: info.text && modifiers === 0 ? 'keyDown' : 'rawKeyDown',
                    ...base,
                    ...(info.text ? { text: info.text } : {}),
                });
                await this.sendCommand(t, 'Input.dispatchKeyEvent', { type: 'keyUp', ...base });
            }
            return { success: true };
        } catch (e) {
            return { success: false, error: e instanceof Error ? e.message : String(e) };
        }
    }

    // ---------------------------------------------------------------------
    // dom_cua — snapshot interactable elements with refs (e1, e2…) + boxes,
    // then click/type by ref (clicks the box center via CDP Input).
    // ---------------------------------------------------------------------
    async getVisibleDom(workspaceId?: string): Promise<IabActionResult> {
        try {
            const t = this.resolve(workspaceId);
            await this.ensureEngine(t);
            const value = await this.evalInPage(t, `window.__almaIab.snapshot()`);
            const map = new Map<string, { x: number; y: number; w: number; h: number }>();
            if (Array.isArray(value)) {
                for (const el of value) if (el?.ref && el.box) map.set(el.ref, el.box);
            }
            t.domRefs = map;
            return { success: true, value };
        } catch (e) {
            return { success: false, error: e instanceof Error ? e.message : String(e) };
        }
    }

    async domClick(workspaceId: string | undefined, ref: string): Promise<IabActionResult> {
        const t = this.resolve(workspaceId);
        const box = t.domRefs?.get(ref);
        if (!box) return { success: false, error: `Unknown ref "${ref}"; run get-visible-dom first` };
        return this.cuaMouse(workspaceId, 'click', Math.round(box.x + box.w / 2), Math.round(box.y + box.h / 2));
    }

    async domType(workspaceId: string | undefined, ref: string, text: string): Promise<IabActionResult> {
        const clickRes = await this.domClick(workspaceId, ref);
        if (!clickRes.success) return clickRes;
        return this.cuaType(workspaceId, text);
    }

    // ---------------------------------------------------------------------
    // Picture-in-Picture frame source — a small JPEG of the current page, polled
    // by the floating PIP window to mirror the in-app browser live (Codex's
    // Computer Use "Picture in Picture").
    // ---------------------------------------------------------------------
    async pipFrame(workspaceId?: string): Promise<{ success: boolean; image_base64?: string; url?: string; title?: string; error?: string }> {
        try {
            const t = this.resolve(workspaceId);
            // Change-driven CDP screencast: the poll just reads the buffered latest
            // frame (instant, no per-request CDP round-trip); frames only arrive when
            // the page actually paints. Falls back to a one-shot capture until the
            // first screencast frame lands so the PIP never shows blank.
            this.ensureScreencast(t);
            t.screencast!.pip = true;
            if (t.screencast?.latest) {
                return { success: true, image_base64: t.screencast.latest, url: safeUrl(t.wc), title: t.wc.getTitle() };
            }
            // Under emulation a capture without a clip leaves the renderer
            // scaling input (see captureHdFrame); clip to the page viewport
            // at 1/dpfactor so the image comes out at CSS size.
            const hd = t.hdRender && t.hdRender.width > 0 ? t.hdRender : null;
            const emu = hd
                ? { width: hd.width, height: hd.height, dsf: hd.dsf }
                : t.viewportParams
                  ? { width: t.viewportParams.width, height: t.viewportParams.height, dsf: t.viewportParams.deviceScaleFactor }
                  : null;
            const native = this.displayScaleFor(t);
            const dpfactor = emu ? (emu.dsf || native) / native : 1;
            const clip = emu && emu.width > 0 ? { x: 0, y: 0, width: emu.width, height: emu.height, scale: 1 / dpfactor } : undefined;
            const shot = await this.sendCommand(t, 'Page.captureScreenshot', {
                format: 'jpeg',
                quality: 55,
                optimizeForSpeed: true,
                ...(clip ? { clip } : {}),
            });
            return { success: true, image_base64: shot?.data, url: safeUrl(t.wc), title: t.wc.getTitle() };
        } catch (e) {
            return { success: false, error: e instanceof Error ? e.message : String(e) };
        }
    }

    /**
     * Feed a viewer every screencast frame of this workspace's browser (the
     * phone's live Browser tab). Starts the screencast if nothing else has, and
     * replays the latest frame at once so the viewer never opens blank. The
     * returned function detaches the viewer and stops the screencast when no
     * PIP window or other viewer still wants it.
     */
    subscribeFrames(workspaceId: string | undefined, cb: (frame: IabFrame) => void, options: { hd?: boolean } = {}): () => void {
        const t = this.resolve(workspaceId);
        this.ensureScreencast(t);
        const session = t.screencast!;
        session.subscribers.add(cb);
        if (options.hd) session.hd.add(cb);
        this.applyScreencastDetail(t);
        if (session.latestFrame) {
            try {
                cb(session.latestFrame);
            } catch {
                // viewer's problem
            }
        }
        return () => {
            const s = t.screencast;
            if (!s) return;
            s.subscribers.delete(cb);
            s.hd.delete(cb);
            if (!s.pip && s.subscribers.size === 0) this.stopPipStream(t);
            else this.applyScreencastDetail(t);
        };
    }

    /**
     * Switch a live viewer between the screencast's own frames (1024x768,
     * JPEG 55: what the JPEG-over-WebSocket path can afford) and HD: the page
     * at its full device resolution, captured with Page.captureScreenshot on
     * every paint the screencast reports. The phone asks for HD once its
     * WebRTC video is up: the H.264 encoder reads these frames, so a 1024px
     * source made the stream soft no matter how good the link was. (A
     * screencast cannot do this itself: Chromium sizes its frames in CSS
     * pixels, so maxWidth above the viewport buys nothing.) The capture has
     * only the pixels the Mac renders: a window on a 2x display yields a 2x
     * frame, one on a 1x display stays 1x. Emulating a higher scale factor
     * is no way out: a <webview> guest cannot grow its surface, and the
     * capture comes back tiled 2x2 instead.
     */
    setFrameDetail(workspaceId: string | undefined, cb: (frame: IabFrame) => void, hd: boolean): void {
        let t: IabTarget;
        try {
            t = this.resolve(workspaceId);
        } catch {
            return;
        }
        const s = t.screencast;
        if (!s || !s.subscribers.has(cb)) return;
        if (hd) s.hd.add(cb);
        else s.hd.delete(cb);
        this.applyScreencastDetail(t);
    }

    /** Give viewers that just switched to HD a sharp first frame at once. */
    private applyScreencastDetail(t: IabTarget): void {
        const s = t.screencast;
        if (!s) return;
        void this.setHdRender(t, s.hd.size > 0);
        if (s.hd.size === 0) return;
        this.captureHdFrame(t);
    }

    /**
     * Render the guest at 2x while HD viewers are attached. A capture only has
     * the pixels the Mac paints, and on a 1x display that is a 1024x768 page
     * however good the phone's link is. So the renderer enlarges the <webview>
     * element (2x on a 1x display) and scales it back down with a CSS
     * transform, and the guest is told to lay out at deviceScaleFactor 2 in
     * its original CSS size: the page still sees the same viewport, the Mac
     * sidebar still shows the same picture, but the surface now holds 2x the
     * pixels and captures come back at 2048x1536. Device emulation keeps
     * every coordinate in CSS pixels (CDP input, layout metrics, the phone's
     * taps) and lives in the debugger session, so nothing about the page or
     * its origin is changed or persisted; it ends with the last HD viewer.
     * A display that is already 2x needs none of this.
     */
    private setHdRender(t: IabTarget, on: boolean): Promise<void> {
        if (t.wc.isDestroyed()) return Promise.resolve();
        const host = t.wc.hostWebContents;
        if (on) {
            if (t.hdRender || t.viewportOverride || !host || host.isDestroyed()) return Promise.resolve();
            const displayScale = this.displayScaleFor(t);
            const dsf = 2;
            const factor = dsf / displayScale;
            if (factor <= 1.01) return Promise.resolve();
            t.metricsGen = (t.metricsGen ?? 0) + 1;
            t.hdRender = { factor, displayScale, dsf, width: 0, height: 0 };
            console.log(`[iab-hd] on factor=${factor} (${t.workspaceId})`);
            host.send('iab:hd-render', { webContentsId: t.webContentsId, factor });
            return Promise.resolve();
        }
        if (!t.hdRender) return Promise.resolve();
        t.hdRender = undefined;
        console.log(`[iab-hd] off agent=${!!t.viewportOverride} (${t.workspaceId})`);
        if (!host || host.isDestroyed()) {
            return this.sendCommand(t, 'Emulation.clearDeviceMetricsOverride').catch(() => {});
        }
        // Order matters. A guest resize that lands shortly after a clear
        // re-applies the last override it was given (measured: the page came
        // back at DPR 2 with no command sent), so the shrink must follow an
        // override that is harmless to re-apply: the agent's own emulation
        // when one is active, otherwise the all-zero override that follows
        // the widget's size at the display's scale. The clear proper waits
        // for the renderer's word that the shrunk element has painted.
        const t0 = Date.now();
        const neutral = t.viewportParams
            ? Promise.resolve()
            : this.sendCommand(t, 'Emulation.setDeviceMetricsOverride', { width: 0, height: 0, deviceScaleFactor: 0, mobile: false }).catch(() => {});
        return neutral
            .then(
                () =>
                    new Promise<void>(resolve => {
                        if (host.isDestroyed()) return resolve();
                        host.send('iab:hd-render', { webContentsId: t.webContentsId, factor: 1 });
                        const waiters = (t.hdShrinkWaiters ??= []);
                        const timer = setTimeout(done, 500);
                        function done() {
                            clearTimeout(timer);
                            const i = waiters.indexOf(done);
                            if (i >= 0) waiters.splice(i, 1);
                            resolve();
                        }
                        waiters.push(done);
                    })
            )
            .then(async () => {
                if (t.wc.isDestroyed()) return;
                console.log(`[iab-hd] shrunk after ${Date.now() - t0}ms (${t.workspaceId})`);
                if (!t.viewportParams) await this.sendCommand(t, 'Emulation.clearDeviceMetricsOverride').catch(() => {});
                this.settleMetrics(t);
            });
    }

    private displayScaleFor(t: IabTarget): number {
        // Dev only: pretend the window sits on a display of this scale, so
        // the HD render (which only engages on 1x displays) can be exercised
        // on a Retina-only Mac.
        const forced = app.isPackaged ? 0 : Number(process.env.ALMA_IAB_DISPLAY_SCALE) || 0;
        if (forced > 0) return forced;
        const host = t.wc.isDestroyed() ? null : t.wc.hostWebContents;
        const win = host && !host.isDestroyed() ? BrowserWindow.fromWebContents(host) : null;
        return Math.max(1, win ? screen.getDisplayMatching(win.getBounds()).scaleFactor : 1);
    }

    // A guest resize (the HD element growing or shrinking) can bring back
    // the override that was in force before it, after a newer one was sent
    // (measured: the page read DPR 1 right after a clear and DPR 2 a moment
    // later, with nothing sent in between; and the agent's 390px emulation
    // outlived its clear once the element grew). Read the page back a few
    // times after each transition and re-assert what the current state
    // says should be in force: the HD render, the agent's emulation, or
    // nothing.
    private settleMetrics(t: IabTarget): void {
        const gen = (t.metricsGen = (t.metricsGen ?? 0) + 1);
        const delays = [150, 400, 1200];
        const check = async (attempt: number) => {
            if (t.metricsGen !== gen) return;
            const ok = await this.checkMetricsOnce(t, attempt);
            if (ok || t.metricsGen !== gen) return;
            if (attempt + 1 < delays.length) setTimeout(() => void check(attempt + 1), delays[attempt + 1]);
        };
        setTimeout(() => void check(0), delays[0]);
    }

    // The awaited form: returns once the page agrees with the intended
    // state, or after a few tries.
    private async settleNow(t: IabTarget): Promise<void> {
        const gen = (t.metricsGen = (t.metricsGen ?? 0) + 1);
        const delays = [0, 100, 250, 500];
        for (let attempt = 0; attempt < delays.length; attempt++) {
            if (delays[attempt] > 0) await new Promise(r => setTimeout(r, delays[attempt]));
            if (t.metricsGen !== gen) return;
            if (await this.checkMetricsOnce(t, attempt)) return;
        }
    }

    // One read-back of the page against the intended metrics; re-asserts
    // them when they differ. Resolves true when the page agrees.
    private async checkMetricsOnce(t: IabTarget, attempt: number): Promise<boolean> {
        if (t.wc.isDestroyed()) return true;
        const hd = t.hdRender;
        const intended = hd
            ? hd.width > 0
                ? { dpr: hd.dsf, width: hd.width, params: { width: hd.width, height: hd.height, deviceScaleFactor: hd.dsf, mobile: false } }
                : null // enlarging; the renderer's report will set it
            : t.viewportParams
              ? { dpr: t.viewportParams.deviceScaleFactor || this.displayScaleFor(t), width: t.viewportParams.width || 0, params: t.viewportParams }
              : { dpr: this.displayScaleFor(t), width: 0, params: null };
        if (!intended) return true;
        let dpr = 0;
        let width = 0;
        try {
            const r = await this.sendCommand(t, 'Runtime.evaluate', { expression: '[devicePixelRatio, innerWidth]', returnByValue: true });
            [dpr, width] = (r?.result?.value as [number, number]) ?? [0, 0];
        } catch {
            return true;
        }
        const ok = Math.abs(dpr - intended.dpr) < 0.01 && (intended.width === 0 || width === intended.width);
        if (ok) return true;
        console.log(
            `[iab-hd] settle #${attempt}: page at ${dpr}x${width}, re-asserting ${intended.params ? `${intended.params.width}x${intended.params.height}@${intended.params.deviceScaleFactor}` : 'clear'} (${t.workspaceId})`
        );
        // Re-sending the same override is a no-op at the browser end
        // (measured: three identical sets left the page as it was), so
        // step through a different state first.
        if (intended.params) {
            await this.sendCommand(t, 'Emulation.clearDeviceMetricsOverride').catch(() => {});
            await this.sendCommand(t, 'Emulation.setDeviceMetricsOverride', intended.params).catch(() => {});
        } else {
            await this.sendCommand(t, 'Emulation.setDeviceMetricsOverride', { width: 0, height: 0, deviceScaleFactor: 0, mobile: false }).catch(() => {});
            await this.sendCommand(t, 'Emulation.clearDeviceMetricsOverride').catch(() => {});
        }
        return false;
    }

    // The renderer's word on the HD element: its box size while enlarged
    // (the page keeps laying out at that size), 0x0 once it is back to normal.
    setHdViewport(webContentsId: number, width: number, height: number): void {
        const t = [...this.targets.values()].find(x => x.webContentsId === webContentsId);
        if (!t) return;
        if (!(width > 0 && height > 0)) {
            for (const done of (t.hdShrinkWaiters ?? []).splice(0)) done();
            return;
        }
        console.log(`[iab-hd] box ${Math.round(width)}x${Math.round(height)} hd=${!!t.hdRender} (${t.workspaceId})`);
        const hd = t.hdRender;
        if (!hd) return;
        const w = Math.max(1, Math.round(width));
        const h = Math.max(1, Math.round(height));
        if (hd.width === w && hd.height === h) return;
        hd.width = w;
        hd.height = h;
        void this.sendCommand(t, 'Emulation.setDeviceMetricsOverride', { width: w, height: h, deviceScaleFactor: hd.dsf, mobile: false })
            .then(() => {
                this.settleMetrics(t);
                this.captureHdFrame(t);
            })
            .catch(() => {});
    }

    /**
     * Take the device-resolution capture for the HD viewers. One at a time:
     * a paint that lands mid-capture is remembered and captured once this one
     * returns, so the viewers always end on the current state of the page.
     */
    private captureHdFrame(t: IabTarget): void {
        const s = t.screencast;
        if (!s || s.hd.size === 0 || t.viewportParams) return;
        if (s.hdBusy || (t.metricsHold ?? 0) > 0) {
            s.hdDirty = true;
            return;
        }
        s.hdBusy = true;
        s.hdDirty = false;
        // With device emulation on, a capture without a clip is taken under
        // a temporary `scale` of emulated/native DPR (Chromium's
        // PageHandler::CaptureScreenshot), and the renderer kept applying
        // that scale to input after the capture: taps landed at half their
        // coordinates under the HD render and at a third under a 3x mobile
        // emulation. A clip keeps scale at 1 and, sized to the page viewport,
        // asks for a widget size equal to the enlarged element, so nothing
        // is resized either.
        const hd = t.hdRender && t.hdRender.width > 0 ? t.hdRender : null;
        const clip = hd ? { x: 0, y: 0, width: hd.width, height: hd.height, scale: 1 } : undefined;
        void this.sendCommand(t, 'Page.captureScreenshot', { format: 'jpeg', quality: 80, optimizeForSpeed: true, ...(clip ? { clip } : {}) })
            .then(shot => {
                if (t.screencast !== s || typeof shot?.data !== 'string') return;
                const base = s.latestFrame;
                const frame: IabFrame = { data: shot.data, width: base?.width ?? 0, height: base?.height ?? 0 };
                for (const sub of s.hd) {
                    if (!s.subscribers.has(sub)) continue;
                    try {
                        sub(frame);
                    } catch {
                        // one slow viewer must not stall the others
                    }
                }
            })
            .catch(() => {})
            .finally(() => {
                s.hdBusy = false;
                if (s.hdDirty && t.screencast === s) this.captureHdFrame(t);
            });
    }

    /** Start a screencast on this target (idempotent) buffering the latest JPEG frame. */
    private ensureScreencast(t: IabTarget): void {
        if (t.screencast) return;
        const session: IabScreencastSession = {
            pip: false,
            subscribers: new Set(),
            hd: new Set(),
            // eslint-disable-next-line @typescript-eslint/no-explicit-any
            msgHandler: (_e: unknown, method: string, params: any) => {
                if (method !== 'Page.screencastFrame') return;
                session.latest = params?.data;
                // Ack so Chromium keeps sending frames.
                try {
                    void this.sendCommand(t, 'Page.screencastFrameAck', { sessionId: params.sessionId }).catch(() => {});
                } catch {
                    // best effort
                }
                if (typeof params?.data !== 'string') return;
                const meta = params?.metadata ?? {};
                // Under the HD render's device-scale emulation the metadata
                // reports the enlarged element, not the page's own viewport.
                const hd = t.hdRender && t.hdRender.width > 0 ? t.hdRender : null;
                const frame: IabFrame = {
                    data: params.data,
                    width: hd ? hd.width : Number(meta.deviceWidth) || 0,
                    height: hd ? hd.height : Number(meta.deviceHeight) || 0,
                };
                session.latestFrame = frame;
                // The agent's emulation (setViewport) cannot be captured at
                // device resolution without resizing the widget per paint,
                // so while it is on the HD viewers take the screencast's own
                // frame like everyone else.
                const hdCapture = session.hd.size > 0 && !t.viewportParams;
                for (const sub of session.subscribers) {
                    if (hdCapture && session.hd.has(sub)) continue;
                    try {
                        sub(frame);
                    } catch {
                        // one slow viewer must not stall the others
                    }
                }
                // The page painted: refresh the HD viewers from a real capture.
                if (hdCapture) this.captureHdFrame(t);
            },
        };
        t.screencast = session;
        t.dbg.on('message', session.msgHandler);
        try {
            void this.sendCommand(t, 'Page.enable').catch(() => {});
            // The main window is transparent on macOS, so a guest page that sets
            // no background composites to transparent, and JPEG has no alpha:
            // every screencast frame painted those areas black (black bars
            // beside narrow pages in the PIP and on the phone). Neither
            // Emulation.setDefaultBackgroundColorOverride nor
            // webContents.setBackgroundColor reaches the guest compositor, but
            // a user-origin stylesheet on <html> does; a page with its own
            // background paints over it, exactly as a normal browser would.
            const paintBackground = () => {
                if (t.wc.isDestroyed()) return;
                void t.wc.insertCSS('html{background:#fff}', { cssOrigin: 'user' }).catch(() => {});
            };
            session.paintBackground = paintBackground;
            paintBackground();
            t.wc.on('dom-ready', paintBackground);
            void this.sendCommand(t, 'Page.startScreencast', {
                format: 'jpeg',
                quality: 55,
                maxWidth: 1024,
                maxHeight: 768,
                everyNthFrame: 1,
            }).catch(() => {});
        } catch {
            // best effort — pipFrame falls back to one-shot capture
        }
    }

    private stopPipStream(t: IabTarget, opts: { keepGuestStreaming?: boolean } = {}): void {
        if (!t.screencast) return;
        if (!opts.keepGuestStreaming) {
            void this.setHdRender(t, false);
            try {
                void this.sendCommand(t, 'Page.stopScreencast').catch(() => {});
            } catch {
                // best effort
            }
        }
        try {
            if (t.screencast.paintBackground && !t.wc.isDestroyed()) t.wc.removeListener('dom-ready', t.screencast.paintBackground);
        } catch {
            // best effort
        }
        try {
            t.dbg.removeListener('message', t.screencast.msgHandler);
        } catch {
            // best effort
        }
        t.screencast = undefined;
    }

    /**
     * The PIP window closed (or the Browser panel became visible): stop the
     * screencast unless a live viewer is still watching it.
     */
    stopPipStreamFor(workspaceId?: string): void {
        try {
            const t = this.resolve(workspaceId);
            if (!t.screencast) return;
            t.screencast.pip = false;
            if (t.screencast.subscribers.size === 0) this.stopPipStream(t);
        } catch {
            // no target — nothing to stop
        }
    }

    /** The single live target's workspace id, or undefined if 0 or >1 are open. */
    soleWorkspaceId(): string | undefined {
        const live = [...this.targets.values()].filter(t => !t.wc.isDestroyed() && !isViewerKey(t.workspaceId));
        return live.length === 1 ? live[0].workspaceId : undefined;
    }

    // ---------------------------------------------------------------------
    // Direct access for the Browser* tools (browserManager), which drive the
    // agent's sidebar tab with the guest's own WebContents (already logged in
    // via the imported Chrome profile) instead of a throwaway window.
    // ---------------------------------------------------------------------

    /** True if a live in-app browser is bound for this workspace (or the sole one). */
    hasLiveTarget(workspaceId?: string): boolean {
        try {
            this.resolve(workspaceId);
            return true;
        } catch {
            return false;
        }
    }

    /**
     * The guest WebContents of the bound in-app browser, so a tool can drive the
     * visible sidebar tab directly (executeJavaScript / loadURL). Returns null
     * when no browser is open — callers fall back to their hidden-window path.
     */
    toolWebContents(workspaceId?: string): WebContents | null {
        try {
            return this.resolve(workspaceId).wc;
        } catch {
            return null;
        }
    }
}

// Map a key name to the CDP Input.dispatchKeyEvent fields. Covers common named
// keys + single printable characters; unknown keys pass through best-effort.
export function keyInfo(key: string): { key: string; code: string; vk: number; text?: string } {
    const named: Record<string, { key: string; code: string; vk: number; text?: string }> = {
        // Enter carries a character: a keyDown without `text` never produces
        // the keypress that submits a form or sends a chat message, so the
        // agent's (and the phone's) Enter landed as a silent no-op on inputs.
        Enter: { key: 'Enter', code: 'Enter', vk: 13, text: '\r' },
        Tab: { key: 'Tab', code: 'Tab', vk: 9 },
        Escape: { key: 'Escape', code: 'Escape', vk: 27 },
        Backspace: { key: 'Backspace', code: 'Backspace', vk: 8 },
        Delete: { key: 'Delete', code: 'Delete', vk: 46 },
        ArrowUp: { key: 'ArrowUp', code: 'ArrowUp', vk: 38 },
        ArrowDown: { key: 'ArrowDown', code: 'ArrowDown', vk: 40 },
        ArrowLeft: { key: 'ArrowLeft', code: 'ArrowLeft', vk: 37 },
        ArrowRight: { key: 'ArrowRight', code: 'ArrowRight', vk: 39 },
        Home: { key: 'Home', code: 'Home', vk: 36 },
        End: { key: 'End', code: 'End', vk: 35 },
        PageUp: { key: 'PageUp', code: 'PageUp', vk: 33 },
        PageDown: { key: 'PageDown', code: 'PageDown', vk: 34 },
        Space: { key: ' ', code: 'Space', vk: 32, text: ' ' },
    };
    if (named[key]) return named[key];
    if (key.length === 1) {
        const up = key.toUpperCase();
        const isAlpha = up >= 'A' && up <= 'Z';
        const isDigit = key >= '0' && key <= '9';
        const code = isAlpha ? 'Key' + up : isDigit ? 'Digit' + key : '';
        return { key, code, vk: up.charCodeAt(0), text: key };
    }
    return { key, code: '', vk: 0 };
}

const INSPECT_BINDING = '__almaIabInspectReport';
const REVEAL_BINDING = '__almaIabRevealReport';

/**
 * Bottom-edge pointer tracking for the focus-mode floating composer.
 *
 * The guest page is a separate WebContents: pointer moves over it never reach
 * the host renderer, so a composer that reveals itself on proximity cannot see
 * the proximity it reacts to. This runs INSIDE the page and reports only the
 * crossings — near ⇄ far — never a stream of coordinates.
 *
 * Reported in the page's own viewport terms. The composer floats above the
 * page's bottom edge, so "near the bottom of the page" and "near the composer"
 * are the same place.
 */
function revealScript(bandPx: number, zoneWidthPx: number): string {
    return `(() => {
        const band = ${Math.max(1, Math.round(bandPx))};
        const zone = ${Math.max(1, Math.round(zoneWidthPx))};
        if (window.__almaIabReveal) { window.__almaIabReveal.band = band; window.__almaIabReveal.zone = zone; return true; }
        const state = { band, zone, near: false };
        const report = next => {
            if (next === state.near) return;
            state.near = next;
            try { window.${REVEAL_BINDING}(next ? '1' : '0'); } catch {}
        };
        // The composer is centred over this page, so its neighbourhood is
        // "centred, this wide" — no window coordinates need to cross over.
        const onMove = e => report(
            window.innerHeight - e.clientY <= state.band &&
            Math.abs(e.clientX - window.innerWidth / 2) <= state.zone / 2
        );
        const onLeave = () => report(false);
        window.addEventListener('pointermove', onMove, { capture: true, passive: true });
        window.addEventListener('pointerleave', onLeave, { capture: true, passive: true });
        window.addEventListener('blur', onLeave);
        state.cleanup = () => {
            window.removeEventListener('pointermove', onMove, { capture: true });
            window.removeEventListener('pointerleave', onLeave, { capture: true });
            window.removeEventListener('blur', onLeave);
            delete window.__almaIabReveal;
        };
        window.__almaIabReveal = state;
        return true;
    })()`;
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
export const IAB_PAGE_ENGINE = `(() => {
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
  box.style.cssText = 'position:fixed;z-index:' + Z + ';pointer-events:none;border:1.5px solid rgba(97,175,239,0.9);background:rgba(97,175,239,0.12);border-radius:4px;display:none;box-sizing:border-box;margin:0;padding:0;box-shadow:0 0 0 3px rgba(97,175,239,0.16),0 6px 20px rgba(40,90,160,0.24);';
  const badge = document.createElement('div');
  badge.style.cssText = 'position:fixed;z-index:' + Z + ';pointer-events:none;background:rgba(24,28,34,0.92);color:#dcdfe4;font:600 11px/1.6 ui-monospace,SFMono-Regular,Menlo,monospace;padding:2px 8px;border-radius:7px;border:1px solid rgba(255,255,255,0.08);display:none;max-width:70vw;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;box-shadow:0 6px 18px rgba(0,0,0,0.45);-webkit-backdrop-filter:blur(8px);backdrop-filter:blur(8px);margin:0;';
  document.documentElement.appendChild(box);
  document.documentElement.appendChild(badge);
  // Freeform region marquee (drag in pick phase): dashed box, page-anchored.
  const marquee = document.createElement('div');
  marquee.style.cssText = 'position:fixed;z-index:' + Z + ';pointer-events:none;border:1.5px dashed rgba(97,175,239,0.95);background:rgba(97,175,239,0.10);display:none;box-sizing:border-box;margin:0;padding:0;';
  document.documentElement.appendChild(marquee);
  let dragStart = null;    // {x,y viewport at mousedown; px,py page coords}
  let marqueeOn = false;   // true once the drag passed the slop threshold
  let suppressClick = false; // swallow the click that follows a marquee mouseup
  const prevCursor = document.documentElement.style.cursor;
  document.documentElement.style.cursor = 'crosshair';
  let current = null;   // element under the cursor (pick phase)
  let picked = null;    // element being annotated right now
  let pickedRect = null; // where it was when picked (snapRect)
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
    '.alma-eip-panel{position:fixed;z-index:2147483647;display:none;flex-direction:column;gap:11px;width:302px;max-width:92vw;padding:14px;box-sizing:border-box;color:#dcdfe4;text-align:left;font-family:-apple-system,BlinkMacSystemFont,"SF Pro Text","Segoe UI",Roboto,sans-serif;font-size:13px;line-height:1.5;background:rgba(33,37,43,0.94);border:1px solid rgba(255,255,255,0.11);border-radius:16px;box-shadow:0 16px 44px -18px rgba(0,0,0,0.6),0 4px 12px -8px rgba(0,0,0,0.4);-webkit-backdrop-filter:blur(24px) saturate(1.4);backdrop-filter:blur(24px) saturate(1.4);}',
    '.alma-eip-panel.alma-eip-dock{left:0;right:0;bottom:18px;top:auto;margin-inline:auto;}',
    '.alma-eip-panel.alma-eip-in{animation:almaEipIn .22s cubic-bezier(0.16,1,0.3,1);}',
    '@keyframes almaEipIn{from{opacity:0;transform:translateY(9px) scale(0.965);}to{opacity:1;transform:none;}}',
    '.alma-eip-head{display:flex;align-items:center;gap:8px;min-width:0;padding:0 2px;}',
    '.alma-eip-ico{flex:none;display:inline-flex;align-items:center;justify-content:center;width:15px;height:15px;color:#61afef;}',
    '.alma-eip-ico svg{width:15px;height:15px;display:block;}',
    '.alma-eip-panel.alma-eip-dock .alma-eip-ico{animation:almaEipPulse 1.9s ease-in-out infinite;}',
    '@keyframes almaEipPulse{0%,100%{opacity:1;transform:scale(1);}50%{opacity:0.5;transform:scale(0.88);}}',
    '.alma-eip-tag{flex:1;min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;font-family:ui-monospace,"SF Mono",Menlo,monospace;font-size:11.5px;letter-spacing:0.2px;color:#8b92a4;}',
    '.alma-eip-panel.alma-eip-dock .alma-eip-tag{font-family:inherit;font-size:12.5px;letter-spacing:0.1px;color:#c1c6d0;}',
    '.alma-eip-close{flex:none;width:22px;height:22px;margin-right:-3px;padding:0;border-radius:7px;display:inline-flex;align-items:center;justify-content:center;color:#8b92a4;background:transparent;border:none;cursor:pointer;font-size:17px;line-height:1;transition:background .14s ease,color .14s ease;}',
    '.alma-eip-close:hover{background:rgba(255,255,255,0.09);color:#dcdfe4;}',
    '.alma-eip-input{width:100%;box-sizing:border-box;resize:none;min-height:68px;max-height:180px;background:rgba(255,255,255,0.045);color:#dcdfe4;caret-color:#61afef;border:1px solid rgba(255,255,255,0.11);border-radius:11px;padding:10px 12px;font:inherit;outline:none;transition:border-color .16s ease,box-shadow .16s ease,background .16s ease;}',
    '.alma-eip-input::placeholder{color:#6b7383;}',
    '.alma-eip-input:focus{border-color:rgba(97,175,239,0.5);background:rgba(255,255,255,0.06);box-shadow:0 0 0 3px rgba(97,175,239,0.12);}',
    '.alma-eip-panel.alma-eip-dock .alma-eip-input,.alma-eip-panel.alma-eip-dock .alma-eip-add{display:none;}',
    '.alma-eip-list{display:none;flex-direction:column;gap:5px;max-height:150px;overflow-y:auto;margin:-1px 0;}',
    '.alma-eip-row{display:flex;align-items:center;gap:8px;padding:6px 6px 6px 8px;border-radius:9px;background:rgba(255,255,255,0.04);border:1px solid rgba(255,255,255,0.06);cursor:pointer;transition:background .14s ease,border-color .14s ease;}',
    '.alma-eip-row:hover{background:rgba(255,255,255,0.075);border-color:rgba(97,175,239,0.4);}',
    '.alma-eip-rn{flex:none;width:18px;height:18px;border-radius:6px;display:inline-flex;align-items:center;justify-content:center;font:700 10.5px/1 inherit;color:#c9e3fb;background:rgba(97,175,239,0.18);border:1px solid rgba(97,175,239,0.32);}',
    '.alma-eip-rsel{flex:none;max-width:92px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;font-family:ui-monospace,"SF Mono",Menlo,monospace;font-size:11px;color:#8b92a4;}',
    '.alma-eip-rnote{flex:1;min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;color:#9ba3b4;font-size:12px;}',
    '.alma-eip-rx{flex:none;width:19px;height:19px;border-radius:6px;display:inline-flex;align-items:center;justify-content:center;color:#8b92a4;background:transparent;border:none;cursor:pointer;font-size:15px;line-height:1;transition:background .14s ease,color .14s ease;}',
    '.alma-eip-rx:hover{background:rgba(181,107,111,0.2);color:#cf8b8f;}',
    '.alma-eip-foot{display:flex;align-items:center;gap:8px;justify-content:flex-end;}',
    '.alma-eip-btn{display:inline-flex;align-items:center;gap:6px;appearance:none;-webkit-appearance:none;cursor:pointer;font:600 12.5px/1 inherit;letter-spacing:0.2px;border-radius:10px;padding:8px 14px;border:1px solid transparent;transition:transform .12s ease,background .16s ease,color .16s ease,box-shadow .16s ease,opacity .16s ease,filter .16s ease;}',
    '.alma-eip-btn:active:not(:disabled){filter:brightness(0.94);}',
    '.alma-eip-btn:disabled{cursor:default;opacity:0.5;}',
    '.alma-eip-add{margin-right:auto;}',
    '.alma-eip-ghost{background:transparent;color:#8b92a4;}',
    '.alma-eip-ghost:hover:not(:disabled){background:rgba(255,255,255,0.07);color:#dcdfe4;}',
    '.alma-eip-primary{color:#0c111a;background:#61afef;}',
    '.alma-eip-primary:hover:not(:disabled){background:#7bbcf3;}',
    '.alma-eip-primary:disabled{background:rgba(255,255,255,0.055);color:#5f6a7e;transform:none;box-shadow:none;opacity:1;}',
    '.alma-eip-btn svg{width:13px;height:13px;display:block;}',
    '.alma-eip-panel.alma-eip-light{color:#252a33;background:rgba(252,252,254,0.97);border:1px solid rgba(0,0,0,0.10);box-shadow:0 16px 44px -18px rgba(0,0,0,0.28),0 4px 12px -8px rgba(0,0,0,0.16);}',
    '.alma-eip-light .alma-eip-tag{color:#6b7280;}',
    '.alma-eip-light.alma-eip-dock .alma-eip-tag{color:#3d4450;}',
    '.alma-eip-light .alma-eip-close{color:#6b7280;}',
    '.alma-eip-light .alma-eip-close:hover{background:rgba(0,0,0,0.06);color:#252a33;}',
    '.alma-eip-light .alma-eip-input{background:rgba(0,0,0,0.04);color:#1f2430;border-color:rgba(0,0,0,0.12);caret-color:#3b82d9;}',
    '.alma-eip-light .alma-eip-input::placeholder{color:#9aa1ad;}',
    '.alma-eip-light .alma-eip-input:focus{background:rgba(0,0,0,0.05);border-color:rgba(59,130,217,0.55);box-shadow:0 0 0 3px rgba(59,130,217,0.14);}',
    '.alma-eip-light .alma-eip-row{background:rgba(0,0,0,0.035);border-color:rgba(0,0,0,0.07);}',
    '.alma-eip-light .alma-eip-row:hover{background:rgba(0,0,0,0.06);border-color:rgba(59,130,217,0.45);}',
    '.alma-eip-light .alma-eip-rsel{color:#6b7280;}',
    '.alma-eip-light .alma-eip-rnote{color:#57606c;}',
    '.alma-eip-light .alma-eip-rn{color:#2563a8;background:rgba(59,130,217,0.12);border-color:rgba(59,130,217,0.3);}',
    '.alma-eip-light .alma-eip-ghost{color:#6b7280;}',
    '.alma-eip-light .alma-eip-ghost:hover:not(:disabled){background:rgba(0,0,0,0.06);color:#252a33;}',
    '.alma-eip-light .alma-eip-rx:hover{background:rgba(180,60,66,0.12);color:#b53c42;}',
    '.alma-eip-light .alma-eip-primary{color:#ffffff;background:#3b82d9;}',
    '.alma-eip-light .alma-eip-primary:hover:not(:disabled){background:#4f8fde;}',
    '.alma-eip-light .alma-eip-primary:disabled{background:rgba(0,0,0,0.05);color:#9aa1ad;}'
  ].join('');
  (document.head || document.documentElement).appendChild(styleEl);

  // The panel ships dark-glass styling; over a LIGHT page that reads as a
  // washed-out gray blob. Sample the page background's luminance once at
  // inject time and flip to the light variant when the page is light.
  function pageIsLight() {
    try {
      const parse = function (bg) {
        if (!bg || bg.indexOf('rgb') !== 0) return null;
        const parts = bg.slice(bg.indexOf('(') + 1, bg.indexOf(')')).split(',').map(function (x) { return parseFloat(x); });
        if (parts.length >= 4 && parts[3] <= 0.4) return null; // (semi)transparent
        return parts;
      };
      const c = parse(getComputedStyle(document.body).backgroundColor) || parse(getComputedStyle(document.documentElement).backgroundColor);
      if (!c) return true; // unstyled pages default to white
      return 0.2126 * c[0] + 0.7152 * c[1] + 0.0722 * c[2] > 140;
    } catch (e) { return true; }
  }

  const panel = document.createElement('div');
  panel.className = 'alma-eip-panel' + (pageIsLight() ? ' alma-eip-light' : '');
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

  // A user-drawn region masquerading as a pickable element: it carries a
  // PAGE-anchored rect and quacks like an element for the few methods the
  // pick/edit flow needs (getBoundingClientRect keeps it glued to content
  // while scrolling).
  function makeRegion(pr) {
    return {
      __almaRegion: true,
      pageRect: pr,
      getBoundingClientRect: function () {
        const l = pr.x - scrollX, t = pr.y - scrollY;
        return { x: l, y: t, left: l, top: t, width: pr.width, height: pr.height, right: l + pr.width, bottom: t + pr.height };
      }
    };
  }

  function shortLabel(el) {
    if (el.__almaRegion) return 'region ' + Math.round(el.pageRect.width) + '\u00d7' + Math.round(el.pageRect.height);
    let s = el.tagName.toLowerCase();
    if (el.id) s += '#' + el.id;
    else if (el.classList.length) s += '.' + [...el.classList].slice(0, 3).join('.');
    return s;
  }

  function boxTo(el) {
    const r = el.getBoundingClientRect();
    box.style.borderStyle = el.__almaRegion ? 'dashed' : 'solid';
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
    if (dragStart && !(e.buttons & 1)) {
      // The button was released OUTSIDE the guest (we never saw mouseup):
      // abandon the drag instead of leaving a stuck marquee behind.
      dragStart = null;
      if (marqueeOn) { marqueeOn = false; marquee.style.display = 'none'; badge.style.display = 'none'; }
    }
    if (dragStart && (e.buttons & 1)) {
      const dx = e.clientX - dragStart.x, dy = e.clientY - dragStart.y;
      if (marqueeOn || Math.abs(dx) > 5 || Math.abs(dy) > 5) {
        marqueeOn = true;
        box.style.display = 'none';
        // Page-anchor the start corner so scrolling mid-drag stays correct.
        const sx = dragStart.px - scrollX, sy = dragStart.py - scrollY;
        const left = Math.min(sx, e.clientX), top = Math.min(sy, e.clientY);
        const w = Math.abs(e.clientX - sx), h = Math.abs(e.clientY - sy);
        marquee.style.display = 'block';
        marquee.style.left = left + 'px'; marquee.style.top = top + 'px';
        marquee.style.width = w + 'px'; marquee.style.height = h + 'px';
        badge.style.display = 'block';
        badge.textContent = '\u2b1a ' + Math.round(w) + '\u00d7' + Math.round(h);
        badge.style.left = Math.max(4, left) + 'px';
        badge.style.top = (top > 26 ? top - 24 : Math.min(innerHeight - 24, top + h + 4)) + 'px';
        return;
      }
    }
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
    pickedRect = snapRect(el);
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

  // A region's provenance is structural: the smallest element fully
  // containing it, plus sampled elements inside — the coding agent locates
  // source by those anchors (and the main process attaches a screenshot of
  // exactly this box).
  function regionPayload(reg) {
    const r = reg.getBoundingClientRect();
    const clampX = function (v) { return Math.min(Math.max(v, 0), innerWidth - 1); };
    const clampY = function (v) { return Math.min(Math.max(v, 0), innerHeight - 1); };
    const pts = [
      [r.left + r.width / 2, r.top + r.height / 2],
      [r.left + r.width * 0.25, r.top + r.height * 0.25],
      [r.left + r.width * 0.75, r.top + r.height * 0.25],
      [r.left + r.width * 0.25, r.top + r.height * 0.75],
      [r.left + r.width * 0.75, r.top + r.height * 0.75]
    ];
    const seen = new Set();
    const anchors = [];
    for (const pt of pts) {
      const el = document.elementFromPoint(clampX(pt[0]), clampY(pt[1]));
      if (!el || isOwn(el) || panel.contains(el) || el === marquee || seen.has(el)) continue;
      seen.add(el);
      const er = el.getBoundingClientRect();
      anchors.push({ selector: cssPath(el), label: shortLabel(el), rect: { x: er.x, y: er.y, width: er.width, height: er.height } });
      if (anchors.length >= 5) break;
    }
    let container = document.elementFromPoint(clampX(r.left + r.width / 2), clampY(r.top + r.height / 2));
    while (container && container !== document.body && container !== document.documentElement) {
      const cr = container.getBoundingClientRect();
      if (cr.left <= r.left + 1 && cr.top <= r.top + 1 && cr.right >= r.right - 1 && cr.bottom >= r.bottom - 1) break;
      container = container.parentElement;
    }
    const hasContainer = container && container !== document.documentElement && !isOwn(container);
    const containerSel = hasContainer ? (container === document.body ? 'body' : cssPath(container)) : '';
    return {
      kind: 'region',
      selector: containerSel,
      tag: 'region',
      id: null,
      classes: [],
      role: null,
      text: hasContainer ? String(container.innerText || '').trim().replace(/\\s+/g, ' ').slice(0, 200) : '',
      html: '',
      rect: { x: r.left, y: r.top, width: r.width, height: r.height },
      pageRect: reg.pageRect,
      attrs: {},
      react: hasContainer ? reactInfo(container) : null,
      anchors: anchors,
      container: hasContainer ? { selector: containerSel, label: shortLabel(container) } : null
    };
  }

  // Where a picked element was: a page that re-renders before Attach
  // drops it from the document, and its own rect is then all zeros.
  function snapRect(el) {
    const r = el.getBoundingClientRect();
    return { x: r.x, y: r.y, width: r.width, height: r.height, sx: scrollX, sy: scrollY };
  }

  function payloadFor(el, saved) {
    if (el.__almaRegion) return regionPayload(el);
    let r = el.getBoundingClientRect();
    let sx = scrollX, sy = scrollY;
    if (el.isConnected === false && saved) { r = saved; sx = saved.sx; sy = saved.sy; }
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
      pageRect: { x: r.x + sx, y: r.y + sy, width: r.width, height: r.height },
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
    window.removeEventListener('dragstart', onNativeDrag, true);
    window.removeEventListener('selectstart', onNativeDrag, true);
    window.removeEventListener('click', onClick, true);
    window.removeEventListener('keydown', onKey, true);
    window.removeEventListener('scroll', repositionAll, true);
    window.removeEventListener('resize', repositionAll, true);
    try { box.remove(); badge.remove(); marquee.remove(); panel.remove(); styleEl.remove(); } catch (e) {}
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
    if (editIndex >= 0) {
      queue[editIndex].message = msg;
      if (queue[editIndex].el.isConnected !== false) queue[editIndex].rect = snapRect(queue[editIndex].el);
    } else {
      queue.push({ el: picked, message: msg, rect: picked.isConnected === false ? pickedRect : snapRect(picked) });
      editIndex = queue.length - 1;
    }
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
    const items = queue.map(function (q) { const p = payloadFor(q.el, q.rect); p.message = q.message; return p; });
    cleanup();
    report({ items: items });
  }

  function cancelAll() { cleanup(); report({ cancelled: true }); }

  // Native drag-and-drop must never start while picking: a REAL mouse drag
  // that begins on an <img> or <a> otherwise turns into HTML5 DnD and the
  // page stops receiving mousemove/mouseup — the marquee would go dead.
  // (Synthetic-event tests can't reproduce this; only real mice hit it.)
  function onNativeDrag(e) { swallow(e); }

  // Capture-phase page guards: swallow everything the guest page would react
  // to, but let anything aimed at our panel through so the inputs work.
  // mousedown/mouseup additionally run the marquee drag lifecycle: press
  // arms a potential drag, movement past the slop threshold turns it into a
  // region marquee (onMove), release commits the region into the same
  // edit/queue flow an element click uses.
  function onDown(e) {
    if (inPanel(e.target)) return;
    if (e.type === 'pointerdown') {
      // NEVER preventDefault pointerdown: per the Pointer Events spec,
      // canceling it suppresses ALL compatibility mouse events for the
      // interaction (mousedown/mousemove/mouseup — only click survives),
      // which kills the marquee drag for real mice while synthetic-event
      // tests pass. Stopping propagation is enough to shield the page.
      if (e.stopImmediatePropagation) e.stopImmediatePropagation(); else e.stopPropagation();
      return;
    }
    swallow(e);
    if (e.type === 'mousedown' && phase === 'pick' && e.button === 0) {
      dragStart = { x: e.clientX, y: e.clientY, px: e.clientX + scrollX, py: e.clientY + scrollY };
      return;
    }
    if (e.type === 'mouseup' && dragStart) {
      const start = dragStart;
      dragStart = null;
      if (!marqueeOn) return;
      marqueeOn = false;
      marquee.style.display = 'none';
      badge.style.display = 'none';
      suppressClick = true;   // the click event that follows must not element-pick
      const ex = e.clientX + scrollX, ey = e.clientY + scrollY;
      const x = Math.min(start.px, ex), y = Math.min(start.py, ey);
      const w = Math.abs(ex - start.px), h = Math.abs(ey - start.py);
      if (w >= 12 && h >= 12) enterEdit(makeRegion({ x: x, y: y, width: w, height: h }));
    }
  }

  function onClick(e) {
    if (inPanel(e.target)) return;
    swallow(e);
    if (suppressClick) { suppressClick = false; return; }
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
  window.addEventListener('dragstart', onNativeDrag, true);
  window.addEventListener('selectstart', onNativeDrag, true);
  window.addEventListener('click', onClick, true);
  window.addEventListener('keydown', onKey, true);
  window.addEventListener('scroll', repositionAll, true);
  window.addEventListener('resize', repositionAll, true);

  window.__almaIabInspect = { cleanup };
  return true;
})()`;

export const iabManager = new IabManager();
