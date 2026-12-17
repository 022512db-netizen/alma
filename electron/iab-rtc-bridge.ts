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
 *   main -> bridge : {t:'create', id, iceServers, relayOnly, source?, audio?, maxBitrate?, startBitrate?, minBitrate?, cursor?, hevc444?}
 *                    cursor: false leaves the Mac's cursor out of a display capture (the phone draws its
 *                    own pointer); {t:'update', id, cursor} changes it while the session runs
 *                    {t:'update', id, display, maxWidth?, maxHeight?, fps?} moves a display capture to that
 *                    display on the same connection (the phone keeps its last picture until the new one's
 *                    first); answered by a source message, or {t:'retarget', id, error} (start the video again)
 *                    source {kind:'display', id, maxWidth?, maxHeight?} captures that desktop
 *                    source as the video track directly (no canvas); frames are then ignored
 *                    audio: with a display source, the computer's own sound goes along as
 *                    a stereo Opus track (system loopback; macOS 13+, Windows)
 *                    {t:'frame', id, data, width, height}
 *                    {t:'answer', id, sdp} | {t:'ice', id, candidate} | {t:'close', id}
 *   main -> bridge : {t:'vdisplay', id: key, width, height}   (native bridge on macOS only) makes, or
 *                    remakes, the display at the phone's shape for a phone showing the picture in
 *                    width×height points (0×0 takes it away), answered
 *                    {t:'vdisplay', id, displayId, x, y, width, height, scale} | {t:'vdisplay', id, removed} | {.., error}
 *                    (desktop-native app/sl_vdisplay.go)
 *                    {t:'vdwindow', id: key, window}   moves a window the phone's dock chose onto key's display
 *   bridge -> main : {t:'ready', codecs, motion?, virtualDisplay?}   // motion: opens the negotiated 'motion' channel (id 100)
 *                    {t:'source', id, kind:'display'|'canvas', width?, height?, audio?, hidesCursor?, display?, lost?}
 *                    hidesCursor: the capture honours `cursor` (the native bridge; Chromium's always draws it)
 *                    {t:'offer', id, sdp} | {t:'ice', id, candidate}
 *                    {t:'state', id, state} | {t:'input', id, msg} | {t:'log', id?, message} | {t:'stats', id, message}
 *
 * The native desktop app (desktop-native) runs this server headless, with no
 * BrowserWindow to host a bridge page; it is the bridge itself instead. Its
 * host socket (/ws/iab-host) carries the same wire wrapped as
 * {type:'rtc_bridge', m:<bridge message>} both ways; once it has said `ready`
 * every new session goes to it. Electron never attaches one.
 */

import { BrowserWindow } from './headless/electron-shim';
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
    /**
     * Which picture source the track ended up on (a display capture may fall back to the canvas), and whether the computer's sound goes along.
     * hidesCursor: the capture leaves the Mac's cursor out of the picture when asked (`cursor: false`); the native
     * bridge's display capture does, Chromium's does not.
     */
    /** `moved`: the capture's display went away and it moved to `moved.display` (the native bridge's watchdog). */
    onSource?(
        kind: 'display' | 'canvas',
        width?: number,
        height?: number,
        audio?: boolean,
        hidesCursor?: boolean,
        moved?: { display: number; lost: number }
    ): void;
    /** Encoder and link numbers every couple of seconds while the picture streams. */
    onStats?(stats: RtcLiveStats): void;
    /** The capture couldn't move to the display asked (update `display`): start the video again. */
    onRetargetFailed?(error: string): void;
}

/** What the sender's encoder and ICE pair are doing right now (getStats, every ~2 s). */
export interface RtcLiveStats {
    width: number;
    height: number;
    fps: number;
    /** Bits actually sent over the last interval. */
    kbps: number;
    /** The bandwidth estimate the encoder is asked to fill. */
    targetKbps: number;
    /** Mean quantizer over the interval (H.264: ~20 crisp, 30+ soft, 40+ mush); 0 when unknown. */
    qp: number;
    rttMs: number;
    codec: string;
    /** H.264 profile-level-id as negotiated (e.g. 640c1f), or ''. */
    profile: string;
    encoder: string;
    /** local->remote ICE candidate types, e.g. host->host or relay->relay. */
    path: string;
    /** qualityLimitationReason: none, bandwidth, cpu or other. */
    limit: string;
    /** Encoder restarts forced so a sharper key frame replaces the first, starved one. */
    refreshes: number;
    /** Video frames sent so far (the native bridge). */
    frames?: number;
    /** The native bridge's capture watchdog (sl_rtcwatch.go): its last picture's age, and its restarts. */
    captureAgeMs?: number;
    captureRestarts?: number;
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
    /** New limits while the session runs (a viewer's quality, its size, a session in the background); omitted ones stay. */
    update(limits: RtcSessionLimits): void;
    close(): void;
}

