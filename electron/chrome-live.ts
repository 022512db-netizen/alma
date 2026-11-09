/**
 * Remote Browser: a tab of this computer's real Chrome, shown and driven
 * from another device: `/ws/chrome?tab=<chrome tab id>`.
 *
 * Some pages only work here (Chrome's sign-ins, a dev server on this
 * computer's localhost). The Chrome Relay extension already gives the
 * server CDP on any tab (chromeRelayManager.sendCDP); this socket runs a
 * Page screencast on one tab and turns the viewer's taps, scrolls and
 * typing into CDP input on it, so a phone or another desktop browses with
 * this Chrome as if it were its own. Nothing else on the screen shows, and
 * it needs no Screen Recording permission.
 *
 * The wire is /ws/iab's (iab-live.ts), so the clients' live-browser views
 * serve both: frames carry the viewport's CSS size, input comes back in
 * CSS pixels of that viewport.
 *   mac -> viewer : {type:'status', bound, url?, title?, loading?, error?}
 *                   {type:'page', url, title, loading}
 *                   {type:'frame', data, width, height, seq}
 *                   {type:'viewport', width, height}
 *                   {type:'tabs', tabs:[{id, url, title, loading, pinned, agent}], activeId}
 *                   {type:'error', message}
 *                   {type:'rtc', state:'unavailable'}   // JPEG only for now
 *   viewer -> mac : tap, double_tap, scroll, text, key, navigate, back,
 *                   forward, reload, tab{action:view|close|new}
 *
 * Tabs: the strip lists the tabs opened for remote viewing (open-url, the
 * strip's "+") plus the one being viewed, not every tab of the user's Chrome.
 */

import type { WebSocket } from 'ws';
import { resolveTypedAddress } from './iab-live';
import { keyInfo } from './tools/iabManager';

/** What this needs of chromeRelayManager (a fake in tests). */
export interface ChromeRelay {
    isConnected(): boolean;
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    sendCDP(tabId: number, method: string, params?: any): Promise<any>;
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    onCDPEvent(method: string, listener: (params: any, tabId?: number) => void): void;
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    offCDPEvent(method: string, listener: (params: any, tabId?: number) => void): void;
    listTabs(): Promise<{ id: number; url: string; title: string; status?: string; pinned?: boolean }[]>;
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    sendRequest(method: string, params?: any): Promise<any>;
}

export interface ChromeFrame {
    data: string;
    width: number;
    height: number;
}

const MIN_FRAME_INTERVAL_MS = 66;
const MAX_BUFFERED_BYTES = 1_500_000;
/** How often the strip and the page's title are re-read from Chrome. */
const POLL_MS = 1_500;
/** A tab Chrome is not painting (behind another window) still shows something. */
const STILL_AFTER_MS = 1_200;
const SCREENCAST = { format: 'jpeg', quality: 60, maxWidth: 1600, maxHeight: 1600, everyNthFrame: 1 };

/** Tabs opened for remote viewing, shown in the viewer's strip. */
const remoteTabs = new Set<number>();

export function rememberRemoteTab(id: number): void {
    remoteTabs.add(id);
}

const MOD_ALT = 1;
const MOD_CTRL = 2;
const MOD_META = 4;
const MOD_SHIFT = 8;

/** Chrome's editing commands for the shortcuts a page never sees as keys
 *  (a dispatched ⌘A is only a key event; the selection needs `selectAll`). */
const CHORD_COMMANDS: Record<string, string[]> = {
    a: ['selectAll'],
    c: ['copy'],
    x: ['cut'],
    v: ['paste'],
    z: ['undo'],
    'shift+z': ['redo'],
    ArrowLeft: ['moveToBeginningOfLine'],
    ArrowRight: ['moveToEndOfLine'],
    'shift+ArrowLeft': ['moveToBeginningOfLineAndModifySelection'],
    'shift+ArrowRight': ['moveToEndOfLineAndModifySelection'],
    Backspace: ['deleteToBeginningOfLine'],
};

/** "cmd+shift+z" → the key, CDP's modifier bits and editing commands; a bare
 *  key ("Enter", "a") has none. cmd/meta and ctrl both pick the commands, so
 *  a viewer on any system edits the page the way it expects. */
export function chordOf(chord: string): { key: string; modifiers: number; commands: string[] } {
    const parts = chord.length > 1 ? chord.split('+') : [chord];
    // "+" itself, or a chord ending in it ("cmd++").
    const key = parts.pop() || '+';
    let modifiers = 0;
    for (const m of parts.map(p => p.toLowerCase())) {
        if (m === 'cmd' || m === 'meta') modifiers |= MOD_META;
        else if (m === 'ctrl' || m === 'control') modifiers |= MOD_CTRL;
        else if (m === 'alt' || m === 'opt' || m === 'option') modifiers |= MOD_ALT;
        else if (m === 'shift') modifiers |= MOD_SHIFT;
    }
    const k = key.length === 1 ? key.toLowerCase() : key;
    const commands = modifiers & (MOD_META | MOD_CTRL) && !(modifiers & MOD_ALT) ? (CHORD_COMMANDS[(modifiers & MOD_SHIFT ? 'shift+' : '') + k] ?? []) : [];
    return { key: key.length === 1 && modifiers & ~MOD_SHIFT ? key.toLowerCase() : key, modifiers, commands };
}

