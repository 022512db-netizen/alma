/**
 * WebRTC sender for the phone's live browser view.
 *
 * The main process has no RTCPeerConnection, so a tiny hidden renderer
 * (the "bridge") owns the peer connections: it paints the sidebar browser's
 * CDP screencast JPEGs onto a canvas whose captured track Chromium encodes
 * as H.264 and sends to the phone, and it carries the phone's taps back on a
 * data channel. Main talks to the bridge over a loopback WebSocket
 * (`/ws/iab-rtc-bridge?token=…`, one per app run) so the page needs no
 * preload and no IPC surface; signaling (offer/answer/ICE) is relayed by
 * iab-live over the phone's `/ws/iab/<threadId>` socket.
 *
 * The bridge window exists only while a phone is streaming and is torn down
 * shortly after the last session ends.
 *
 * Bridge wire (JSON text frames over the loopback socket):
 *   main -> bridge : {t:'create', id, iceServers, relayOnly, source?, maxBitrate?}
 *                    source {kind:'display', id, maxWidth?, maxHeight?} captures that desktop
 *                    source as the video track directly (no canvas); frames are then ignored
 *                    {t:'frame', id, data, width, height}
 *                    {t:'answer', id, sdp} | {t:'ice', id, candidate} | {t:'close', id}
 *   bridge -> main : {t:'ready', codecs}
 *                    {t:'source', id, kind:'display'|'canvas', width?, height?}
 *                    {t:'offer', id, sdp} | {t:'ice', id, candidate}
 *                    {t:'state', id, state} | {t:'input', id, msg} | {t:'log', id?, message} | {t:'stats', id, message}
 */

import { BrowserWindow } from 'electron';
import { randomBytes } from 'node:crypto';
import type { WebSocket } from 'ws';
import type { IabFrame } from './tools/iabManager';

export interface RtcIceServer {
    urls: string | string[];
    username?: string;
    credential?: string;
}

export interface RtcSessionHandlers {
    onOffer(sdp: string): void;
    onIce(candidate: unknown): void;
    /** RTCPeerConnection.connectionState, plus 'failed' when the bridge itself dies. */
    onState(state: string): void;
    /** A message the phone sent on the input data channel (JSON text). */
    onInput(msg: string): void;
    /** Which picture source the track ended up on (a display capture may fall back to the canvas). */
    onSource?(kind: 'display' | 'canvas', width?: number, height?: number): void;
}

/** A desktop source the bridge captures itself (id from desktopCapturer.getSources). */
export interface RtcDisplaySource {
    kind: 'display';
    id: string;
    maxWidth?: number;
    maxHeight?: number;
}

export interface RtcSession {
    readonly id: string;
    sendFrame(frame: IabFrame): void;
    answer(sdp: string): void;
    addIce(candidate: unknown): void;
    close(): void;
}

// Frames still queued on the loopback socket past this are stale: the
// encoder is behind, so newer frames replace them rather than pile up.
const MAX_BRIDGE_BUFFERED_BYTES = 6_000_000;
const IDLE_TEARDOWN_MS = 45_000;
const BRIDGE_OPEN_TIMEOUT_MS = 15_000;