export interface RtcSessionLimits {
    /** The display capture's box, pixels. */
    maxWidth?: number;
    maxHeight?: number;
    fps?: number;
    /** Encoder ceiling, bit/s. */
    maxBitrate?: number;
    /** The captured window's new size in pixels, after it was resized: the capture refits to it. */
    sourceWidth?: number;
    sourceHeight?: number;
    /** false leaves the Mac's cursor out of a display capture (the phone draws its own pointer); true puts it back. */
    cursor?: boolean;
    /** Moves the capture to this display (the phone's display came or went), on the same connection. */
    display?: number;
    /** Forces an immediate IDR key frame and capture refresh. */
    refresh?: boolean;
}

// Frames still queued on the loopback socket past this are stale: the
// encoder is behind, so newer frames replace them rather than pile up.
const MAX_BRIDGE_BUFFERED_BYTES = 6_000_000;
const IDLE_TEARDOWN_MS = 45_000;
const BRIDGE_OPEN_TIMEOUT_MS = 15_000;

export function bridgeCanvasOptions(platform: NodeJS.Platform): { alpha: false; desynchronized?: true; willReadFrequently?: true } {
    return platform === 'linux' ? { alpha: false, willReadFrequently: true } : { alpha: false, desynchronized: true };
}

function bridgeHtml(wsUrl: string): string {
    const CANVAS_OPTIONS = bridgeCanvasOptions(process.platform);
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
    send({ t: 'ready', codecs: [...new Set(codecs)], motion: true });
  };
  ws.onclose = () => { for (const s of sessions.values()) { if (s.statsTimer) clearInterval(s.statsTimer); try { s.pc.close(); } catch {} } sessions.clear(); };

  async function create(m) {
    let canvas = null, ctx = null, stream = null, track = null, audioTrack = null, sourceKind = 'canvas';
    if (m.source && m.source.kind === 'display' && m.source.id) {
      // The Mac screen itself: Chromium captures and encodes it with no
      // JPEG round trip, so the phone sees the desktop at full motion.
      const video = { mandatory: {
        chromeMediaSource: 'desktop', chromeMediaSourceId: m.source.id,
        maxWidth: m.source.maxWidth || 1920, maxHeight: m.source.maxHeight || 1920, maxFrameRate: m.fps || 30,
      } };
      // The computer's sound rides along when the phone asked for it: the
      // system loopback (ScreenCaptureKit on macOS, under the same Screen
      // Recording grant as the picture). Where it can't be had the picture
      // still comes, silent.
      if (m.audio) {
        try {
          stream = await navigator.mediaDevices.getUserMedia({ audio: { mandatory: { chromeMediaSource: 'desktop' } }, video });
          audioTrack = stream.getAudioTracks()[0] || null;
        } catch (e) { log(m.id, 'display capture with sound: ' + e); stream = null; }
      }
      try {
        if (!stream) stream = await navigator.mediaDevices.getUserMedia({ audio: false, video });
        track = stream.getVideoTracks()[0];
        sourceKind = 'display';
      } catch (e) { log(m.id, 'display capture: ' + e); stream = null; track = null; audioTrack = null; }
    }
    if (!track) {
      canvas = document.createElement('canvas');
      canvas.width = m.width || 1024; canvas.height = m.height || 768;
      // Linux: an accelerated 2D canvas hands the WebRTC encoder blank
      // frames on some GPU stacks (NVIDIA + Wayland: Ozone pixmap binding
      // fails, the phone sees solid green). A CPU-backed canvas is what
      // --disable-accelerated-2d-canvas gives, for this one canvas only.
      ctx = canvas.getContext('2d', ${JSON.stringify(CANVAS_OPTIONS)});
      ctx.fillStyle = '#fff'; ctx.fillRect(0, 0, canvas.width, canvas.height);
      stream = canvas.captureStream(0);
      track = stream.getVideoTracks()[0];
    }
    // Screen content: keep text crisp over smooth motion.
    try { track.contentHint = 'detail'; } catch {}
    // A capture the system ends (the window's stream torn down under it)
    // sends nothing more while the link stays up, and the phone froze on
    // its last frame (Discord: jym): end the link, so the phone asks again.
    if (sourceKind === 'display') track.addEventListener('ended', () => {
      if (sessions.get(m.id) !== s) return;
      log(m.id, 'display capture ended');
      send({ t: 'state', id: m.id, state: 'failed' });
    });
    try {
      const st = track.getSettings ? track.getSettings() : {};
      send({ t: 'source', id: m.id, kind: sourceKind, width: st.width, height: st.height, audio: !!audioTrack });
    } catch {}
    const pc = new RTCPeerConnection({
      iceServers: m.iceServers || [],
      iceTransportPolicy: m.relayOnly ? 'relay' : 'all',
      bundlePolicy: 'max-bundle',
    });
    const s = { pc, canvas, ctx, track, audioTrack, drawing: false, pending: null, remoteSet: false, ice: [], dc: null, startedAt: performance.now(), sender: null, bitrate: null, statsTimer: null, last: null, keyBitrate: 0, keyAt: 0, refreshes: 0, nudge: false };
    sessions.set(m.id, s);
    const dc = pc.createDataChannel('input', { ordered: true });
    dc.onmessage = (e) => send({ t: 'input', id: m.id, msg: String(e.data) });
    // The pointer's moves on a channel of their own: unordered, never resent
    // (screen-live.ts MOTION_CHANNEL_ID; negotiated, so an older phone never sees it).
    const motion = pc.createDataChannel('motion', { ordered: false, maxRetransmits: 0, negotiated: true, id: 100 });
    motion.onmessage = (e) => send({ t: 'input', id: m.id, msg: String(e.data) });
    s.dc = dc;
    const transceiver = pc.addTransceiver(track, {
      direction: 'sendonly',
      streams: [stream],
      sendEncodings: [{ maxBitrate: m.maxBitrate || 8_000_000, maxFramerate: m.fps || 30 }],
    });
    try {
      // H.264 first, and within it High profile (CABAC + 8x8 transform) before
      // Main before Baseline: the same bits keep more text legible. The phone
      // decodes Constrained High in hardware.
      const caps = RTCRtpSender.getCapabilities('video').codecs;
      const h264 = caps.filter(c => /h264/i.test(c.mimeType)).sort((a, b) => h264Rank(a) - h264Rank(b));
      const rest = caps.filter(c => !/h264/i.test(c.mimeType));
      if (h264.length) transceiver.setCodecPreferences([...h264, ...rest]);
    } catch (e) { log(m.id, 'codec preference: ' + e); }
    try {
      const p = transceiver.sender.getParameters();
      p.degradationPreference = 'maintain-resolution';
      await transceiver.sender.setParameters(p);
    } catch {}
    s.sender = transceiver.sender;
    if (audioTrack) {
      // Music and films, not a voice call: full-band Opus (see mungeOpus).
      try { audioTrack.contentHint = 'music'; } catch {}
      try {
        pc.addTransceiver(audioTrack, { direction: 'sendonly', streams: [stream], sendEncodings: [{ maxBitrate: OPUS_MAX_BITRATE }] });
      } catch (e) { log(m.id, 'audio track: ' + e); }
    }
    s.bitrate = { start: m.startBitrate || 0, min: m.minBitrate || 0, max: m.maxBitrate || 0 };
    pc.onicecandidate = (e) => { if (e.candidate) send({ t: 'ice', id: m.id, candidate: e.candidate.toJSON() }); };
    pc.onconnectionstatechange = () => {
      send({ t: 'state', id: m.id, state: pc.connectionState });
      if (pc.connectionState === 'connected' && !s.statsTimer) {
        s.statsTimer = setInterval(() => { liveStats(s, m.id).catch(() => {}); }, STATS_INTERVAL_MS);
      }
    };
    pc.oniceconnectionstatechange = () => { if (pc.iceConnectionState === 'failed') send({ t: 'state', id: m.id, state: 'failed' }); };
    try {
      const offer = await pc.createOffer();
      await pc.setLocalDescription(offer);
      send({ t: 'offer', id: m.id, sdp: swapH264Profile(pc.localDescription.sdp, H264_HIGH, H264_CONSTRAINED_HIGH) });
    } catch (e) { log(m.id, 'offer: ' + e); send({ t: 'state', id: m.id, state: 'failed' }); }
  }

  // A viewer's new quality, its window's new size, a session gone to the
  // background: the capture's box and rate, then the sender's.
  async function update(s, m) {
    if (s.track && !s.canvas && (m.maxWidth || m.fps)) {
      const c = {};
      if (m.maxWidth && m.maxHeight) { c.width = { max: m.maxWidth }; c.height = { max: m.maxHeight }; }
      if (m.fps) c.frameRate = { max: m.fps };
      try { await s.track.applyConstraints(c); } catch (e) { log(m.id, 'update constraints: ' + e); }
      try {
        const st = s.track.getSettings ? s.track.getSettings() : {};
        send({ t: 'source', id: m.id, kind: 'display', width: st.width, height: st.height, audio: !!s.audioTrack });
      } catch {}
    }
    if (s.sender && (m.maxBitrate || m.fps)) {
      try {
        const p = s.sender.getParameters();
        for (const e of p.encodings || []) {
          if (m.maxBitrate) e.maxBitrate = m.maxBitrate;
          if (m.fps) e.maxFramerate = m.fps;
        }
        await s.sender.setParameters(p);
        if (m.maxBitrate && s.bitrate) s.bitrate.max = m.maxBitrate;
      } catch (e) { log(m.id, 'update encoder: ' + e); }
    }
  }

  // Chromium offers H.264 High as profile-level-id 64001f, but the phone's
  // hardware decoder factory only advertises Constrained High (640c1f), and
  // libwebrtc treats the two as different profiles -- so without help the
  // answer falls all the way back to Baseline, which costs real sharpness
  // per bit (no CABAC / 8x8 transforms) on a text-heavy desktop.  The
  // bitstream is what matters, and a High stream decodes fine on the phone:
  // advertise 640c1f to the phone, and translate its answer back to 64001f
  // so Chromium keeps the codec it actually offered.
  const H264_HIGH = '64001f';
  const H264_CONSTRAINED_HIGH = '640c1f';
  function swapH264Profile(sdp, from, to) {
    return sdp.replace(new RegExp('(a=fmtp:[0-9]+ [^\\r\\n]*profile-level-id=)' + from, 'g'), '$1' + to);
  }

  const STATS_INTERVAL_MS = 2000;
  const OPUS_MAX_BITRATE = 128000;

  // The phone's answer decides how Opus is sent: without stereo=1 Chromium
  // folds the desktop's sound to mono, and without a bitrate it encodes it
  // like speech (~32 kbit/s).
  function mungeOpus(sdp) {
    const lines = sdp.split('\\r\\n');
    let pt = null;
    for (const l of lines) {
      const r = /^a=rtpmap:(\\d+) opus\\/48000/i.exec(l);
      if (r) { pt = r[1]; break; }
    }
    if (pt === null) return sdp;
    const extra = ['stereo=1', 'sprop-stereo=1', 'maxaveragebitrate=' + OPUS_MAX_BITRATE];
    const head = 'a=fmtp:' + pt + ' ';
    const hasFmtp = lines.some(l => l.startsWith(head));
    const out = [];
    for (const l of lines) {
      if (l.startsWith(head)) {
        const kept = l.slice(head.length).split(';').filter(p => p && !/^(stereo|sprop-stereo|maxaveragebitrate)=/.test(p.trim()));
        out.push(head + kept.concat(extra).join(';'));
        continue;
      }
      out.push(l);
      if (!hasFmtp && l.startsWith('a=rtpmap:' + pt + ' ')) out.push(head + extra.join(';'));
    }
    return out.join('\\r\\n');
  }

  // A sharper key frame is worth forcing once the estimate has grown this
  // much past what the last one was encoded at ...
  const REFRESH_GROWTH = 1.8;
  // ... but not more often than this, and only a few times per session.
  const REFRESH_MIN_GAP_MS = 2500;
  const REFRESH_MAX = 5;

  function h264Rank(c) {
    const f = String(c.sdpFmtpLine || '').toLowerCase();
    const r = /profile-level-id=([0-9a-f]{6})/.exec(f);
    const profile = r ? r[1].slice(0, 2) : '42';
    const p = profile === '64' ? 0 : profile === '4d' ? 1 : 2;
    return p * 2 + (/packetization-mode=1/.test(f) ? 0 : 1);
  }

  // Chromium's bandwidth estimator starts every connection near 300 kbit/s
  // and takes 5-15 s to climb; a desktop that then holds still keeps the
  // key frame encoded at that starved rate. x-google-start-bitrate on the
  // negotiated send codecs (the remote answer is what the sender reads)
  // starts the estimate where a screen needs it, and the floor keeps a
  // lossy link from grinding the picture down to mush.
  function mungeBitrate(sdp, b) {
    if (!b || !(b.start || b.min || b.max)) return sdp;
    const params = [];
    if (b.start) params.push('x-google-start-bitrate=' + Math.round(b.start / 1000));
    if (b.min) params.push('x-google-min-bitrate=' + Math.round(b.min / 1000));
    if (b.max) params.push('x-google-max-bitrate=' + Math.round(b.max / 1000));
    const extra = params.join(';');
    const lines = sdp.split('\\r\\n');
    const video = new Set();
    const hasFmtp = new Set();
    for (const l of lines) {
      const r = /^a=rtpmap:(\\d+) (H264|H265|VP9|VP8|AV1)\\//i.exec(l);
      if (r) video.add(r[1]);
      const f = /^a=fmtp:(\\d+) /.exec(l);
      if (f) hasFmtp.add(f[1]);
    }
    const out = [];
    for (const l of lines) {
      const f = /^a=fmtp:(\\d+) (.*)$/.exec(l);
      if (f && video.has(f[1])) { out.push('a=fmtp:' + f[1] + ' ' + f[2] + ';' + extra); continue; }
      out.push(l);
      const r = /^a=rtpmap:(\\d+) /.exec(l);
      if (r && video.has(r[1]) && !hasFmtp.has(r[1])) out.push('a=fmtp:' + r[1] + ' ' + extra);
    }
    return out.join('\\r\\n');
  }

  async function collect(s) {
    const stats = await s.pc.getStats();
    let out = null, pair = null;
    stats.forEach(r => {
      if (r.type === 'outbound-rtp' && r.kind === 'video') out = r;
      if (r.type === 'candidate-pair' && r.state === 'succeeded' && (!pair || r.nominated)) pair = r;
    });
    if (!out) return null;
    const codec = out.codecId ? stats.get(out.codecId) : null;
    const local = pair && pair.localCandidateId ? stats.get(pair.localCandidateId) : null;
    const remote = pair && pair.remoteCandidateId ? stats.get(pair.remoteCandidateId) : null;
    const fmtp = codec && codec.sdpFmtpLine ? String(codec.sdpFmtpLine) : '';
    const prof = /profile-level-id=([0-9a-fA-F]{6})/.exec(fmtp);
    return { out, pair, codec, local, remote, profile: prof ? prof[1].toLowerCase() : '' };
  }

  // Every couple of seconds while connected: what the encoder is doing, so
  // the phone can show it and a support log can say why a picture was soft.
  async function liveStats(s, id) {
    const c = await collect(s);
    if (!c) return;
    const now = performance.now();
    const prev = s.last || { at: s.startedAt, bytes: 0, frames: 0, qp: 0 };
    const dt = Math.max(0.001, (now - prev.at) / 1000);
    const bytes = c.out.bytesSent || 0, frames = c.out.framesEncoded || 0, qpSum = c.out.qpSum || 0;
    const dFrames = frames - prev.frames;
    const live = {
      width: c.out.frameWidth || 0, height: c.out.frameHeight || 0,
      fps: Math.round(dFrames / dt),
      kbps: Math.round((bytes - prev.bytes) * 8 / dt / 1000),
      targetKbps: Math.round((c.out.targetBitrate || 0) / 1000),
      qp: dFrames > 0 ? Math.round((qpSum - prev.qp) / dFrames) : 0,
      rttMs: c.pair && typeof c.pair.currentRoundTripTime === 'number' ? Math.round(c.pair.currentRoundTripTime * 1000) : 0,
      codec: c.codec ? String(c.codec.mimeType).replace(/^video\\//, '') : '',
      profile: c.profile,
      encoder: String(c.out.encoderImplementation || ''),
      path: (c.local ? c.local.candidateType : '?') + '->' + (c.remote ? c.remote.candidateType : '?'),
      limit: String(c.out.qualityLimitationReason || ''),
      refreshes: s.refreshes || 0,
    };
    s.last = { at: now, bytes, frames, qp: qpSum };
    send({ t: 'stats', id, live });
    maybeRefresh(s, id, c.out.targetBitrate || 0, now);
  }

  // The estimate has climbed well past the rate the current key frame was
  // encoded at: restart the encoder (a changed max bitrate reconfigures it)
  // so the next frame is a key frame at the new rate. Without this a desktop
  // that holds still keeps showing the starved first key frame.
  async function maybeRefresh(s, id, target, now) {
    if (!s.sender || !target) return;
    if (!s.keyBitrate) { s.keyBitrate = target; s.keyAt = now; return; }
    if ((s.refreshes || 0) >= REFRESH_MAX) return;
    if (target < s.keyBitrate * REFRESH_GROWTH || now - s.keyAt < REFRESH_MIN_GAP_MS) return;
    try {
      const p = s.sender.getParameters();
      if (!p.encodings || !p.encodings.length) return;
      const cap = s.bitrate.max || 8_000_000;
      s.nudge = !s.nudge;
      p.encodings[0].maxBitrate = cap - (s.nudge ? 1000 : 0);
      await s.sender.setParameters(p);
      s.keyBitrate = target; s.keyAt = now; s.refreshes = (s.refreshes || 0) + 1;
    } catch (e) { log(id, 'refresh: ' + e); }
  }

  // One line per session so a support log shows what the link actually did:
  // wall time, bytes on the wire, frames, codec and whether it went via TURN.
  async function reportStats(s, id) {
    if (s.pc.connectionState === 'new') return;
    const c = await collect(s);
    if (!c) return;
    const out = c.out;
    const secs = Math.max(0.001, (performance.now() - s.startedAt) / 1000);
    send({ t: 'stats', id, message: secs.toFixed(1) + 's, ' + Math.round((out.bytesSent || 0) / 1024) + ' KB sent (' +
      ((out.bytesSent || 0) * 8 / secs / 1e6).toFixed(2) + ' Mbit/s), ' + (out.framesEncoded || 0) + ' frames encoded, ' +
      (out.framesSent || 0) + ' sent, ' + (out.frameWidth || 0) + 'x' + (out.frameHeight || 0) + ', ' +
      (c.codec ? c.codec.mimeType : 'codec ?') + (c.profile ? ' ' + c.profile : '') + ', ' + (out.encoderImplementation || 'encoder ?') +
      ', ' + (s.refreshes || 0) + ' refreshes, path ' + (c.local ? c.local.candidateType : '?') + '->' + (c.remote ? c.remote.candidateType : '?') });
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
          await s.pc.setRemoteDescription({
            type: 'answer',
            sdp: mungeOpus(mungeBitrate(swapH264Profile(m.sdp, H264_CONSTRAINED_HIGH, H264_HIGH), s.bitrate)),
          });
          s.remoteSet = true;
          for (const c of s.ice.splice(0)) { try { await s.pc.addIceCandidate(c); } catch (e) { log(m.id, 'ice: ' + e); } }
          break;
        case 'ice':
          if (!s) return;
          if (!s.remoteSet) { s.ice.push(m.candidate); break; }
          try { await s.pc.addIceCandidate(m.candidate); } catch (e) { log(m.id, 'ice: ' + e); }
          break;
        case 'update': if (s) update(s, m); break;
        case 'close':
          if (!s) return;
          sessions.delete(m.id);
          if (s.statsTimer) { clearInterval(s.statsTimer); s.statsTimer = null; }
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

/** The display at the phone's shape: its CGDirectDisplayID and place on the desktop, in points. */
export interface VirtualDisplayInfo {
    id: number;
    x: number;
    y: number;
    width: number;
    height: number;
    scale: number;
}

type VirtualDisplayReply = { info: VirtualDisplayInfo | null } | { error: string };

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
    private sessions = new Map<string, { handlers: RtcSessionHandlers; closed: boolean; native: boolean }>();
    // The native app's host socket, once it has said it can bridge.
    private native: WebSocket | null = null;
    private nativeCodecs: string[] = [];
    private nativeMotion = false;
    private nativeVirtualDisplay = false;
    private vdWaiters = new Map<string, Array<(r: VirtualDisplayReply) => void>>();
    private vdWindowWaiters = new Map<string, Array<(moved: boolean) => void>>();
    private motionChannel = false;

    /** The API port the bridge page dials back to; set once the server listens. */
    configure(port: number): void {
        this.port = port;
    }

    /** The bridge page for the hidden window (served by the API server on loopback); null unless the per-run token matches. */
    page(token: string): string | null {
        if (!token || token !== this.token || !this.available) return null;
        return bridgeHtml(`ws://127.0.0.1:${this.port}/ws/iab-rtc-bridge?token=${this.token}`);
    }

    /**
     * Whether a session can be made now. Headless (alma-server) there is no
     * Chromium to host the bridge page (the shim's window never loads), so
     * only the native app's bridge counts: without it a session would wait
     * BRIDGE_OPEN_TIMEOUT_MS and fail with "bridge did not come up in time",
     * an error the phone showed over the screen (X: @shenggxhz).
     */
    get available(): boolean {
        if (this.port <= 0) return false;
        return process.env.ALMA_HEADLESS === '1' ? this.nativeReady : true;
    }

    /** Resolves true as soon as `available` is, or with `available` after `ms` (the native app's bridge may be about to say it is ready). */
    whenAvailable(ms: number): Promise<boolean> {
        if (this.available || this.port <= 0) return Promise.resolve(this.available);
        return new Promise(resolve => {
            const done = () => {
                clearTimeout(timer);
                this.availableWaiters.delete(done);
                resolve(this.available);
            };
            const timer = setTimeout(done, ms);
            this.availableWaiters.add(done);
        });
    }

    /** Video codecs the bridge reported (empty until a bridge has come up). */
    get videoCodecs(): string[] {
        return this.nativeReady ? this.nativeCodecs : this.codecs;
    }

    /** The bridge opens the negotiated 'motion' channel (pointer moves, unordered and never resent). */
    get motion(): boolean {
        return this.nativeReady ? this.nativeMotion : this.motionChannel;
    }

    private get nativeReady(): boolean {
        return !!this.native && this.native.readyState === this.native.OPEN;
    }

    /**
     * The native desktop app's host socket (/ws/iab-host): it bridges
     * sessions itself once it sends {type:'rtc_bridge', m:{t:'ready'}}.
     */
    attachNativeHost(ws: WebSocket): void {
        ws.on('message', raw => {
            let msg: { type?: unknown; m?: unknown };
            try {
                msg = JSON.parse(String(raw));
            } catch {
                return;
            }
            if (!msg || msg.type !== 'rtc_bridge' || !msg.m || typeof msg.m !== 'object') return;
            const m = msg.m as Record<string, unknown>;
            if (m.t === 'ready') {
                if (this.native && this.native !== ws) this.failSessions('native bridge replaced', s => s.native);
                this.native = ws;
                this.nativeCodecs = Array.isArray(m.codecs) ? m.codecs.filter((c): c is string => typeof c === 'string') : [];
                this.nativeMotion = m.motion === true;
                this.nativeVirtualDisplay = m.virtualDisplay === true;
                if (this.nativeVirtualDisplay) for (const fn of [...this.vdBackListeners]) fn();
                for (const fn of [...this.availableWaiters]) fn();
                return;
            }
            if (this.native !== ws) return;
            this.onBridgeObject(m);
        });
        ws.on('close', () => {
            if (this.native !== ws) return;
            this.native = null;
            this.failSessions('native bridge closed', s => s.native);
            // The native app takes the phone's display away with the socket.
            this.answerVirtualDisplays({ error: 'native bridge closed' });
            this.answerVirtualDisplayWindows(false);
            // ...and the one already showing (it quit, or crashed): whoever
            // shows it is told, never left showing a display that is gone.
            for (const fn of [...this.vdGoneListeners]) fn();
        });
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
        /** Encoder box ceiling in pixels for screenshot-fed (canvas) sessions. */
        maxWidth?: number;
        maxHeight?: number;
        /** Capture a desktop source in the bridge instead of painting frames. */
        source?: RtcDisplaySource;
        /** Send the computer's sound along with a display source. */
        audio?: boolean;
        /** Encoder ceiling in bit/s (8 Mbit/s when omitted). */
        maxBitrate?: number;
        /** Where the bandwidth estimate starts, bit/s (Chromium's default is ~300 kbit/s). */
        startBitrate?: number;
        /** Floor for the estimate, bit/s. */
        minBitrate?: number;
        /** Frame-rate cap (30 when omitted). */
        fps?: number;
        /** false: the Mac's cursor is left out of a display capture from the start (the phone draws its own). */
        cursor?: boolean;
        /** H.265 from 4:4:4 pictures, for a viewer that asked (the native bridge only). */
        hevc444?: boolean;
        handlers: RtcSessionHandlers;
    }): Promise<RtcSession> {
        if (!this.available) throw new Error('WebRTC bridge is not available');
        const native = this.nativeReady;
        if (!native) await this.ensureBridge();
        const id = randomBytes(8).toString('hex');
        this.sessions.set(id, { handlers: opts.handlers, closed: false, native });
        if (this.idleTimer && !native) {
            clearTimeout(this.idleTimer);
            this.idleTimer = null;
        }
        const nativeWs = native ? this.native : null;
        const post = (msg: Record<string, unknown>) => (nativeWs ? this.postNative(nativeWs, msg) : this.post(msg));
        post({
            t: 'create',
            id,
            iceServers: opts.iceServers,
            relayOnly: !!opts.relayOnly,
            width: opts.width,
            height: opts.height,
            ...(opts.maxWidth ? { maxWidth: opts.maxWidth } : {}),
            ...(opts.maxHeight ? { maxHeight: opts.maxHeight } : {}),
            source: opts.source,
            audio: !!opts.audio,
            maxBitrate: opts.maxBitrate,
            startBitrate: opts.startBitrate,
            minBitrate: opts.minBitrate,
            ...(opts.fps ? { fps: opts.fps } : {}),
            ...(opts.cursor === false ? { cursor: false } : {}),
            ...(opts.hevc444 ? { hevc444: true } : {}),
        });
        return {
            id,
            sendFrame: (frame: IabFrame) => {
                const s = this.sessions.get(id);
                const sock = nativeWs ?? this.ws;
                if (!s || s.closed || !sock) return;
                if (sock.bufferedAmount > MAX_BRIDGE_BUFFERED_BYTES) return;
                post({ t: 'frame', id, data: frame.data, width: frame.width, height: frame.height });
            },
            answer: (sdp: string) => post({ t: 'answer', id, sdp }),
            addIce: (candidate: unknown) => post({ t: 'ice', id, candidate }),
            update: (limits: RtcSessionLimits) => {
                const s = this.sessions.get(id);
                if (!s || s.closed) return;
                post({ t: 'update', id, ...limits });
            },
            close: () => this.closeSession(id),
        };
    }

    private closeSession(id: string): void {
        const s = this.sessions.get(id);
        if (!s) return;
        s.closed = true;
        this.sessions.delete(id);
        if (s.native) {
            if (this.native) this.postNative(this.native, { t: 'close', id });
            return;
        }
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

    private postNative(ws: WebSocket, m: Record<string, unknown>): void {
        if (ws.readyState !== ws.OPEN) return;
        try {
            ws.send(JSON.stringify({ type: 'rtc_bridge', m }));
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
            this.motionChannel = m.motion === true;
            const waiters = this.openWaiters.splice(0);
            if (this.openTimer) {
                clearTimeout(this.openTimer);
                this.openTimer = null;
            }
            for (const w of waiters) w.resolve();
            return;
        }
        this.onBridgeObject(m);
    }

    private vdGoneListeners = new Set<() => void>();
    private vdBackListeners = new Set<() => void>();
    private availableWaiters = new Set<() => void>();

    /**
     * `gone` runs when the native app's socket closes (its displays went
     * with it), `back` when a native app that can make them is ready again.
     * Answers the unsubscribe.
     */
    onVirtualDisplays(gone: () => void, back: () => void): () => void {
        this.vdGoneListeners.add(gone);
        this.vdBackListeners.add(back);
        return () => {
            this.vdGoneListeners.delete(gone);
            this.vdBackListeners.delete(back);
        };
    }

    /** Whether the bridge can make the display at the phone's shape (the native app on macOS). */
    get virtualDisplays(): boolean {
        return this.nativeReady && this.nativeVirtualDisplay;
    }

    /**
     * Makes (or remakes) the display at the shape of a phone showing the
     * picture in width×height points, under `key`; 0×0 takes it away.
     * Answers where it is (null once taken away). One at a time: another
     * key's request takes the display over.
     */
    /**
     * Moves window `windowId` onto `key`'s display and reports whether it moved.
     * Older native bridges don't reply to `vdwindow`; timing out returns `true`
     * so callers still run a best-effort post-move focus raise.
     */
    moveWindowOnto(key: string, windowId: number): Promise<boolean> {
        const ws = this.native;
        if (!ws || !this.virtualDisplays) return Promise.resolve(false);
        const waiterKey = `${key}:${windowId}`;
        return new Promise(resolve => {
            const done = (moved: boolean) => {
                clearTimeout(timer);
                const list = this.vdWindowWaiters.get(waiterKey);
                const i = list?.indexOf(done) ?? -1;
                if (list && i >= 0) list.splice(i, 1);
                if (list && list.length === 0) this.vdWindowWaiters.delete(waiterKey);
                resolve(moved);
            };
            const timer = setTimeout(() => done(true), 1500);
            timer.unref?.();
            const list = this.vdWindowWaiters.get(waiterKey) ?? [];
            list.push(done);
            this.vdWindowWaiters.set(waiterKey, list);
            this.postNative(ws, { t: 'vdwindow', id: key, window: windowId });
        });
    }

    virtualDisplay(key: string, width: number, height: number): Promise<VirtualDisplayInfo | null> {
        const ws = this.native;
        if (!ws || !this.virtualDisplays) return Promise.reject(new Error("unsupported: this Mac can't make a virtual display"));
        return new Promise((resolve, reject) => {
            const timer = setTimeout(() => done({ error: 'the virtual display did not come up in time' }), 25_000);
            const done = (r: VirtualDisplayReply) => {
                clearTimeout(timer);
                const list = this.vdWaiters.get(key);
                const i = list?.indexOf(done) ?? -1;
                if (list && i >= 0) list.splice(i, 1);
                if (list && list.length === 0) this.vdWaiters.delete(key);
                if ('error' in r) reject(new Error(r.error));
                else resolve(r.info);
            };
            const list = this.vdWaiters.get(key) ?? [];
            list.push(done);
            this.vdWaiters.set(key, list);
            this.postNative(ws, { t: 'vdisplay', id: key, width: Math.round(width), height: Math.round(height) });
        });
    }

    private answerVirtualDisplays(r: VirtualDisplayReply, key?: string): void {
        for (const [k, list] of [...this.vdWaiters]) {
            if (key !== undefined && k !== key) continue;
            // In order: the bridge answers one key's requests one by one.
            if (key !== undefined) list[0]?.(r);
            else for (const w of [...list]) w(r);
        }
    }

    private answerVirtualDisplayWindows(moved: boolean, waiterKey?: string): void {
        for (const [k, list] of [...this.vdWindowWaiters]) {
            if (waiterKey !== undefined && k !== waiterKey) continue;
            if (waiterKey !== undefined) list[0]?.(moved);
            else for (const w of [...list]) w(moved);
        }
    }

    /** A bridge -> main message about one session (either bridge). */
    private onBridgeObject(m: Record<string, unknown>): void {
        if (m.t === 'vdwindow') {
            if (typeof m.id !== 'string' || typeof m.window !== 'number') return;
            this.answerVirtualDisplayWindows(m.moved === true, `${m.id}:${m.window}`);
            return;
        }
        if (m.t === 'vdisplay') {
            if (typeof m.id !== 'string') return;
            if (typeof m.error === 'string') {
                this.answerVirtualDisplays({ error: m.error }, m.id);
                return;
            }
            const num = (v: unknown) => (typeof v === 'number' && Number.isFinite(v) ? v : 0);
            const info: VirtualDisplayInfo | null =
                typeof m.displayId === 'number' && m.displayId > 0
                    ? { id: m.displayId, x: num(m.x), y: num(m.y), width: num(m.width), height: num(m.height), scale: num(m.scale) || 2 }
                    : null;
            this.answerVirtualDisplays({ info }, m.id);
            return;
        }
        if (m.t === 'log') {
            console.warn(`[iab-rtc] bridge${typeof m.id === 'string' ? ` ${m.id}` : ''}: ${String(m.message)}`);
            return;
        }
        if (m.t === 'stats') {
            if (m.live && typeof m.live === 'object') {
                const s = typeof m.id === 'string' ? this.sessions.get(m.id) : undefined;
                if (s && !s.closed) {
                    try {
                        s.handlers.onStats?.(m.live as RtcLiveStats);
                    } catch (e) {
                        console.warn('[iab-rtc] stats handler failed:', e);
                    }
                }
                return;
            }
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
                        typeof m.height === 'number' ? m.height : undefined,
                        m.audio === true,
                        m.hidesCursor === true,
                        typeof m.lost === 'number' && m.lost > 0 && typeof m.display === 'number' && m.display > 0
                            ? { display: m.display, lost: m.lost }
                            : undefined
                    );
                    break;
                case 'retarget':
                    s.handlers.onRetargetFailed?.(typeof m.error === 'string' ? m.error : 'retarget failed');
                    break;
                default:
                    break;
            }
        } catch (e) {
            console.warn('[iab-rtc] handler failed:', e);
        }
    }

    private failAll(reason: string): void {
        this.failSessions(reason, s => !s.native);
        if (this.sessions.size === 0 || ![...this.sessions.values()].some(s => !s.native)) this.teardown();
        const waiters = this.openWaiters.splice(0);
        for (const w of waiters) w.reject(new Error(`WebRTC bridge unavailable: ${reason}`));
    }

    private failSessions(_reason: string, which: (s: { native: boolean }) => boolean): void {
        for (const [id, s] of this.sessions) {
            if (!which(s)) continue;
            s.closed = true;
            this.sessions.delete(id);
            try {
                s.handlers.onState('failed');
            } catch {
                // viewer gone
            }
        }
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
        if ([...this.sessions.values()].some(s => !s.native)) this.failAll('bridge torn down');
    }
}

export const iabRtcBridge = new IabRtcBridgeHost();
