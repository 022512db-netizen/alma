/**
 * Remote Browser sound: what the viewed tab plays, heard on the viewer.
 *
 * A screencast is pictures only, and the Chrome Relay extension has no
 * tabCapture (it needs the user to click the extension on that very tab).
 * So the sound is taken inside the page instead, over the CDP the relay
 * already gives: a script in the page's own world sends what its <video>
 * and <audio> elements play (captureStream) and what its Web Audio contexts
 * send to their speakers, mixed, through a binding (Runtime.addBinding,
 * which needs no Runtime.enable) as small IMA ADPCM chunks:
 * 24 kHz stereo, about 24 KB/s, nothing at all while the page is silent.
 * The page still plays on this computer as before; nothing is rerouted.
 *
 * A chunk is self-contained: 8 bytes of decoder state (for left, then
 * right: predictor int16 LE, step index uint8, a zero byte), then one byte
 * per frame, left in the low nibble, right in the high one. One that is
 * lost is a gap, not noise from then on.
 */

import type { ChromeRelay } from './chrome-live';

export const AUDIO_RATE = 24_000;
export const AUDIO_CHANNELS = 2;
export const AUDIO_CODEC = 'ima-adpcm';
const BINDING = '__almaAudioOut';

/** The page's side. Plain JS (it is sent as text, not bundled); it installs
 *  once per document, and `__almaAudio.on()/off()` start and stop sending. */
export const AUDIO_CAPTURE_SCRIPT = String.raw`(() => {
if (window.__almaAudio) { window.__almaAudio.on(); return; }
const RATE = ${AUDIO_RATE};
const STEPS = [7,8,9,10,11,12,13,14,16,17,19,21,23,25,28,31,34,37,41,45,50,55,60,66,73,80,88,97,107,118,130,143,157,173,190,209,230,253,279,307,337,371,408,449,494,544,598,658,724,796,876,963,1060,1166,1282,1411,1552,1707,1878,2066,2272,2499,2749,3024,3327,3660,4026,4428,4871,5358,5894,6484,7132,7845,8630,9493,10442,11487,12635,13899,15289,16818,18500,20350,22385,24623,27086,29794,32767];
const INDEX = [-1,-1,-1,-1,2,4,6,8,-1,-1,-1,-1,2,4,6,8];
const enc = [{ p: 0, i: 0 }, { p: 0, i: 0 }];
const nibble = (st, x) => {
  const s = Math.max(-32768, Math.min(32767, Math.round(x * 32767)));
  let step = STEPS[st.i], diff = s - st.p, n = 0;
  if (diff < 0) { n = 8; diff = -diff; }
  let delta = step >> 3;
  if (diff >= step) { n |= 4; diff -= step; delta += step; }
  step >>= 1;
  if (diff >= step) { n |= 2; diff -= step; delta += step; }
  step >>= 1;
  if (diff >= step) { n |= 1; delta += step; }
  st.p = Math.max(-32768, Math.min(32767, n & 8 ? st.p - delta : st.p + delta));
  st.i = Math.max(0, Math.min(88, st.i + INDEX[n]));
  return n;
};
// L and R at RATE -> one chunk, base64.
const encode = (L, R) => {
  const out = new Uint8Array(8 + L.length);
  const v = new DataView(out.buffer);
  v.setInt16(0, enc[0].p, true); out[2] = enc[0].i;
  v.setInt16(4, enc[1].p, true); out[6] = enc[1].i;
  for (let k = 0; k < L.length; k++) out[8 + k] = nibble(enc[0], L[k]) | (nibble(enc[1], R[k]) << 4);
  let bin = '';
  for (let k = 0; k < out.length; k += 0x8000) bin += String.fromCharCode.apply(null, out.subarray(k, k + 0x8000));
  return btoa(bin);
};
let on = true, rescan = () => {};
const api = { on() { on = true; rescan(); }, off() { on = false; }, encode };
window.__almaAudio = api;
const AC = window.AudioContext || window.webkitAudioContext;
if (!AC || !window.AudioNode) return;

let ctx = null, mix = null;
// The resampler: a low-pass (Butterworth, 10 kHz) at the context's rate,
// then linear steps down to RATE, carried across buffers.
const rs = { step: 1, t: 0, prev: [0, 0], b: null, z: [[0, 0], [0, 0]] };
const lowpass = (x, ch) => {
  const b = rs.b, z = rs.z[ch], y = new Float32Array(x.length);
  for (let k = 0; k < x.length; k++) {
    const o = b[0] * x[k] + z[0];
    z[0] = b[1] * x[k] - b[3] * o + z[1];
    z[1] = b[2] * x[k] - b[4] * o;
    y[k] = o;
  }
  return y;
};
const resample = (L, R) => {
  const n = L.length, oL = [], oR = [];
  let t = rs.t;
  for (; t < n - 1; t += rs.step) {
    const i = Math.floor(t), f = t - i;
    const l0 = i < 0 ? rs.prev[0] : L[i], r0 = i < 0 ? rs.prev[1] : R[i];
    oL.push(l0 + (L[i + 1] - l0) * f);
    oR.push(r0 + (R[i + 1] - r0) * f);
  }
  rs.t = t - n;
  rs.prev = [L[n - 1], R[n - 1]];
  return [oL, oR];
};
const ensure = () => {
  if (ctx) return ctx;
  ctx = new AC();
  rs.step = ctx.sampleRate / RATE;
  const w = Math.tan(Math.PI * Math.min(10000, ctx.sampleRate * 0.45) / ctx.sampleRate), q = Math.SQRT1_2;
  const nrm = 1 / (1 + w / q + w * w);
  rs.b = [w * w * nrm, 2 * w * w * nrm, w * w * nrm, 2 * (w * w - 1) * nrm, (1 - w / q + w * w) * nrm];
  mix = ctx.createGain();
  const proc = ctx.createScriptProcessor(4096, 2, 2);
  const sink = ctx.createGain();
  sink.gain.value = 0;
  mix.connect(proc);
  proc.connect(sink);
  sink.connect(ctx.destination);
  proc.onaudioprocess = e => {
    if (!on) return;
    const ib = e.inputBuffer;
    const L = ib.getChannelData(0), R = ib.numberOfChannels > 1 ? ib.getChannelData(1) : L;
    let peak = 0;
    for (let k = 0; k < L.length; k += 4) peak = Math.max(peak, Math.abs(L[k]), Math.abs(R[k]));
    const [oL, oR] = resample(lowpass(L, 0), lowpass(R, 1));
    if (peak < 1e-4 || !oL.length) return;
    try { window.${BINDING}(encode(oL, oR)); } catch (_) {}
  };
  return ctx;
};
const resume = () => { if (ctx && ctx.state === 'suspended') ctx.resume().catch(() => {}); };
addEventListener('pointerdown', resume, true);
addEventListener('keydown', resume, true);

// <video> and <audio>: what they play, copied (the element still plays here).
const fed = new WeakSet();
const feed = el => {
  if (!on || fed.has(el) || !el.captureStream) return;
  let stream;
  try { stream = el.captureStream(); } catch (_) { return; }
  fed.add(el);
  const c = ensure();
  let src = null;
  const hook = () => {
    if (src || !stream.getAudioTracks().length) return;
    try { src = c.createMediaStreamSource(stream); src.connect(mix); } catch (_) {}
  };
  hook();
  stream.addEventListener('addtrack', hook);
  resume();
};
const play = HTMLMediaElement.prototype.play;
HTMLMediaElement.prototype.play = function () { const r = play.apply(this, arguments); try { feed(this); } catch (_) {} return r; };
document.addEventListener('playing', e => { if (e.target instanceof HTMLMediaElement) feed(e.target); }, true);
rescan = () => { resume(); for (const el of document.querySelectorAll('video,audio')) if (!el.paused) feed(el); };
rescan();

// Web Audio: whatever reaches a context's speakers also reaches ours.
const taps = new WeakMap();
const connect = AudioNode.prototype.connect, disconnect = AudioNode.prototype.disconnect;
const tapOf = dest => {
  if (!(dest instanceof AudioDestinationNode) || dest.context === ctx || !dest.context.createMediaStreamDestination) return null;
  let tap = taps.get(dest.context);
  if (!tap) {
    tap = dest.context.createMediaStreamDestination();
    taps.set(dest.context, tap);
    connect.call(ensure().createMediaStreamSource(tap.stream), mix);
  }
  return tap;
};
AudioNode.prototype.connect = function (dest) {
  const r = connect.apply(this, arguments);
  try { const tap = tapOf(dest); if (tap) connect.call(this, tap); } catch (_) {}
  return r;
};
AudioNode.prototype.disconnect = function (dest) {
  const r = disconnect.apply(this, arguments);
  try { if (dest instanceof AudioDestinationNode && taps.has(dest.context)) disconnect.call(this, taps.get(dest.context)); } catch (_) {}
  return r;
};
})();`;

