/**
 * Doubao's streaming recognizer (Volcengine 大模型流式语音识别), in its
 * "streaming input" mode: the whole recording goes up over one WebSocket and
 * the settled text comes back after the last packet.
 *
 *   wss://openspeech.bytedance.com/api/v3/sauc/bigmodel_nostream
 *   resources volc.seedasr.sauc.* (model 2.0) and volc.bigasr.sauc.* (1.0)
 *   https://www.volcengine.com/docs/6561/1354869
 *
 * It is what the phones use and what a new Volcengine account can still
 * open: the flash file API (录音文件识别极速版, volc.bigasr.auc_turbo) that
 * doubao.ts tries first is off the console for new users, so a new key got
 * a 403 from every desktop dictation (Discord: Kong).
 *
 * Frames are Volcengine's binary protocol: a 4-byte header (version 1 and
 * header size 1 word; message type and flags; serialization and
 * compression; reserved), a big-endian payload size, the payload.
 */

import { randomUUID } from 'crypto';
import { gunzipSync } from 'zlib';
import { parseWav } from './wav';
import { SpeechProviderError, type SttRequest } from './types';

export const DOUBAO_STREAM_URL = 'wss://openspeech.bytedance.com/api/v3/sauc/bigmodel_nostream';
/** What is tried, in order, when the key has no flash API: 2.0 then 1.0, by the hour then by concurrency. */
export const DOUBAO_STREAM_RESOURCES = [
    'volc.seedasr.sauc.duration',
    'volc.bigasr.sauc.duration',
    'volc.seedasr.sauc.concurrent',
    'volc.bigasr.sauc.concurrent',
];
/** 200 ms of 16 kHz 16-bit mono, the packet size Volcengine suggests. */
export const DOUBAO_STREAM_PACKET = 6400;
const DOUBAO_STREAM_RATE = 16000;
/** Empty audio: a silent recording, not a failure. */
const DOUBAO_STREAM_EMPTY = 45000002;
const TIMEOUT_MS = 30_000;

const MSG_FULL_REQUEST = 0b0001;
const MSG_AUDIO = 0b0010;
const MSG_SERVER_RESPONSE = 0b1001;
const MSG_SERVER_ERROR = 0b1111;
const FLAG_SEQUENCE = 0b0001;
const FLAG_LAST = 0b0010;

export interface DoubaoStreamCreds {
    appId?: string;
    apiKey: string;
}

/** The little of a ws WebSocket this needs, so the tests can stand in for it. */
export interface DoubaoSocket {
    send(data: Buffer): void;
    close(): void;
    on(event: 'open' | 'close', fn: () => void): unknown;
    on(event: 'message', fn: (data: Buffer) => void): unknown;
    on(event: 'error', fn: (err: Error) => void): unknown;
}

export type DoubaoSocketOpener = (url: string, headers: Record<string, string>) => Promise<DoubaoSocket>;

/** A refusal of the key or resource at the handshake (401/403): the next resource may be taken. */
export class DoubaoStreamRefused extends SpeechProviderError {
    constructor(status: number, message: string) {
        super('Doubao', status, message);
        this.name = 'DoubaoStreamRefused';
    }
}

export function doubaoStreamHeaders(cfg: DoubaoStreamCreds, resource: string): Record<string, string> {
    const auth: Record<string, string> = cfg.appId ? { 'X-Api-App-Key': cfg.appId, 'X-Api-Access-Key': cfg.apiKey } : { 'X-Api-Key': cfg.apiKey };
    return { ...auth, 'X-Api-Resource-Id': resource, 'X-Api-Request-Id': randomUUID(), 'X-Api-Connect-Id': randomUUID(), 'X-Api-Sequence': '-1' };
}

export function doubaoFrame(type: number, flags: number, serialization: number, payload: Buffer): Buffer {
    const head = Buffer.from([0x11, (type << 4) | flags, serialization << 4, 0x00, 0, 0, 0, 0]);
    head.writeUInt32BE(payload.length, 4);
    return Buffer.concat([head, payload]);
}

export type DoubaoReply = { kind: 'result'; text: string | null; last: boolean } | { kind: 'error'; code: number; message: string } | null;

