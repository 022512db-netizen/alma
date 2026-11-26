/**
 * Live view of a thread's in-app browser for the phone: `/ws/iab/<threadId>`.
 *
 * The Mac's artifact-sidebar browser already runs a CDP screencast for the
 * floating PIP mirror; this socket fans those JPEG frames out to a viewer and
 * turns the viewer's taps, scrolls and typing back into CDP input on the same
 * tab, so the phone's Browser tab shows and drives exactly what the agent is
 * browsing. Coordinates on the wire are CSS pixels of the page viewport, which
 * every frame carries (width/height), so the phone maps its own scaled image
 * back without knowing anything about the Mac's window.
 *
 * Wire (JSON text frames):
 *   mac -> phone : {type:'status', bound, url?, title?, loading?}
 *                  {type:'page', url, title, loading}
 *                  {type:'frame', data, width, height, seq}
 *                  {type:'error', message}
 *                  {type:'tabs', tabs:[{id, url, title, loading, pinned, agent}], activeId}
 *   phone -> mac : {type:'tap', x, y} | {type:'double_tap', x, y}
 *                  {type:'scroll', x, y, dx, dy}
 *                  {type:'text', text} | {type:'key', key}
 *                  {type:'navigate', url} | {type:'back'} | {type:'forward'} | {type:'reload'}
 *                  {type:'tab', action:'view'|'close', id} | {type:'tab', action:'new', url?}
 *
 * Tabs: the phone always shows the sidebar's ACTIVE tab and gets the whole
 * strip (the renderer publishes it through electron/iab-tabs.ts). Frames and
 * input go to the workspace's agent-bound target when the active tab is that
 * guest, else to a per-tab viewer binding of the active tab's guest; tab
 * commands go back to the renderer, which owns the tab store.
 *
 * WebRTC upgrade (optional; a phone that never sends rtc_start keeps JPEGs):
 *   phone -> mac : {type:'rtc_start', relayOnly?} | {type:'rtc_answer', sdp}
 *                  {type:'rtc_ice', candidate} | {type:'rtc_stop'}
 *   mac -> phone : {type:'rtc_offer', sdp, iceServers} | {type:'rtc_ice', candidate}
 *                  {type:'rtc', state}            // RTCPeerConnection.connectionState
 *                  {type:'viewport', width, height} // CSS px of the page viewport
 * Once the peer connection reports 'connected' the JPEG frames stop on this
 * socket (the same frames now go out as an H.264 video track, with the
 * phone's input on a data channel named 'input' carrying the same JSON
 * messages as above); they resume the moment the connection fails, so the
 * phone never goes blank.
 */

import type { WebSocket } from 'ws';
import type { WebContents } from './headless/electron-shim';
import { iabManager, type IabFrame } from './tools/iabManager';
import { databaseService } from './database-sqlite';
import { iabRtcBridge, type RtcIceServer, type RtcSession } from './iab-rtc-bridge';
import { acquireViewer, getIabTabs, onIabTabsChanged, releaseViewer, sendIabTabCommand } from './iab-tabs';

export interface IabLiveOptions {
    /** ICE servers for the WebRTC upgrade (TURN credentials come from the relay). */
    iceServers?: () => Promise<RtcIceServer[]>;
}

const FALLBACK_ICE_SERVERS: RtcIceServer[] = [{ urls: 'stun:stun.cloudflare.com:3478' }];

// Frames land whenever the page paints; a phone over a relay cannot draw
// faster than this, and every skipped frame is superseded by the next anyway.
const MIN_FRAME_INTERVAL_MS = 66;
// Past this much unsent data on the socket the viewer is behind: skip frames
// rather than queue a growing backlog it will render late.
const MAX_BUFFERED_BYTES = 1_500_000;

function workspaceForThread(threadId: string): string | undefined {
    const thread = databaseService.getThreadById(threadId);
    if (!thread) return undefined;
    return (thread.enableArtifacts && thread.artifactWorkspaceId ? thread.artifactWorkspaceId : thread.workspaceId) ?? undefined;
}