function bridgeHtml(wsUrl: string): string {
    // Plain script, no bundler. The hidden window loads this page from the
    // API server on loopback, not from a data: URL: only a secure context
    // (and 127.0.0.1 is one) has navigator.mediaDevices, which the display
    // capture needs. From a data: URL every Screen session silently fell
    // back to the helper's JPEG frames (1280 px, quality 0.55) re-encoded
    // to H.264 - the blurry remote control.
    return `<!doctype html><meta charset="utf-8"><title>Alma browser stream</title><script>
(() => {
  const sessions = new Map();
  const ws = new WebSocket(${JSON.stringify(wsUrl)});
  const send = (m) => { try { ws.send(JSON.stringify(m)); } catch {} };
  const log = (id, message) => send({ t: 'log', id, message: String(message) });
  ws.onopen = () => {
    let codecs = [];
    try { codecs = RTCRtpSender.getCapabilities('video').codecs.map(c => c.mimeType); } catch {}
    send({ t: 'ready', codecs: [...new Set(codecs)] });
  };
  ws.onclose = () => { for (const s of sessions.values()) { try { s.pc.close(); } catch {} } sessions.clear(); };

  async function create(m) {
    let canvas = null, ctx = null, stream = null, track = null, sourceKind = 'canvas';
    if (m.source && m.source.kind === 'display' && m.source.id) {
      // The Mac screen itself: Chromium captures and encodes it with no
      // JPEG round trip, so the phone sees the desktop at full motion.
      try {
        stream = await navigator.mediaDevices.getUserMedia({
          audio: false,
          video: { mandatory: {
            chromeMediaSource: 'desktop', chromeMediaSourceId: m.source.id,
            maxWidth: m.source.maxWidth || 1920, maxHeight: m.source.maxHeight || 1920, maxFrameRate: 30,
          } },
        });
        track = stream.getVideoTracks()[0];
        sourceKind = 'display';
      } catch (e) { log(m.id, 'display capture: ' + e); stream = null; track = null; }
    }
    if (!track) {
      canvas = document.createElement('canvas');
      canvas.width = m.width || 1024; canvas.height = m.height || 768;
      ctx = canvas.getContext('2d', { alpha: false, desynchronized: true });
      ctx.fillStyle = '#fff'; ctx.fillRect(0, 0, canvas.width, canvas.height);
      stream = canvas.captureStream(0);
      track = stream.getVideoTracks()[0];
    }
    // Screen content: keep text crisp over smooth motion.
    try { track.contentHint = 'detail'; } catch {}
    try {
      const st = track.getSettings ? track.getSettings() : {};
      send({ t: 'source', id: m.id, kind: sourceKind, width: st.width, height: st.height });
    } catch {}
    const pc = new RTCPeerConnection({
      iceServers: m.iceServers || [],
      iceTransportPolicy: m.relayOnly ? 'relay' : 'all',
      bundlePolicy: 'max-bundle',
    });
    const s = { pc, canvas, ctx, track, drawing: false, pending: null, remoteSet: false, ice: [], dc: null, startedAt: performance.now() };
    sessions.set(m.id, s);
    const dc = pc.createDataChannel('input', { ordered: true });
    dc.onmessage = (e) => send({ t: 'input', id: m.id, msg: String(e.data) });
    s.dc = dc;
    const transceiver = pc.addTransceiver(track, {
      direction: 'sendonly',
      streams: [stream],
      sendEncodings: [{ maxBitrate: m.maxBitrate || 8_000_000, maxFramerate: 30 }],
    });
    try {
      const caps = RTCRtpSender.getCapabilities('video').codecs;
      const h264 = caps.filter(c => /h264/i.test(c.mimeType));
      const rest = caps.filter(c => !/h264/i.test(c.mimeType));
      if (h264.length) transceiver.setCodecPreferences([...h264, ...rest]);
    } catch (e) { log(m.id, 'codec preference: ' + e); }
    try {
      const p = transceiver.sender.getParameters();
      p.degradationPreference = 'maintain-resolution';
      await transceiver.sender.setParameters(p);
    } catch {}
    pc.onicecandidate = (e) => { if (e.candidate) send({ t: 'ice', id: m.id, candidate: e.candidate.toJSON() }); };
    pc.onconnectionstatechange = () => send({ t: 'state', id: m.id, state: pc.connectionState });
    pc.oniceconnectionstatechange = () => { if (pc.iceConnectionState === 'failed') send({ t: 'state', id: m.id, state: 'failed' }); };
    try {
      const offer = await pc.createOffer();
      await pc.setLocalDescription(offer);
      send({ t: 'offer', id: m.id, sdp: pc.localDescription.sdp });
    } catch (e) { log(m.id, 'offer: ' + e); send({ t: 'state', id: m.id, state: 'failed' }); }
  }

  // One line per session so a support log shows what the link actually did:
  // wall time, bytes on the wire, frames, codec and whether it went via TURN.
  async function reportStats(s, id) {
    if (s.pc.connectionState === 'new') return;
    const stats = await s.pc.getStats();
    let out = null, pair = null;
    stats.forEach(r => {
      if (r.type === 'outbound-rtp' && r.kind === 'video') out = r;
      if (r.type === 'candidate-pair' && r.state === 'succeeded' && (!pair || r.nominated)) pair = r;
    });
    if (!out) return;
    const secs = Math.max(0.001, (performance.now() - s.startedAt) / 1000);
    const codec = out.codecId ? stats.get(out.codecId) : null;
    const local = pair && pair.localCandidateId ? stats.get(pair.localCandidateId) : null;
    const remote = pair && pair.remoteCandidateId ? stats.get(pair.remoteCandidateId) : null;
    send({ t: 'stats', id, message: secs.toFixed(1) + 's, ' + Math.round((out.bytesSent || 0) / 1024) + ' KB sent (' +
      ((out.bytesSent || 0) * 8 / secs / 1e6).toFixed(2) + ' Mbit/s), ' + (out.framesEncoded || 0) + ' frames encoded, ' +
      (out.framesSent || 0) + ' sent, ' + (out.frameWidth || 0) + 'x' + (out.frameHeight || 0) + ', ' +
      (codec ? codec.mimeType : 'codec ?') + ', path ' + (local ? local.candidateType : '?') + '->' + (remote ? remote.candidateType : '?') });
  }

  async function draw(s, m) {
    if (!s.canvas) return;
    s.pending = m;
    if (s.drawing) return;
    s.drawing = true;
    while (s.pending) {
      const f = s.pending; s.pending = null;
      try {
        const img = new Image();
        img.src = 'data:image/jpeg;base64,' + f.data;
        await img.decode();
        if (s.canvas.width !== img.naturalWidth || s.canvas.height !== img.naturalHeight) {
          s.canvas.width = img.naturalWidth; s.canvas.height = img.naturalHeight;
        }
        s.ctx.drawImage(img, 0, 0);
        s.track.requestFrame();
      } catch (e) { log(m.id, 'draw: ' + e); }
    }
    s.drawing = false;
  }

  ws.onmessage = async (ev) => {
    let m; try { m = JSON.parse(ev.data); } catch { return; }
    const s = sessions.get(m.id);
    try {
      switch (m.t) {
        case 'create': await create(m); break;
        case 'frame': if (s) draw(s, m); break;
        case 'answer':
          if (!s) return;
          await s.pc.setRemoteDescription({ type: 'answer', sdp: m.sdp });
          s.remoteSet = true;
          for (const c of s.ice.splice(0)) { try { await s.pc.addIceCandidate(c); } catch (e) { log(m.id, 'ice: ' + e); } }
          break;
        case 'ice':
          if (!s) return;
          if (!s.remoteSet) { s.ice.push(m.candidate); break; }
          try { await s.pc.addIceCandidate(m.candidate); } catch (e) { log(m.id, 'ice: ' + e); }
          break;
        case 'close':
          if (!s) return;
          sessions.delete(m.id);
          try { await reportStats(s, m.id); } catch {}
          try { s.track.stop(); } catch {}
          try { for (const t of s.pc.getSenders()) { if (t.track) t.track.stop(); } } catch {}
          try { s.pc.close(); } catch {}
          break;
      }
    } catch (e) { log(m.id, m.t + ': ' + e); }
  };
})();
</script>`;
}