/** A blank tab reads as a new tab (an empty address), not about:blank. */
const shownUrl = (u?: string) => (!u || u === 'about:blank' ? '' : u);

/** Opens url in a new tab of this computer's Chrome, for a viewer elsewhere. */
export async function openChromeTab(relay: ChromeRelay, url: string): Promise<number> {
    const tab = await relay.sendRequest('tabs.create', { url, active: true });
    if (typeof tab?.id !== 'number') throw new Error('Chrome did not open a tab');
    remoteTabs.add(tab.id);
    return tab.id;
}

// One screencast per tab, shared by everyone watching it: a second
// startScreencast would steal the first's, and stopping it for one viewer
// would freeze the others.
interface Cast {
    subscribers: Set<(f: ChromeFrame) => void>;
    last: ChromeFrame | null;
    stop: () => void;
}
const casts = new Map<number, Cast>();

function subscribeCast(relay: ChromeRelay, tabId: number, onFrame: (f: ChromeFrame) => void, onError: (e: unknown) => void): () => void {
    let cast = casts.get(tabId);
    if (!cast) {
        const c: Cast = { subscribers: new Set(), last: null, stop: () => {} };
        // eslint-disable-next-line @typescript-eslint/no-explicit-any
        const onCastFrame = (p: any, from?: number) => {
            if (from !== tabId || !p) return;
            relay.sendCDP(tabId, 'Page.screencastFrameAck', { sessionId: p.sessionId }).catch(() => {});
            const m = p.metadata || {};
            const frame = { data: String(p.data || ''), width: Math.round(m.deviceWidth || 0), height: Math.round(m.deviceHeight || 0) };
            if (!frame.data || frame.width <= 0 || frame.height <= 0) return;
            c.last = frame;
            for (const s of c.subscribers) s(frame);
        };
        relay.onCDPEvent('Page.screencastFrame', onCastFrame);
        // A tab Chrome is not painting sends no screencast frames at all;
        // one screenshot shows where it is until it paints again.
        const still = setTimeout(() => {
            if (c.last || !casts.has(tabId)) return;
            void stillFrame(relay, tabId).then(f => {
                if (f && !c.last) {
                    c.last = f;
                    for (const s of c.subscribers) s(f);
                }
            });
        }, STILL_AFTER_MS);
        c.stop = () => {
            clearTimeout(still);
            relay.offCDPEvent('Page.screencastFrame', onCastFrame);
            relay.sendCDP(tabId, 'Page.stopScreencast', {}).catch(() => {});
        };
        casts.set(tabId, c);
        cast = c;
        (async () => {
            await relay.sendCDP(tabId, 'Page.enable', {}).catch(() => {});
            // Chrome paints only the visible tab of a window.
            await relay.sendCDP(tabId, 'Page.bringToFront', {}).catch(() => {});
            await relay.sendCDP(tabId, 'Page.startScreencast', SCREENCAST);
        })().catch(onError);
    } else if (cast.last) {
        onFrame(cast.last);
    }
    const c = cast;
    c.subscribers.add(onFrame);
    return () => {
        c.subscribers.delete(onFrame);
        if (c.subscribers.size === 0 && casts.get(tabId) === c) {
            casts.delete(tabId);
            c.stop();
        }
    };
}

async function stillFrame(relay: ChromeRelay, tabId: number): Promise<ChromeFrame | null> {
    try {
        const metrics = await relay.sendCDP(tabId, 'Page.getLayoutMetrics', {});
        const vp = metrics?.cssVisualViewport || metrics?.cssLayoutViewport || metrics?.layoutViewport;
        const shot = await relay.sendCDP(tabId, 'Page.captureScreenshot', { format: 'jpeg', quality: 60 });
        const width = Math.round(vp?.clientWidth || 0);
        const height = Math.round(vp?.clientHeight || 0);
        if (!shot?.data || width <= 0 || height <= 0) return null;
        return { data: shot.data, width, height };
    } catch {
        return null;
    }
}