/** One server frame: a (partial or last) result, an error, or null for anything else. */
export function parseDoubaoReply(b: Buffer): DoubaoReply {
    if (b.length < 4) return null;
    const headerSize = (b[0] & 0x0f) * 4;
    const type = b[1] >> 4;
    const flags = b[1] & 0x0f;
    const compression = b[2] & 0x0f;
    let i = headerSize;
    const u32 = (): number | null => {
        if (i + 4 > b.length) return null;
        const v = b.readUInt32BE(i);
        i += 4;
        return v;
    };
    const body = (size: number | null): Buffer | null => {
        if (size === null || i + size > b.length) return null;
        const raw = b.subarray(i, i + size);
        try {
            return compression === 1 ? gunzipSync(raw) : raw;
        } catch {
            return null;
        }
    };
    if (type === MSG_SERVER_ERROR) {
        const code = u32() ?? 0;
        const msg = body(u32());
        return { kind: 'error', code, message: msg ? msg.toString('utf8') : '' };
    }
    if (type === MSG_SERVER_RESPONSE) {
        if (flags & FLAG_SEQUENCE) u32();
        const payload = body(u32());
        let text: string | null = null;
        if (payload && payload.length) {
            try {
                const json = JSON.parse(payload.toString('utf8')) as { result?: { text?: unknown } };
                if (typeof json.result?.text === 'string') text = json.result.text;
            } catch {
                // a frame with no JSON: nothing to read
            }
        }
        return { kind: 'result', text, last: (flags & FLAG_LAST) !== 0 };
    }
    return null;
}

/** 16-bit PCM of any rate and channel count as 16 kHz mono (channels averaged, linear interpolation). */
function to16kMono(pcm: Buffer, rate: number, channels: number): Buffer {
    const frames = Math.floor(pcm.length / (2 * channels));
    const mono = new Float64Array(frames);
    for (let f = 0; f < frames; f++) {
        let sum = 0;
        for (let c = 0; c < channels; c++) sum += pcm.readInt16LE((f * channels + c) * 2);
        mono[f] = sum / channels;
    }
    if (rate === DOUBAO_STREAM_RATE) {
        const out = Buffer.alloc(frames * 2);
        for (let f = 0; f < frames; f++) out.writeInt16LE(Math.round(mono[f]), f * 2);
        return out;
    }
    const n = Math.floor((frames * DOUBAO_STREAM_RATE) / rate);
    const out = Buffer.alloc(n * 2);
    for (let k = 0; k < n; k++) {
        const pos = (k * rate) / DOUBAO_STREAM_RATE;
        const a = Math.floor(pos);
        const b = Math.min(a + 1, frames - 1);
        const v = mono[a] + (mono[b] - mono[a]) * (pos - a);
        out.writeInt16LE(Math.max(-32768, Math.min(32767, Math.round(v))), k * 2);
    }
    return out;
}

export interface DoubaoStreamAudio {
    format: 'pcm' | 'ogg' | 'mp3';
    codec: 'raw' | 'opus';
    packets: Buffer[];
}

function chunks(data: Buffer, size: number): Buffer[] {
    const out: Buffer[] = [];
    for (let i = 0; i < data.length; i += size) out.push(data.subarray(i, i + size));
    if (out.length === 0) out.push(Buffer.alloc(0));
    return out;
}

/** The recording as the streaming API takes it: 16 kHz mono PCM from a WAV, Ogg/Opus or MP3 as is. */
export function doubaoStreamAudio(req: SttRequest): DoubaoStreamAudio {
    const mime = req.mimeType.toLowerCase();
    const name = req.fileName.toLowerCase();
    const isRiff = req.audio.length >= 12 && req.audio.toString('ascii', 0, 4) === 'RIFF';
    if (isRiff || mime.includes('wav') || name.endsWith('.wav')) {
        const w = parseWav(req.audio);
        if (w.audioFormat !== 1 || w.bitsPerSample !== 16) {
            throw new SpeechProviderError('Doubao', 0, `streaming recognition takes 16-bit PCM WAV, not format ${w.audioFormat} at ${w.bitsPerSample} bits`);
        }
        return { format: 'pcm', codec: 'raw', packets: chunks(to16kMono(w.data, w.sampleRate, w.channels), DOUBAO_STREAM_PACKET) };
    }
    if (mime.includes('ogg') || mime.includes('opus') || name.endsWith('.ogg') || name.endsWith('.opus') || name.endsWith('.oga')) {
        return { format: 'ogg', codec: 'opus', packets: chunks(req.audio, 16 * 1024) };
    }
    if (mime.includes('mpeg') || mime.includes('mp3') || name.endsWith('.mp3')) {
        return { format: 'mp3', codec: 'raw', packets: chunks(req.audio, 16 * 1024) };
    }
    throw new SpeechProviderError('Doubao', 0, `streaming recognition takes WAV, Ogg/Opus or MP3, not ${req.mimeType || req.fileName}`);
}