class IabRtcBridgeHost {
    private port = 0;
    private token = randomBytes(16).toString('hex');
    private win: BrowserWindow | null = null;
    private ws: WebSocket | null = null;
    private ready = false;
    private codecs: string[] = [];
    private openWaiters: Array<{ resolve: () => void; reject: (e: Error) => void }> = [];
    private openTimer: NodeJS.Timeout | null = null;
    private idleTimer: NodeJS.Timeout | null = null;
    private sessions = new Map<string, { handlers: RtcSessionHandlers; closed: boolean }>();

    /** The API port the bridge page dials back to; set once the server listens. */
    configure(port: number): void {
        this.port = port;
    }

    /** The bridge page for the hidden window (served by the API server on loopback); null unless the per-run token matches. */
    page(token: string): string | null {
        if (!token || token !== this.token || !this.available) return null;
        return bridgeHtml(`ws://127.0.0.1:${this.port}/ws/iab-rtc-bridge?token=${this.token}`);
    }

    get available(): boolean {
        return this.port > 0;
    }

    /** Video codecs the bridge reported (empty until a bridge has come up). */
    get videoCodecs(): string[] {
        return this.codecs;
    }

    /** The bridge page's loopback socket arrived on the API server. */
    attachBridgeSocket(ws: WebSocket, token: string): boolean {
        if (!token || token !== this.token || !this.win) return false;
        if (this.ws && this.ws !== ws) {
            try {
                this.ws.close();
            } catch {
                // replaced
            }
        }
        this.ws = ws;
        ws.on('message', raw => this.onBridgeMessage(String(raw)));
        ws.on('close', () => {
            if (this.ws !== ws) return;
            this.ws = null;
            this.ready = false;
            this.failAll('bridge socket closed');
        });
        return true;
    }