/** What the phone typed into the address bar: a URL, a bare host, or words to search. */
export function resolveTypedAddress(raw: string): string {
    const s = raw.trim();
    if (!s) return 'about:blank';
    if (/^[a-z][a-z0-9+.-]*:/i.test(s)) return s;
    if (!/\s/.test(s) && (/^localhost(:\d+)?(\/|$)/i.test(s) || /^[\w-]+(\.[\w-]+)+(:\d+)?(\/|$)/.test(s) || /^\d{1,3}(\.\d{1,3}){3}(:\d+)?(\/|$)/.test(s))) {
        return `https://${s}`;
    }
    return `https://www.google.com/search?q=${encodeURIComponent(s)}`;
}

export function attachIabLiveSocket(ws: WebSocket, threadId: string, options: IabLiveOptions = {}): void {
    let closed = false;
    let seq = 0;
    let rtc: RtcSession | null = null;
    let rtcConnected = false;
    let rtcGeneration = 0;
    let viewportW = 0;
    let viewportH = 0;
    let unsubscribeFrames: (() => void) | null = null;
    let detachPage: (() => void) | null = null;
    let attachedTo: WebContents | null = null;
    let pendingUrl: string | null = null;
    let lastSentAt = 0;
    let pending: IabFrame | null = null;
    let flushTimer: NodeJS.Timeout | null = null;

    const send = (msg: Record<string, unknown>) => {
        if (closed || ws.readyState !== ws.OPEN) return;
        try {
            ws.send(JSON.stringify(msg));
        } catch {
            // closing
        }
    };

    const pageInfo = (wc: WebContents) => {
        let url = '';
        let title = '';
        let loading = false;
        try {
            url = wc.isDestroyed() ? '' : wc.getURL();
            title = wc.isDestroyed() ? '' : wc.getTitle();
            loading = wc.isDestroyed() ? false : wc.isLoadingMainFrame();
        } catch {
            // guest went away mid-read
        }
        return { url, title, loading };
    };

    const announceViewport = (frame: IabFrame) => {
        if (frame.width === viewportW && frame.height === viewportH) return;
        viewportW = frame.width;
        viewportH = frame.height;
        send({ type: 'viewport', width: frame.width, height: frame.height });
    };

    const sendFrame = (frame: IabFrame) => {
        if (closed) return;
        announceViewport(frame);
        // While the video track carries the picture the JPEG stays home; the
        // viewport size still goes out above so touch mapping keeps working.
        if (rtcConnected) return;
        if (ws.bufferedAmount > MAX_BUFFERED_BYTES) {
            pending = frame;
            return;
        }
        lastSentAt = Date.now();
        pending = null;
        seq += 1;
        send({ type: 'frame', data: frame.data, width: frame.width, height: frame.height, seq });
    };

    let latestFrame: IabFrame | null = null;
    const onFrame = (frame: IabFrame) => {
        latestFrame = frame;
        // The bridge paces itself (stale frames are dropped before decode),
        // so the video path gets every frame the screencast produces.
        rtc?.sendFrame(frame);
        if (rtcConnected) {
            announceViewport(frame);
            return;
        }
        const wait = MIN_FRAME_INTERVAL_MS - (Date.now() - lastSentAt);
        if (wait <= 0 && !flushTimer) {
            sendFrame(frame);
            return;
        }
        pending = frame;
        if (!flushTimer) {
            flushTimer = setTimeout(
                () => {
                    flushTimer = null;
                    if (pending) sendFrame(pending);
                },
                Math.max(wait, 10)
            );
        }
    };

    const detach = () => {
        try {
            unsubscribeFrames?.();
        } catch {
            // already gone
        }
        unsubscribeFrames = null;
        detachPage?.();
        detachPage = null;
        attachedTo = null;
        pending = null;
        if (flushTimer) {
            clearTimeout(flushTimer);
            flushTimer = null;
        }
    };

    /** The key this socket drives (workspace, or a per-tab viewer binding). */
    let attachedKey: string | undefined;
    let viewerHeld: string | undefined;
    const dropViewer = () => {
        if (viewerHeld) {
            releaseViewer(viewerHeld);
            viewerHeld = undefined;
        }
    };

    const sendTabs = (workspaceId: string | undefined) => {
        const snap = workspaceId ? getIabTabs(workspaceId) : undefined;
        send({
            type: 'tabs',
            tabs: (snap?.tabs ?? []).map(t => ({ id: t.id, url: t.url, title: t.title, loading: t.loading, pinned: t.pinned, agent: t.agent })),
            activeId: snap?.activeTabId ?? '',
        });
    };

    /**
     * Pick the target for the sidebar's active tab: the workspace's own
     * binding when the active tab is that guest (or nothing is published),
     * else a viewer binding of the active tab's guest.
     */
    const resolveKey = (workspaceId: string | undefined): string | undefined => {
        if (!workspaceId) return undefined;
        const snap = getIabTabs(workspaceId);
        const active = snap?.tabs.find(t => t.id === snap.activeTabId);
        const bound = iabManager.toolWebContents(workspaceId);
        if (!active) return workspaceId;
        // The active tab has no page yet (a fresh "+" tab, or one still
        // mounting): the phone shows that, not the agent tab's frames.
        if (active.webContentsId === null) return undefined;
        if (bound && bound.id === active.webContentsId) return workspaceId;
        if (viewerHeld) {
            const held = iabManager.toolWebContents(viewerHeld);
            if (held && held.id === active.webContentsId && viewerHeld.endsWith(`#tab:${active.id}`)) return viewerHeld;
            dropViewer();
        }
        const key = acquireViewer(workspaceId, active.id, active.webContentsId);
        if (!key) return workspaceId;
        viewerHeld = key;
        return key;
    };

    /** Bind to the sidebar's active browser tab for the thread's workspace (if any). */
    const attach = (force = false) => {
        if (closed) return;
        const workspaceId = workspaceForThread(threadId);
        const key = resolveKey(workspaceId);
        // No key means "nothing to show" (a blank active tab): never let the
        // manager's undefined-key fallback pick some other bound target.
        const wc = key ? iabManager.toolWebContents(key) : null;
        // A rebind of the same guest (sidebar remount) silently dropped the old
        // subscription with its screencast session, so a targets-changed event
        // always re-subscribes even when the WebContents is unchanged.
        if (!force && attachedTo && wc === attachedTo && !attachedTo.isDestroyed() && key === attachedKey) return;
        detach();
        attachedKey = key;
        if (!wc) {
            send({ type: 'status', bound: false });
            sendTabs(workspaceId);
            return;
        }
        try {
            // A phone already on video keeps the HD source across a rebind.
            unsubscribeFrames = iabManager.subscribeFrames(key, onFrame, { hd: rtc !== null });
        } catch (e) {
            send({ type: 'status', bound: false, error: e instanceof Error ? e.message : String(e) });
            sendTabs(workspaceId);
            return;
        }
        attachedTo = wc;
        const events = ['did-navigate', 'did-navigate-in-page', 'page-title-updated', 'did-start-loading', 'did-stop-loading'] as const;
        const handlers = events.map(ev => {
            const announce = () => {
                // Until the address the phone typed is committed, the guest
                // still reports the page it is leaving; echoing that would flick
                // the address bar back to the old site while the new one loads.
                if (ev === 'did-navigate' || ev === 'did-navigate-in-page' || ev === 'did-stop-loading') pendingUrl = null;
                if (pendingUrl) {
                    send({ type: 'page', url: pendingUrl, title: '', loading: true });
                    return;
                }
                send({ type: 'page', ...pageInfo(wc) });
            };
            wc.on(ev as 'did-navigate', announce);
            return [ev, announce] as const;
        });
        detachPage = () => {
            for (const [ev, announce] of handlers) {
                try {
                    wc.removeListener(ev as 'did-navigate', announce);
                } catch {
                    // destroyed
                }
            }
        };
        send({ type: 'status', bound: true, ...pageInfo(wc) });
        sendTabs(workspaceId);
    };

    // Both registries fire synchronously from inside bind/unbind calls that
    // attach() itself makes (acquiring a viewer emits targets-changed), so
    // re-attach on the next tick; attach() is idempotent for an unchanged key.
    let reattachQueued = false;
    const queueAttach = () => {
        if (reattachQueued || closed) return;
        reattachQueued = true;
        queueMicrotask(() => {
            reattachQueued = false;
            attach(true);
        });
    };
    const stopWatchingTargets = iabManager.onTargetsChanged(queueAttach);
    const stopWatchingTabs = onIabTabsChanged(wsId => {
        if (wsId === workspaceForThread(threadId)) queueAttach();
    });
    const stopWatching = () => {
        stopWatchingTargets();
        stopWatchingTabs();
    };
    attach();

    const workspace = () => workspaceForThread(threadId);
    const thread = () => {
        const t = databaseService.getThreadById(threadId);
        return t ? { id: t.id, title: t.title } : undefined;
    };
    const report = (r: { success: boolean; error?: string }) => {
        if (!r.success && r.error) send({ type: 'error', message: r.error });
    };
    const num = (v: unknown) => (typeof v === 'number' && Number.isFinite(v) ? v : 0);

    const handleInput = (msg: Record<string, unknown>) => {
        const ws0 = workspace();
        // Input goes to the tab the phone is looking at. With nothing attached
        // (a blank active tab) page input has no target: the phone's address
        // bar and tab strip still work, the rest is dropped rather than sent to
        // whichever other guest the workspace key would resolve to.
        const key = attachedKey ?? ws0;
        const pageInput = new Set(['tap', 'double_tap', 'scroll', 'text', 'key', 'back', 'forward', 'reload']);
        if (!attachedTo && pageInput.has(String(msg.type))) return;
        void (async () => {
            try {
                switch (msg.type) {
                    case 'tap':
                        report(await iabManager.cuaMouse(key, 'click', num(msg.x), num(msg.y)));
                        break;
                    case 'double_tap':
                        report(await iabManager.cuaMouse(key, 'double_click', num(msg.x), num(msg.y)));
                        break;
                    case 'scroll':
                        report(await iabManager.cuaScroll(key, num(msg.x), num(msg.y), num(msg.dx), num(msg.dy)));
                        break;
                    case 'text':
                        if (typeof msg.text === 'string' && msg.text) report(await iabManager.cuaType(key, msg.text));
                        break;
                    case 'key':
                        if (typeof msg.key === 'string' && msg.key) report(await iabManager.cuaKeypress(key, [msg.key]));
                        break;
                    case 'navigate': {
                        if (typeof msg.url !== 'string') return;
                        const url = resolveTypedAddress(msg.url);
                        pendingUrl = url;
                        send({ type: 'page', url, title: '', loading: true });
                        // With a published strip the sidebar's active tab takes the
                        // address like its own address bar (the user claims the tab);
                        // otherwise open an agent tab in the Mac's sidebar when none is
                        // bound, exactly as the agent's own browse would. The
                        // targets-changed event then attaches this viewer to it.
                        const snap = ws0 ? getIabTabs(ws0) : undefined;
                        try {
                            if (ws0 && snap && snap.tabs.some(t => t.id === snap.activeTabId)) {
                                if (!sendIabTabCommand(ws0, { action: 'navigate', id: snap.activeTabId, url })) {
                                    await iabManager.navigate(ws0, url, thread());
                                }
                            } else {
                                await iabManager.navigate(ws0, url, thread());
                            }
                        } finally {
                            pendingUrl = null;
                        }
                        attach();
                        break;
                    }
                    case 'tab': {
                        if (!ws0) return;
                        const action = msg.action;
                        const snap = getIabTabs(ws0);
                        if (action === 'view' && typeof msg.id === 'string') {
                            sendIabTabCommand(ws0, { action: 'view', id: msg.id });
                        } else if (action === 'close' && typeof msg.id === 'string') {
                            sendIabTabCommand(ws0, { action: 'close', id: msg.id });
                        } else if (action === 'new') {
                            const url = typeof msg.url === 'string' && msg.url.trim() ? resolveTypedAddress(msg.url) : undefined;
                            if (snap) {
                                sendIabTabCommand(ws0, url ? { action: 'new', url } : { action: 'new' });
                            } else if (url) {
                                // No sidebar browser mounted yet: opening a page is the
                                // one thing that brings one up.
                                pendingUrl = url;
                                send({ type: 'page', url, title: '', loading: true });
                                try {
                                    await iabManager.navigate(ws0, url, thread());
                                } finally {
                                    pendingUrl = null;
                                }
                                attach();
                            }
                        }
                        break;
                    }
                    case 'back':
                        await iabManager.back(key);
                        break;
                    case 'forward':
                        await iabManager.forward(key);
                        break;
                    case 'reload':
                        await iabManager.reload(key);
                        break;
                    case 'rtc_start':
                        await startRtc(msg.relayOnly === true);
                        break;
                    case 'rtc_answer':
                        if (typeof msg.sdp === 'string') rtc?.answer(msg.sdp);
                        break;
                    case 'rtc_ice':
                        if (msg.candidate && typeof msg.candidate === 'object') rtc?.addIce(msg.candidate);
                        break;
                    case 'rtc_stop':
                        stopRtc('closed');
                        break;
                    default:
                        break;
                }
            } catch (e) {
                send({ type: 'error', message: e instanceof Error ? e.message : String(e) });
                attach();
            }
        })();
    };

    /** Drop the peer connection and go back to JPEGs (re-sending the last frame at once). */
    const stopRtc = (state: string) => {
        const wasConnected = rtcConnected;
        const session = rtc;
        rtc = null;
        rtcConnected = false;
        rtcGeneration += 1;
        try {
            session?.close();
        } catch {
            // already gone
        }
        if (session) send({ type: 'rtc', state });
        if (session) iabManager.setFrameDetail(attachedKey, onFrame, false);
        if (wasConnected && latestFrame) sendFrame(latestFrame);
    };

    const startRtc = async (relayOnly: boolean) => {
        stopRtc('closed');
        if (!iabRtcBridge.available) {
            send({ type: 'rtc', state: 'unavailable' });
            return;
        }
        const generation = rtcGeneration;
        let iceServers: RtcIceServer[] = FALLBACK_ICE_SERVERS;
        try {
            const fetched = options.iceServers ? await options.iceServers() : [];
            if (fetched.length > 0) iceServers = fetched;
        } catch (e) {
            console.warn('[iab-live] ICE servers unavailable, STUN only:', e instanceof Error ? e.message : e);
        }
        if (closed || generation !== rtcGeneration) return;
        if (relayOnly && !iceServers.some(s => (Array.isArray(s.urls) ? s.urls : [s.urls]).some(u => u.startsWith('turn')))) {
            send({ type: 'rtc', state: 'failed' });
            send({ type: 'error', message: 'No TURN server available for a relay-only connection' });
            return;
        }
        try {
            const session = await iabRtcBridge.createSession({
                iceServers,
                relayOnly,
                width: latestFrame?.width,
                height: latestFrame?.height,
                handlers: {
                    onOffer: sdp => {
                        if (rtc !== session) return;
                        send({ type: 'rtc_offer', sdp, iceServers });
                    },
                    onIce: candidate => {
                        if (rtc !== session) return;
                        send({ type: 'rtc_ice', candidate });
                    },
                    onState: state => {
                        if (rtc !== session) return;
                        console.log(`[iab-live] rtc ${state} (${threadId})`);
                        if (state === 'connected') {
                            rtcConnected = true;
                            send({ type: 'rtc', state });
                            // Static pages paint nothing new, so push the current
                            // picture through the video track right away.
                            if (latestFrame) {
                                announceViewport(latestFrame);
                                session.sendFrame(latestFrame);
                            }
                            return;
                        }
                        if (state === 'failed' || state === 'closed') {
                            stopRtc(state);
                            return;
                        }
                        // 'connecting' / 'disconnected': keep the session, but a
                        // disconnected track shows nothing, so JPEGs take over.
                        rtcConnected = false;
                        send({ type: 'rtc', state });
                        if (state === 'disconnected' && latestFrame) sendFrame(latestFrame);
                    },
                    onInput: text => {
                        let msg: Record<string, unknown>;
                        try {
                            msg = JSON.parse(text);
                        } catch {
                            return;
                        }
                        if (msg && typeof msg === 'object' && !String(msg.type).startsWith('rtc_')) handleInput(msg);
                    },
                },
            });
            if (closed || generation !== rtcGeneration) {
                session.close();
                return;
            }
            rtc = session;
            // The video is encoded from the screencast, so the page now comes
            // at its full device resolution instead of the JPEG path's 1024x768.
            iabManager.setFrameDetail(attachedKey, onFrame, true);
            if (latestFrame) session.sendFrame(latestFrame);
        } catch (e) {
            send({ type: 'rtc', state: 'failed' });
            send({ type: 'error', message: e instanceof Error ? e.message : String(e) });
        }
    };

    ws.on('message', raw => {
        let msg: Record<string, unknown>;
        try {
            msg = JSON.parse(String(raw));
        } catch {
            return;
        }
        if (!msg || typeof msg !== 'object') return;
        handleInput(msg);
    });

    ws.on('close', () => {
        closed = true;
        stopWatching();
        detach();
        stopRtc('closed');
        dropViewer();
    });
}