export function doubaoStreamSetup(audio: DoubaoStreamAudio): Buffer {
    return Buffer.from(
        JSON.stringify({
            user: { uid: 'alma' },
            audio: { format: audio.format, codec: audio.codec, rate: DOUBAO_STREAM_RATE, bits: 16, channel: 1 },
            request: { model_name: 'bigmodel', enable_itn: true, enable_punc: true, enable_ddc: true, result_type: 'full' },
        })
    );
}

/** A refusal at the handshake as ws reports it: "Unexpected server response: 403". */
function handshakeStatus(err: Error): number | null {
    const m = /Unexpected server response: (\d{3})/.exec(err.message);
    return m ? Number(m[1]) : null;
}

export const openDoubaoSocket: DoubaoSocketOpener = async (url, headers) => {
    const [{ default: WebSocket }, { getProxyNodeAgent }] = await Promise.all([import('ws'), import('../network')]);
    const agent = getProxyNodeAgent(url);
    return new WebSocket(url, { headers, handshakeTimeout: 10_000, ...(agent ? { agent } : {}) }) as unknown as DoubaoSocket;
};

/** One recognition with one resource; throws DoubaoStreamRefused when the handshake is refused. */
export async function doubaoStreamOnce(cfg: DoubaoStreamCreds, resource: string, audio: DoubaoStreamAudio, open: DoubaoSocketOpener = openDoubaoSocket, timeoutMs = TIMEOUT_MS): Promise<string> {
    const socket = await open(DOUBAO_STREAM_URL, doubaoStreamHeaders(cfg, resource));
    return new Promise<string>((resolve, reject) => {
        let text = '';
        let got = false;
        let done = false;
        const finish = (err: Error | null, out?: string) => {
            if (done) return;
            done = true;
            clearTimeout(timer);
            try {
                socket.close();
            } catch {
                // already closed
            }
            if (err) reject(err);
            else resolve(out ?? text);
        };
        const timer = setTimeout(() => {
            if (got) finish(null, text);
            else finish(new SpeechProviderError('Doubao', 0, 'no answer from the streaming recognizer'));
        }, timeoutMs);
        socket.on('open', () => {
            try {
                socket.send(doubaoFrame(MSG_FULL_REQUEST, 0, 1, doubaoStreamSetup(audio)));
                audio.packets.forEach((p, n) => socket.send(doubaoFrame(MSG_AUDIO, n === audio.packets.length - 1 ? FLAG_LAST : 0, 0, p)));
            } catch (e) {
                finish(e instanceof Error ? e : new Error(String(e)));
            }
        });
        socket.on('message', data => {
            const r = parseDoubaoReply(Buffer.isBuffer(data) ? data : Buffer.from(data as ArrayBuffer));
            if (!r) return;
            if (r.kind === 'error') {
                if (r.code === DOUBAO_STREAM_EMPTY) finish(null, '');
                else finish(new SpeechProviderError('Doubao', 0, `${r.code} ${r.message}`.trim()));
                return;
            }
            if (r.text !== null) {
                text = r.text;
                got = true;
            }
            if (r.last) finish(null, text);
        });
        socket.on('error', err => {
            const status = handshakeStatus(err);
            if (status === 401 || status === 403) finish(new DoubaoStreamRefused(status, `HTTP ${status} for ${resource}`));
            else finish(new SpeechProviderError('Doubao', status ?? 0, err.message));
        });
        socket.on('close', () => {
            if (got) finish(null, text);
            else finish(new SpeechProviderError('Doubao', 0, 'the streaming recognizer closed without a result'));
        });
    });
}

/**
 * Recognition over the streaming API: the given resource, or each known one
 * until one is not refused. Answers the text and the resource that took it.
 */
export async function doubaoStreamTranscribe(
    cfg: DoubaoStreamCreds,
    req: SttRequest,
    opts: { resources?: string[]; open?: DoubaoSocketOpener; timeoutMs?: number } = {}
): Promise<{ text: string; resource: string }> {
    const audio = doubaoStreamAudio(req);
    const resources = opts.resources?.length ? opts.resources : DOUBAO_STREAM_RESOURCES;
    let refused: DoubaoStreamRefused | null = null;
    for (const resource of resources) {
        try {
            const text = await doubaoStreamOnce(cfg, resource, audio, opts.open, opts.timeoutMs);
            return { text: text.trim(), resource };
        } catch (e) {
            if (!(e instanceof DoubaoStreamRefused)) throw e;
            refused ??= e;
        }
    }
    throw refused ?? new SpeechProviderError('Doubao', 0, 'no streaming resource to try');
}