// One capture per tab, shared by everyone listening to it.
interface AudioCast {
    subscribers: Set<(chunk: string) => void>;
    stop: () => void;
}
const audioCasts = new Map<number, AudioCast>();

/** Sends the tab's sound to onChunk (base64 ADPCM) until the returned stop. */
export function subscribeAudio(relay: ChromeRelay, tabId: number, onChunk: (chunk: string) => void): () => void {
    let cast = audioCasts.get(tabId);
    if (!cast) {
        const c: AudioCast = { subscribers: new Set(), stop: () => {} };
        let scriptId: string | null = null;
        let stopped = false;
        // eslint-disable-next-line @typescript-eslint/no-explicit-any
        const onBinding = (p: any, from?: number) => {
            if (from !== tabId || p?.name !== BINDING || typeof p.payload !== 'string') return;
            for (const s of c.subscribers) s(p.payload);
        };
        relay.onCDPEvent('Runtime.bindingCalled', onBinding);
        c.stop = () => {
            stopped = true;
            relay.offCDPEvent('Runtime.bindingCalled', onBinding);
            relay.sendCDP(tabId, 'Runtime.evaluate', { expression: 'window.__almaAudio && window.__almaAudio.off()' }).catch(() => {});
            if (scriptId) relay.sendCDP(tabId, 'Page.removeScriptToEvaluateOnNewDocument', { identifier: scriptId }).catch(() => {});
            relay.sendCDP(tabId, 'Runtime.removeBinding', { name: BINDING }).catch(() => {});
        };
        audioCasts.set(tabId, c);
        cast = c;
        (async () => {
            await relay.sendCDP(tabId, 'Runtime.addBinding', { name: BINDING });
            const added = await relay.sendCDP(tabId, 'Page.addScriptToEvaluateOnNewDocument', { source: AUDIO_CAPTURE_SCRIPT });
            if (typeof added?.identifier === 'string') {
                scriptId = added.identifier;
                if (stopped) relay.sendCDP(tabId, 'Page.removeScriptToEvaluateOnNewDocument', { identifier: scriptId }).catch(() => {});
            }
            if (!stopped) await relay.sendCDP(tabId, 'Runtime.evaluate', { expression: AUDIO_CAPTURE_SCRIPT });
        })().catch(() => {});
    }
    const c = cast;
    c.subscribers.add(onChunk);
    return () => {
        c.subscribers.delete(onChunk);
        if (c.subscribers.size === 0 && audioCasts.get(tabId) === c) {
            audioCasts.delete(tabId);
            c.stop();
        }
    };
}