    async createSession(opts: {
        iceServers: RtcIceServer[];
        relayOnly?: boolean;
        width?: number;
        height?: number;
        /** Capture a desktop source in the bridge instead of painting frames. */
        source?: RtcDisplaySource;
        /** Encoder ceiling in bit/s (8 Mbit/s when omitted). */
        maxBitrate?: number;
        handlers: RtcSessionHandlers;
    }): Promise<RtcSession> {
        if (!this.available) throw new Error('WebRTC bridge is not available');
        await this.ensureBridge();
        const id = randomBytes(8).toString('hex');
        this.sessions.set(id, { handlers: opts.handlers, closed: false });
        if (this.idleTimer) {
            clearTimeout(this.idleTimer);
            this.idleTimer = null;
        }
        this.post({ t: 'create', id, iceServers: opts.iceServers, relayOnly: !!opts.relayOnly, width: opts.width, height: opts.height, source: opts.source, maxBitrate: opts.maxBitrate });
        return {
            id,
            sendFrame: (frame: IabFrame) => {
                const s = this.sessions.get(id);
                if (!s || s.closed || !this.ws) return;
                if (this.ws.bufferedAmount > MAX_BRIDGE_BUFFERED_BYTES) return;
                this.post({ t: 'frame', id, data: frame.data, width: frame.width, height: frame.height });
            },
            answer: (sdp: string) => this.post({ t: 'answer', id, sdp }),
            addIce: (candidate: unknown) => this.post({ t: 'ice', id, candidate }),
            close: () => this.closeSession(id),
        };
    }

    private closeSession(id: string): void {
        const s = this.sessions.get(id);
        if (!s) return;
        s.closed = true;
        this.sessions.delete(id);
        this.post({ t: 'close', id });
        if (this.sessions.size === 0 && !this.idleTimer) {
            this.idleTimer = setTimeout(() => {
                this.idleTimer = null;
                if (this.sessions.size === 0) this.teardown();
            }, IDLE_TEARDOWN_MS);
        }
    }

    private post(msg: Record<string, unknown>): void {
        if (!this.ws || this.ws.readyState !== this.ws.OPEN) return;
        try {
            this.ws.send(JSON.stringify(msg));
        } catch {
            // closing
        }
    }