export function attachChromeLiveSocket(ws: WebSocket, firstTab: number, relay: ChromeRelay): void {
    let closed = false;
    let tabId = firstTab;
    let seq = 0;
    let viewportW = 0;
    let viewportH = 0;
    let lastSentAt = 0;
    let pending: ChromeFrame | null = null;
    let flushTimer: NodeJS.Timeout | null = null;
    let unsubscribe: (() => void) | null = null;
    let pendingUrl: string | null = null;
    let page = { url: '', title: '', loading: false };
    let tabsKey = '';
    remoteTabs.add(firstTab);

    const send = (msg: Record<string, unknown>) => {
        if (closed || ws.readyState !== ws.OPEN) return;
        try {
            ws.send(JSON.stringify(msg));
        } catch {
            // closing
        }
    };

    const sendFrame = (frame: ChromeFrame) => {
        if (closed) return;
        if (frame.width !== viewportW || frame.height !== viewportH) {
            viewportW = frame.width;
            viewportH = frame.height;
            send({ type: 'viewport', width: frame.width, height: frame.height });
        }
        if (ws.bufferedAmount > MAX_BUFFERED_BYTES) {
            pending = frame;
            if (!flushTimer) flushTimer = setTimeout(flush, 50);
            return;
        }
        lastSentAt = Date.now();
        pending = null;
        seq += 1;
        send({ type: 'frame', data: frame.data, width: frame.width, height: frame.height, seq });
    };
    const flush = () => {
        flushTimer = null;
        if (pending) sendFrame(pending);
    };
    const onFrame = (frame: ChromeFrame) => {
        const wait = MIN_FRAME_INTERVAL_MS - (Date.now() - lastSentAt);
        if (wait <= 0 && !flushTimer) {
            sendFrame(frame);
            return;
        }
        pending = frame;
        if (!flushTimer) flushTimer = setTimeout(flush, Math.max(wait, 10));
    };

    const fail = (e: unknown) => send({ type: 'error', message: e instanceof Error ? e.message : String(e) });

    const sendPage = (next: { url: string; title: string; loading: boolean }) => {
        if (pendingUrl) next = { url: pendingUrl, title: '', loading: true };
        if (next.url === page.url && next.title === page.title && next.loading === page.loading) return;
        page = next;
        send({ type: 'page', ...page });
    };

    /** Re-reads the strip and the viewed tab from Chrome; false when the tab is gone. */
    const refresh = async (): Promise<boolean> => {
        let all;
        try {
            all = await relay.listTabs();
        } catch {
            return true;
        }
        if (closed) return true;
        const open = new Set(all.map(t => t.id));
        for (const id of remoteTabs) if (!open.has(id)) remoteTabs.delete(id);
        const strip = all.filter(t => remoteTabs.has(t.id) || t.id === tabId);
        const tabs = strip.map(t => ({
            id: String(t.id),
            url: shownUrl(t.url),
            title: t.title || '',
            loading: t.status === 'loading',
            pinned: !!t.pinned,
            agent: false,
        }));
        const key = JSON.stringify([tabs, tabId]);
        if (key !== tabsKey) {
            tabsKey = key;
            send({ type: 'tabs', tabs, activeId: String(tabId) });
        }
        const cur = all.find(t => t.id === tabId);
        if (!cur) return false;
        sendPage({ url: shownUrl(cur.url), title: cur.title || '', loading: cur.status === 'loading' });
        return true;
    };

    const bind = async (id: number) => {
        unsubscribe?.();
        unsubscribe = null;
        tabId = id;
        viewportW = viewportH = 0;
        pending = null;
        page = { url: '', title: '', loading: false };
        if (!relay.isConnected()) {
            send({ type: 'status', bound: false, error: 'Chrome Relay is not connected' });
            return;
        }
        const alive = await refresh();
        if (closed || tabId !== id) return;
        if (!alive) {
            send({ type: 'status', bound: false, error: 'The tab was closed' });
            return;
        }
        unsubscribe = subscribeCast(relay, id, onFrame, fail);
        send({ type: 'status', bound: true, ...page });
    };

    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    const onNavigated = (p: any, from?: number) => {
        if (from !== tabId || p?.frame?.parentId) return;
        pendingUrl = null;
        sendPage({ url: String(p?.frame?.url || page.url), title: page.title, loading: true });
    };
    const onLoaded = (_p: unknown, from?: number) => {
        if (from !== tabId) return;
        pendingUrl = null;
        void refresh();
    };
    relay.onCDPEvent('Page.frameNavigated', onNavigated);
    relay.onCDPEvent('Page.loadEventFired', onLoaded);
    relay.onCDPEvent('Page.navigatedWithinDocument', onLoaded);

    const poll = setInterval(() => {
        if (!relay.isConnected()) return;
        void refresh().then(alive => {
            if (!alive && unsubscribe) {
                unsubscribe();
                unsubscribe = null;
                send({ type: 'status', bound: false, error: 'The tab was closed' });
            }
        });
    }, POLL_MS);

    void bind(firstTab);

    const cdp = (method: string, params: Record<string, unknown> = {}) => relay.sendCDP(tabId, method, params);
    const num = (v: unknown) => (typeof v === 'number' && Number.isFinite(v) ? v : 0);
    const click = async (x: number, y: number, count: number) => {
        await cdp('Input.dispatchMouseEvent', { type: 'mouseMoved', x, y });
        for (let n = 1; n <= count; n++) {
            await cdp('Input.dispatchMouseEvent', { type: 'mousePressed', x, y, button: 'left', buttons: 1, clickCount: n });
            await cdp('Input.dispatchMouseEvent', { type: 'mouseReleased', x, y, button: 'left', buttons: 0, clickCount: n });
        }
    };
    const historyStep = async (by: -1 | 1) => {
        const h = await cdp('Page.getNavigationHistory');
        const entry = h?.entries?.[num(h?.currentIndex) + by];
        if (entry) await cdp('Page.navigateToHistoryEntry', { entryId: entry.id });
    };

    const handle = async (msg: Record<string, unknown>) => {
        switch (msg.type) {
            case 'tap':
                return click(num(msg.x), num(msg.y), 1);
            case 'double_tap':
                return click(num(msg.x), num(msg.y), 2);
            case 'scroll':
                return cdp('Input.dispatchMouseEvent', { type: 'mouseWheel', x: num(msg.x), y: num(msg.y), deltaX: num(msg.dx), deltaY: num(msg.dy) });
            case 'text':
                if (typeof msg.text === 'string' && msg.text) await cdp('Input.insertText', { text: msg.text });
                return;
            case 'key': {
                if (typeof msg.key !== 'string' || !msg.key) return;
                const { key, modifiers, commands } = chordOf(msg.key);
                const info = keyInfo(key);
                const base = { key: info.key, code: info.code, windowsVirtualKeyCode: info.vk, nativeVirtualKeyCode: info.vk, modifiers };
                // A chord types nothing: ⌘A selects, it does not insert an "a".
                const text = modifiers & ~MOD_SHIFT ? undefined : info.text;
                await cdp('Input.dispatchKeyEvent', {
                    type: text ? 'keyDown' : 'rawKeyDown',
                    ...base,
                    ...(text ? { text } : {}),
                    ...(commands.length ? { commands } : {}),
                });
                await cdp('Input.dispatchKeyEvent', { type: 'keyUp', ...base });
                return;
            }
            case 'navigate': {
                if (typeof msg.url !== 'string') return;
                const url = resolveTypedAddress(msg.url);
                pendingUrl = url;
                send({ type: 'page', url, title: '', loading: true });
                try {
                    await cdp('Page.navigate', { url });
                } catch (e) {
                    pendingUrl = null;
                    throw e;
                }
                return;
            }
            case 'back':
                return historyStep(-1);
            case 'forward':
                return historyStep(1);
            case 'reload':
                return cdp('Page.reload', {});
            case 'tab': {
                const id = Number(msg.id);
                if (msg.action === 'view' && Number.isSafeInteger(id)) return bind(id);
                if (msg.action === 'close' && Number.isSafeInteger(id)) {
                    remoteTabs.delete(id);
                    await relay.sendCDP(id, 'Page.close', {}).catch(() => {});
                    if (id === tabId) {
                        const next = [...remoteTabs].pop();
                        if (next !== undefined) await bind(next);
                        else {
                            unsubscribe?.();
                            unsubscribe = null;
                            send({ type: 'status', bound: false });
                        }
                    }
                    await refresh();
                    return;
                }
                if (msg.action === 'new') {
                    const url = typeof msg.url === 'string' && msg.url.trim() ? resolveTypedAddress(msg.url) : 'about:blank';
                    return bind(await openChromeTab(relay, url));
                }
                return;
            }
            case 'rtc_start':
                send({ type: 'rtc', state: 'unavailable' });
                return;
            default:
                return;
        }
    };

    let queue: Promise<unknown> = Promise.resolve();
    ws.on('message', raw => {
        let msg: Record<string, unknown>;
        try {
            msg = JSON.parse(String(raw));
        } catch {
            return;
        }
        if (!msg || typeof msg !== 'object') return;
        // One at a time, in the order sent: a tap is several CDP calls, and
        // the Enter typed after it must not reach the page before them.
        queue = queue.then(() => handle(msg)).catch(fail);
    });

    ws.on('close', () => {
        closed = true;
        clearInterval(poll);
        if (flushTimer) clearTimeout(flushTimer);
        relay.offCDPEvent('Page.frameNavigated', onNavigated);
        relay.offCDPEvent('Page.loadEventFired', onLoaded);
        relay.offCDPEvent('Page.navigatedWithinDocument', onLoaded);
        unsubscribe?.();
        unsubscribe = null;
    });
}
