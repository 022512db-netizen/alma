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
 *                   {type:'frame', data, width, height, seq, scrolled, sy?}
 *                   {type:'scrolled', id}       // scrolls shown without a new frame
 *                   {type:'extent', maxY}       // how far the page scrolls (DIP)
 *                   {type:'viewport', width, height}
 *                   {type:'tabs', tabs:[{id, url, title, loading, pinned, agent}], activeId}
 *                   {type:'error', message}
 *                   {type:'rtc', state:'unavailable'}   // JPEG only for now
 *                   {type:'audio', data, rate, channels, codec}  // with audio=1
 *   viewer -> mac : tap, double_tap, scroll{x, y, dx, dy, id?}, text, key, navigate, back,
 *                   forward, reload, tab{action:view|close|new},
 *                   frame_ack{seq}, view_size{width, height, scale}
 *
 * Size: a viewer that sends `view_size` (the CSS size of the room it has
 * for the page, a phone's portrait screen) gets the tab laid out at that
 * size, as a mobile viewport, the way DevTools' device mode does it: the
 * page then fills the phone instead of being the desktop window's wide
 * strip shrunk to its width. The tab goes back to its window's size when
 * that viewer leaves it (or another viewer asks for its own size).
 *
 * Frames: a viewer that connects with `ack=1` acknowledges each frame it
 * has taken in, and only a few unacknowledged frames are on their way at
 * once (the newest one waits, the ones it replaces are dropped). Without
 * it the frames pile up wherever the road is slowest (the relay, in front
 * of a viewer's slow downlink, where this side's bufferedAmount never sees
 * them): the page shows seconds late, and the next tab opened waits behind
 * the last one's frames before its first message arrives.
 *
 * Scrolling: a viewer that numbers its scrolls (`id`, rising) moves the
 * page under the finger itself and lets the frames catch up; each frame
 * says the last of those scrolls it shows (chrome-live-scroll.ts).
 *
 * Sound: a viewer that connects with `audio=1` also gets what the tab plays
 * (chrome-live-audio.ts), in chunks of about 85ms, none while it is silent.
 *
 * Tabs: the strip lists the tabs opened for remote viewing (open-url, the
 * strip's "+") plus the one being viewed, not every tab of the user's Chrome.
 */

import type { WebSocket } from 'ws';
import { resolveTypedAddress } from './iab-live';
import { keyInfo } from './tools/iabManager';
import { AUDIO_CHANNELS, AUDIO_CODEC, AUDIO_RATE, subscribeAudio } from './chrome-live-audio';
import { ScrollLedger } from './chrome-live-scroll';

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
    /** The page's scroll offset (CSS px) and page scale when the frame was painted, if known. */
    sy?: number;
    scale?: number;
}

/** A frame for one viewer: the last of its scrolls the frame shows. */
interface ViewerFrame extends ChromeFrame {
    scrolled: number;
}

/** 25 a second at most: the phone moves the page under the finger itself,
 *  the frames only have to catch up (and the ack window keeps a slow road
 *  from filling up). */
const MIN_FRAME_INTERVAL_MS = 40;
const MAX_BUFFERED_BYTES = 1_500_000;
/** How often the strip and the page's title are re-read from Chrome. */
const POLL_MS = 1_500;
/** A tab Chrome is not painting (behind another window) still shows something. */
const STILL_AFTER_MS = 1_200;
const SCREENCAST = { format: 'jpeg', quality: 60, maxWidth: 1600, maxHeight: 1600, everyNthFrame: 1 };
/** With `ack=1`: at most this many frames, and this many bytes, unacknowledged. */
const ACK_WINDOW_FRAMES = 3;
const ACK_WINDOW_BYTES = 400_000;
/** A viewer that has acknowledged nothing for this long still gets a frame now and then. */
const ACK_STALL_MS = 5_000;
/** Input CDP that has not come back in this long no longer holds up the input after it:
 *  one call that never returns (a tab Chrome has stopped serving) left every tap and
 *  scroll after it waiting for good. */
const INPUT_STALL_MS = 1_500;
/** Input the screencast has not answered with a frame in this long gets a screenshot. */
const REPAINT_AFTER_MS = 400;
const INPUT_TYPES = new Set(['tap', 'double_tap', 'scroll', 'text', 'key']);

/** Tabs opened for remote viewing, shown in the viewer's strip. */
const remoteTabs = new Set<number>();
/** The link a tab was opened with, its address until Chrome has navigated it (it starts as about:blank). */
const openingUrls = new Map<number, string>();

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
    if (url !== 'about:blank') openingUrls.set(tab.id, url);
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

/** A picture of the tab at the size it was just given, to everyone
 *  watching it: a still page paints nothing after a resize, and the
 *  screencast's next frame would be the old shape until it does. */
async function sendResized(relay: ChromeRelay, tabId: number, size: { width: number; height: number }): Promise<void> {
    const c = casts.get(tabId);
    if (!c) return;
    const shot = await relay.sendCDP(tabId, 'Page.captureScreenshot', { format: 'jpeg', quality: 60 }).catch(() => null);
    if (!shot?.data || casts.get(tabId) !== c) return;
    // Its own frame may have come first: then the screencast is painting the new shape already.
    if (c.last && c.last.width === size.width && c.last.height === size.height) return;
    const frame = { data: String(shot.data), width: size.width, height: size.height };
    c.last = frame;
    for (const sub of c.subscribers) sub(frame);
}
const casts = new Map<number, Cast>();

/** The viewer whose size a tab is laid out at, per tab (the last to ask). */
const sizedBy = new Map<number, symbol>();

export interface ViewSize {
    width: number;
    height: number;
    scale: number;
}

/** A viewer's `view_size`, or null when it is not one worth laying a page out at. */
export function viewSizeOf(msg: Record<string, unknown>): ViewSize | null {
    const w = Math.round(Number(msg.width));
    const h = Math.round(Number(msg.height));
    const scale = Number(msg.scale);
    if (!(w >= 240 && w <= 2400 && h >= 240 && h <= 2400)) return null;
    return { width: w, height: h, scale: Number.isFinite(scale) ? Math.min(Math.max(scale, 1), 3) : 2 };
}

function subscribeCast(relay: ChromeRelay, tabId: number, onFrame: (f: ChromeFrame) => void, onError: (e: unknown) => void): () => void {
    let cast = casts.get(tabId);
    if (!cast) {
        const c: Cast = { subscribers: new Set(), last: null, stop: () => {} };
        // eslint-disable-next-line @typescript-eslint/no-explicit-any
        const onCastFrame = (p: any, from?: number) => {
            if (from !== tabId || !p) return;
            relay.sendCDP(tabId, 'Page.screencastFrameAck', { sessionId: p.sessionId }).catch(() => {});
            const m = p.metadata || {};
            const frame: ChromeFrame = {
                data: String(p.data || ''),
                width: Math.round(m.deviceWidth || 0),
                height: Math.round(m.deviceHeight || 0),
                sy: typeof m.scrollOffsetY === 'number' ? m.scrollOffsetY : undefined,
                scale: typeof m.pageScaleFactor === 'number' ? m.pageScaleFactor : undefined,
            };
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
        const sy = typeof vp?.pageY === 'number' ? vp.pageY : undefined;
        const scale = typeof vp?.scale === 'number' ? vp.scale : undefined;
        return { data: shot.data, width, height, sy, scale };
    } catch {
        return null;
    }
}

export function attachChromeLiveSocket(ws: WebSocket, firstTab: number, relay: ChromeRelay, opts: { ack?: boolean; audio?: boolean } = {}): void {
    let closed = false;
    let tabId = firstTab;
    let seq = 0;
    let viewportW = 0;
    let viewportH = 0;
    let lastSentAt = 0;
    let pending: ViewerFrame | null = null;
    let flushTimer: NodeJS.Timeout | null = null;
    let unsubscribe: (() => void) | null = null;
    let unsubscribeAudio: (() => void) | null = null;
    let pendingUrl: string | null = null;
    let page = { url: '', title: '', loading: false };
    let tabsKey = '';
    /** The size this viewer asked for, and its claim on a tab's size. */
    let viewSize: ViewSize | null = null;
    const sizer = Symbol('viewer');
    remoteTabs.add(firstTab);
    // Frames sent and not yet acknowledged (ack mode), oldest first.
    const unacked: { seq: number; bytes: number }[] = [];
    let unackedBytes = 0;
    let lastAckAt = Date.now();
    const windowFull = () => opts.ack === true && (unacked.length >= ACK_WINDOW_FRAMES || unackedBytes >= ACK_WINDOW_BYTES);

    const send = (msg: Record<string, unknown>) => {
        if (closed || ws.readyState !== ws.OPEN) return;
        try {
            ws.send(JSON.stringify(msg));
        } catch {
            // closing
        }
    };

    const sendFrame = (frame: ViewerFrame) => {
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
        if (windowFull()) {
            const waited = Date.now() - lastAckAt;
            if (waited < ACK_STALL_MS) {
                // Sent when an ack makes room (or the stall timer gives up waiting).
                pending = frame;
                if (!flushTimer) flushTimer = setTimeout(flush, ACK_STALL_MS - waited);
                return;
            }
            // Nothing acknowledged for a while: one frame, then wait again.
            lastAckAt = Date.now();
        }
        lastSentAt = Date.now();
        pending = null;
        seq += 1;
        if (opts.ack) {
            if (unacked.length === 0) lastAckAt = lastSentAt;
            unacked.push({ seq, bytes: frame.data.length });
            unackedBytes += frame.data.length;
        }
        const sy = frame.sy !== undefined && frame.scale ? Math.round(frame.sy * frame.scale * 100) / 100 : undefined;
        send({ type: 'frame', data: frame.data, width: frame.width, height: frame.height, seq, scrolled: frame.scrolled, ...(sy !== undefined ? { sy } : {}) });
    };
    const onAck = (acked: number) => {
        let freed = false;
        while (unacked.length && unacked[0].seq <= acked) {
            unackedBytes -= unacked.shift()!.bytes;
            freed = true;
        }
        if (!freed) return;
        lastAckAt = Date.now();
        if (pending && !windowFull()) {
            if (flushTimer) clearTimeout(flushTimer);
            flushTimer = null;
            onFrame(pending);
        }
    };
    const flush = () => {
        flushTimer = null;
        if (pending) sendFrame(pending);
    };
    const onFrame = (frame: ViewerFrame) => {
        const wait = MIN_FRAME_INTERVAL_MS - (Date.now() - lastSentAt);
        if (wait <= 0 && !flushTimer) {
            sendFrame(frame);
            return;
        }
        pending = frame;
        if (!flushTimer) flushTimer = setTimeout(flush, Math.max(wait, 10));
    };

    // The viewer's scrolls, and which of them each frame shows (chrome-live-scroll.ts).
    const scrolls = new ScrollLedger();
    let taggedW = 0;
    let taggedH = 0;
    let idleTimer: NodeJS.Timeout | null = null;
    const tag = (f: ChromeFrame): ViewerFrame => {
        // A new page size: offsets before it are no measure of the ones after.
        if (f.width !== taggedW || f.height !== taggedH) {
            if (taggedW) scrolls.reset();
            taggedW = f.width;
            taggedH = f.height;
        }
        return { ...f, scrolled: scrolls.onFrame(f.sy, f.scale, Date.now()) };
    };
    /** Scrolls the page took without painting anything new (its end, an inner
     *  scroller that has not painted yet) are shown as they are, frame or not. */
    const watchIdle = () => {
        if (idleTimer) return;
        const at = scrolls.nextIdleAt();
        if (at === null) return;
        idleTimer = setTimeout(
            () => {
                idleTimer = null;
                if (closed) return;
                if (scrolls.idle(Date.now())) send({ type: 'scrolled', id: scrolls.applied });
                watchIdle();
            },
            Math.max(at - Date.now(), 0) + 5
        );
    };
    /** How far the page can scroll (DIP), for the viewer to stop at its ends. */
    let extentY = -1;
    const readExtent = async () => {
        if (!unsubscribe) return;
        const id = tabId;
        const m = await relay.sendCDP(id, 'Page.getLayoutMetrics', {}).catch(() => null);
        const vp = m?.cssVisualViewport;
        const content = m?.cssContentSize;
        if (closed || id !== tabId || !vp || !content) return;
        const maxY = Math.max(0, Math.round((Number(content.height) - Number(vp.clientHeight)) * Number(vp.scale || 1)));
        if (!Number.isFinite(maxY) || maxY === extentY) return;
        extentY = maxY;
        send({ type: 'extent', maxY });
    };
    let extentTimer: NodeJS.Timeout | null = null;
    /** Read again once a scroll has settled: a page that loads more as it is scrolled grows. */
    const readExtentSoon = () => {
        if (extentTimer) clearTimeout(extentTimer);
        extentTimer = setTimeout(() => {
            extentTimer = null;
            void readExtent();
        }, 300);
    };

    // Small and late is no use: dropped, not queued, when the road is full.
    const onAudio = (data: string) => {
        if (ws.bufferedAmount > MAX_BUFFERED_BYTES) return;
        send({ type: 'audio', data, rate: AUDIO_RATE, channels: AUDIO_CHANNELS, codec: AUDIO_CODEC });
    };
    /** Lays the tab out at this viewer's size (nothing until it has sent one). */
    const applySize = async (id: number) => {
        if (!viewSize) return;
        sizedBy.set(id, sizer);
        await relay.sendCDP(id, 'Emulation.setDeviceMetricsOverride', {
            width: viewSize.width,
            height: viewSize.height,
            deviceScaleFactor: viewSize.scale,
            mobile: true,
            screenWidth: viewSize.width,
            screenHeight: viewSize.height,
        });
    };
    /** The tab back at its window's size, unless another viewer has sized it since. */
    const releaseSize = (id: number) => {
        if (sizedBy.get(id) !== sizer) return;
        sizedBy.delete(id);
        relay.sendCDP(id, 'Emulation.clearDeviceMetricsOverride', {}).catch(() => {});
    };
    const unbind = () => {
        releaseSize(tabId);
        unsubscribe?.();
        unsubscribe = null;
        unsubscribeAudio?.();
        unsubscribeAudio = null;
    };

    const fail = (e: unknown) => send({ type: 'error', message: e instanceof Error ? e.message : String(e) });

    const sendPage = (next: { url: string; title: string; loading: boolean }) => {
        if (pendingUrl) next = { url: pendingUrl, title: '', loading: true };
        // Opened a moment ago and still blank: the link it is opening, not an empty address.
        else if (!next.url && openingUrls.has(tabId)) next = { url: openingUrls.get(tabId)!, title: '', loading: true };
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
        for (const id of openingUrls.keys()) if (!open.has(id)) openingUrls.delete(id);
        const cur = all.find(t => t.id === tabId);
        if (!cur) return false;
        if (shownUrl(cur.url)) openingUrls.delete(tabId);
        sendPage({ url: shownUrl(cur.url), title: cur.title || '', loading: cur.status === 'loading' });
        return true;
    };

    const bind = async (id: number) => {
        unbind();
        tabId = id;
        viewportW = viewportH = 0;
        pending = null;
        extentY = -1;
        if (scrolls.applied || scrolls.nextIdleAt() !== null) {
            scrolls.reset();
            send({ type: 'scrolled', id: scrolls.applied });
        }
        taggedW = taggedH = 0;
        // The last tab's frames still on their way are acknowledged as they arrive; none are waited for.
        unacked.length = 0;
        unackedBytes = 0;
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
        // Sized before the cast starts, so the first frame is already the viewer's shape.
        await applySize(id).catch(() => {});
        if (closed || tabId !== id) return;
        unsubscribe = subscribeCast(
            relay,
            id,
            f => {
                lastCastAt = Date.now();
                onFrame(tag(f));
            },
            fail
        );
        if (opts.audio) unsubscribeAudio = subscribeAudio(relay, id, onAudio);
        send({ type: 'status', bound: true, ...page });
        void readExtent();
    };

    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    const onNavigated = (p: any, from?: number) => {
        if (from !== tabId || p?.frame?.parentId) return;
        pendingUrl = null;
        openingUrls.delete(tabId);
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
                unbind();
                send({ type: 'status', bound: false, error: 'The tab was closed' });
            } else void readExtent();
        });
    }, POLL_MS);

    void bind(firstTab);

    const cdp = (method: string, params: Record<string, unknown> = {}) => relay.sendCDP(tabId, method, params);

    /** When the screencast last brought a frame. */
    let lastCastAt = 0;
    let repaintTimer: NodeJS.Timeout | null = null;
    let repainting = false;
    /** After input, a picture of the tab when the screencast brought none:
     *  Chrome stops painting a tab whose window is behind others or on a
     *  sleeping display, and the page scrolled there while the phone went
     *  on showing the old picture — scrolling looked like it did nothing. */
    const repaintAfterInput = () => {
        if (repaintTimer || repainting) return;
        const since = Date.now();
        repaintTimer = setTimeout(() => {
            repaintTimer = null;
            if (closed || !unsubscribe || lastCastAt >= since) return;
            const id = tabId;
            repainting = true;
            // The tab may have been put behind another in its window since:
            // Chrome paints only the one in front.
            const shot = relay
                .sendCDP(id, 'Page.bringToFront', {})
                .catch(() => {})
                .then(() => stillFrame(relay, id));
            void Promise.race([shot, new Promise<null>(r => setTimeout(() => r(null), INPUT_STALL_MS))])
                .then(f => {
                    if (f && !closed && tabId === id && lastCastAt < since) onFrame(tag(f));
                })
                .finally(() => {
                    repainting = false;
                });
        }, REPAINT_AFTER_MS);
    };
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
                            unbind();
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
            case 'view_size': {
                const next = viewSizeOf(msg);
                if (!next) return;
                const same =
                    viewSize &&
                    sizedBy.get(tabId) === sizer &&
                    next.width === viewSize.width &&
                    next.height === viewSize.height &&
                    next.scale === viewSize.scale;
                viewSize = next;
                if (same || !unsubscribe) return;
                await applySize(tabId);
                return sendResized(relay, tabId, next);
            }
            case 'rtc_start':
                send({ type: 'rtc', state: 'unavailable' });
                return;
            default:
                return;
        }
    };

    let queue: Promise<unknown> = Promise.resolve();
    /** The scroll last queued, while it still waits its turn: the next
     *  scroll adds to it rather than queueing behind it. */
    let waitingScroll: Record<string, unknown> | null = null;
    /** The ledger entry of each scroll a numbering viewer sent, by the message that carries it. */
    const entryOf = new WeakMap<Record<string, unknown>, ReturnType<ScrollLedger['add']>>();
    /** Input the page has not answered in this long is let go of: the
     *  next tap or scroll must not wait for it forever. */
    const settled = (p: Promise<unknown>, input: boolean) =>
        input ? Promise.race([p, new Promise(r => setTimeout(r, INPUT_STALL_MS))]) : p;
    ws.on('message', raw => {
        let msg: Record<string, unknown>;
        try {
            msg = JSON.parse(String(raw));
        } catch {
            return;
        }
        if (!msg || typeof msg !== 'object') return;
        // Not queued behind input: the next frame should not wait for a slow CDP call.
        if (msg.type === 'frame_ack') return onAck(Number(msg.seq) || 0);
        if (msg.type === 'scroll') {
            // A finger sends a scroll every frame it moves; each is a CDP
            // round trip through the extension, slower than the finger.
            // One behind the other they piled up, and the page went on
            // scrolling seconds after the finger stopped (with taps
            // waiting behind them). The ones that arrive while one waits
            // are added to it: one wheel event for all of them.
            const id = num(msg.id);
            if (waitingScroll) {
                waitingScroll.dx = num(waitingScroll.dx) + num(msg.dx);
                waitingScroll.dy = num(waitingScroll.dy) + num(msg.dy);
                waitingScroll.x = msg.x;
                waitingScroll.y = msg.y;
                const e = entryOf.get(waitingScroll);
                if (e && id > 0) scrolls.merge(e, id, num(msg.dy));
                else if (id > 0) entryOf.set(waitingScroll, scrolls.add(id, num(msg.dy)));
                return;
            }
            waitingScroll = { ...msg };
            if (id > 0) entryOf.set(waitingScroll, scrolls.add(id, num(msg.dy)));
        } else {
            waitingScroll = null;
        }
        const own = msg.type === 'scroll' ? (waitingScroll as Record<string, unknown>) : msg;
        const input = INPUT_TYPES.has(String(msg.type));
        // One at a time, in the order sent: a tap is several CDP calls, and
        // the Enter typed after it must not reach the page before them.
        queue = queue
            .then(() => {
                if (own === waitingScroll) waitingScroll = null;
                const entry = entryOf.get(own);
                if (entry) scrolls.sent(entry);
                return settled(handle(own), input).finally(() => {
                    if (entry) {
                        scrolls.done(entry, Date.now());
                        watchIdle();
                        readExtentSoon();
                    }
                    if (input) repaintAfterInput();
                });
            })
            .catch(fail);
    });

    ws.on('close', () => {
        closed = true;
        clearInterval(poll);
        if (flushTimer) clearTimeout(flushTimer);
        if (repaintTimer) clearTimeout(repaintTimer);
        if (idleTimer) clearTimeout(idleTimer);
        if (extentTimer) clearTimeout(extentTimer);
        relay.offCDPEvent('Page.frameNavigated', onNavigated);
        relay.offCDPEvent('Page.loadEventFired', onLoaded);
        relay.offCDPEvent('Page.navigatedWithinDocument', onLoaded);
        unbind();
    });
}
