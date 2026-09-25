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
 *   phone -> mac : {type:'tap', x, y} | {type:'double_tap', x, y}
 *                  {type:'scroll', x, y, dx, dy}
 *                  {type:'text', text} | {type:'key', key}
 *                  {type:'navigate', url} | {type:'back'} | {type:'forward'} | {type:'reload'}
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
import type { WebContents } from 'electron';
import { iabManager, type IabFrame } from './tools/iabManager';
import { databaseService } from './database-sqlite';
import { iabRtcBridge, type RtcIceServer, type RtcSession } from './iab-rtc-bridge';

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

    /** Bind to whatever browser the thread's workspace has right now (if any). */
    const attach = (force = false) => {
        if (closed) return;
        const workspaceId = workspaceForThread(threadId);
        const wc = iabManager.toolWebContents(workspaceId);
        // A rebind of the same guest (sidebar remount) silently dropped the old
        // subscription with its screencast session, so a targets-changed event
        // always re-subscribes even when the WebContents is unchanged.
        if (!force && attachedTo && wc === attachedTo && !attachedTo.isDestroyed()) return;
        detach();
        if (!wc) {
            send({ type: 'status', bound: false });
            return;
        }
        try {
            // A phone already on video keeps the HD source across a rebind.
            unsubscribeFrames = iabManager.subscribeFrames(workspaceId, onFrame, { hd: rtc !== null });
        } catch (e) {
            send({ type: 'status', bound: false, error: e instanceof Error ? e.message : String(e) });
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
    };

    const stopWatching = iabManager.onTargetsChanged(() => attach(true));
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
        void (async () => {
            try {
                switch (msg.type) {
                    case 'tap':
                        report(await iabManager.cuaMouse(ws0, 'click', num(msg.x), num(msg.y)));
                        break;
                    case 'double_tap':
                        report(await iabManager.cuaMouse(ws0, 'double_click', num(msg.x), num(msg.y)));
                        break;
                    case 'scroll':
                        report(await iabManager.cuaScroll(ws0, num(msg.x), num(msg.y), num(msg.dx), num(msg.dy)));
                        break;
                    case 'text':
                        if (typeof msg.text === 'string' && msg.text) report(await iabManager.cuaType(ws0, msg.text));
                        break;
                    case 'key':
                        if (typeof msg.key === 'string' && msg.key) report(await iabManager.cuaKeypress(ws0, [msg.key]));
                        break;
                    case 'navigate': {
                        if (typeof msg.url !== 'string') return;
                        const url = resolveTypedAddress(msg.url);
                        pendingUrl = url;
                        send({ type: 'page', url, title: '', loading: true });
                        // Opens an agent tab in the Mac's sidebar when none is bound,
                        // exactly as the agent's own browse would; the targets-changed
                        // event then attaches this viewer to it.
                        try {
                            await iabManager.navigate(ws0, url, thread());
                        } finally {
                            pendingUrl = null;
                        }
                        attach();
                        break;
                    }
                    case 'back':
                        await iabManager.back(ws0);
                        break;
                    case 'forward':
                        await iabManager.forward(ws0);
                        break;
                    case 'reload':
                        await iabManager.reload(ws0);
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
        if (session) iabManager.setFrameDetail(workspaceForThread(threadId), onFrame, false);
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
            iabManager.setFrameDetail(workspaceForThread(threadId), onFrame, true);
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
    });
}