    private onBridgeMessage(raw: string): void {
        let m: Record<string, unknown>;
        try {
            m = JSON.parse(raw);
        } catch {
            return;
        }
        if (m.t === 'ready') {
            this.ready = true;
            this.codecs = Array.isArray(m.codecs) ? m.codecs.filter((c): c is string => typeof c === 'string') : [];
            const waiters = this.openWaiters.splice(0);
            if (this.openTimer) {
                clearTimeout(this.openTimer);
                this.openTimer = null;
            }
            for (const w of waiters) w.resolve();
            return;
        }
        if (m.t === 'log') {
            console.warn(`[iab-rtc] bridge${typeof m.id === 'string' ? ` ${m.id}` : ''}: ${String(m.message)}`);
            return;
        }
        if (m.t === 'stats') {
            console.log(`[iab-rtc] session ${String(m.id)}: ${String(m.message)}`);
            return;
        }
        const s = typeof m.id === 'string' ? this.sessions.get(m.id) : undefined;
        if (!s || s.closed) return;
        try {
            switch (m.t) {
                case 'offer':
                    if (typeof m.sdp === 'string') s.handlers.onOffer(m.sdp);
                    break;
                case 'ice':
                    s.handlers.onIce(m.candidate);
                    break;
                case 'state':
                    if (typeof m.state === 'string') s.handlers.onState(m.state);
                    break;
                case 'input':
                    if (typeof m.msg === 'string') s.handlers.onInput(m.msg);
                    break;
                case 'source':
                    s.handlers.onSource?.(
                        m.kind === 'display' ? 'display' : 'canvas',
                        typeof m.width === 'number' ? m.width : undefined,
                        typeof m.height === 'number' ? m.height : undefined
                    );
                    break;
                default:
                    break;
            }
        } catch (e) {
            console.warn('[iab-rtc] handler failed:', e);
        }
    }

    private failAll(reason: string): void {
        for (const [id, s] of this.sessions) {
            s.closed = true;
            this.sessions.delete(id);
            try {
                s.handlers.onState('failed');
            } catch {
                // viewer gone
            }
        }
        if (this.sessions.size === 0) this.teardown();
        const waiters = this.openWaiters.splice(0);
        for (const w of waiters) w.reject(new Error(`WebRTC bridge unavailable: ${reason}`));
    }

    private ensureBridge(): Promise<void> {
        if (this.ready && this.ws && this.win && !this.win.isDestroyed()) return Promise.resolve();
        return new Promise<void>((resolve, reject) => {
            this.openWaiters.push({ resolve, reject });
            if (this.win && !this.win.isDestroyed()) return;
            try {
                this.spawnWindow();
            } catch (e) {
                this.failAll(e instanceof Error ? e.message : String(e));
                return;
            }
            if (!this.openTimer) {
                this.openTimer = setTimeout(() => {
                    this.openTimer = null;
                    if (!this.ready) this.failAll('bridge did not come up in time');
                }, BRIDGE_OPEN_TIMEOUT_MS);
            }
        });
    }

    private spawnWindow(): void {
        const win = new BrowserWindow({
            show: false,
            width: 64,
            height: 64,
            skipTaskbar: true,
            focusable: false,
            webPreferences: {
                sandbox: true,
                contextIsolation: true,
                nodeIntegration: false,
                // The encoder must keep running while this window is never shown.
                backgroundThrottling: false,
            },
        });
        this.win = win;
        win.on('closed', () => {
            if (this.win !== win) return;
            this.win = null;
            this.ws = null;
            this.ready = false;
            this.failAll('bridge window closed');
        });
        win.webContents.on('render-process-gone', (_e, details) => {
            console.warn('[iab-rtc] bridge renderer gone:', details.reason);
            this.teardown();
        });
        // Loopback HTTP, not a data: URL - see bridgeHtml.
        void win.loadURL(`http://127.0.0.1:${this.port}/iab-rtc-bridge?token=${this.token}`).catch(e => {
            console.warn('[iab-rtc] bridge load failed:', e);
            this.failAll('bridge page failed to load');
        });
    }

    private teardown(): void {
        const win = this.win;
        this.win = null;
        this.ready = false;
        if (this.ws) {
            try {
                this.ws.close();
            } catch {
                // already closed
            }
            this.ws = null;
        }
        if (win && !win.isDestroyed()) {
            try {
                win.destroy();
            } catch {
                // already gone
            }
        }
        if (this.sessions.size > 0) this.failAll('bridge torn down');
    }
}

export const iabRtcBridge = new IabRtcBridgeHost();
