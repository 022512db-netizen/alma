/**
 * DashScope's WebSocket speech APIs, for the Qwen models the HTTP
 * endpoints do not take:
 *
 *   inference  wss://<host>/api-ws/v1/inference/
 *     run-task → task-started → audio (binary) or continue-task (text) →
 *     finish-task → result-generated… / binary audio → task-finished
 *     (task-failed carries error_code and error_message). Paraformer and
 *     Fun-ASR real-time recognition (format and sample_rate required),
 *     CosyVoice synthesis.
 *     https://help.aliyun.com/zh/model-studio/websocket-for-paraformer-real-time-service
 *     https://help.aliyun.com/zh/model-studio/cosyvoice-websocket-api
 *
 *   realtime   wss://<host>/api-ws/v1/realtime?model=<model>
 *     session.created → session.update → input_*_buffer.append/commit →
 *     session.finish → session.finished; errors as type "error".
 *     Qwen3-ASR-Flash-Realtime and Qwen-TTS-Realtime.
 *     https://help.aliyun.com/zh/model-studio/qwen-asr-realtime-interaction-process
 *     https://help.aliyun.com/zh/model-studio/qwen-tts-realtime
 */

import { randomUUID } from 'crypto';
import { parseWav, pcm16Mono, pcm16ToWav } from './wav';
import { SpeechProviderError, type SttRequest } from './types';

/** The little of a ws WebSocket this needs, so the tests can stand in for it. */
export interface DashscopeSocket {
    send(data: string | Buffer): void;
    close(): void;
    on(event: 'open' | 'close', fn: () => void): unknown;
    on(event: 'message', fn: (data: Buffer, isBinary: boolean) => void): unknown;
    on(event: 'error', fn: (err: Error) => void): unknown;
}

export type DashscopeSocketOpener = (url: string, headers: Record<string, string>) => Promise<DashscopeSocket>;

export const openDashscopeSocket: DashscopeSocketOpener = async (url, headers) => {
    const [{ default: WebSocket }, { getProxyNodeAgent }] = await Promise.all([import('ws'), import('../network')]);
    const agent = getProxyNodeAgent(url);
    return new WebSocket(url, { headers, handshakeTimeout: 10_000, ...(agent ? { agent } : {}) }) as unknown as DashscopeSocket;
};

export interface DashscopeWsOptions {
    open?: DashscopeSocketOpener;
    timeoutMs?: number;
}

const TIMEOUT_MS = 60_000;
/** 100 ms of 16 kHz 16-bit mono. */
const PACKET = 3200;
/** CosyVoice and Qwen-TTS-Realtime speak 16-bit PCM at this rate. */
export const DASHSCOPE_WS_TTS_RATE = 24000;

const fail = (message: string, status = 0) => new SpeechProviderError('DashScope', status, message);

function wsHost(httpHost: string): string {
    return httpHost.replace(/^http/, 'ws');
}

export function dashscopeInferenceUrl(httpHost: string): string {
    return `${wsHost(httpHost)}/api-ws/v1/inference/`;
}

export function dashscopeRealtimeUrl(httpHost: string, model: string): string {
    return `${wsHost(httpHost)}/api-ws/v1/realtime?model=${encodeURIComponent(model)}`;
}

/** A refusal at the handshake as ws reports it: "Unexpected server response: 401". */
function handshakeError(err: Error): SpeechProviderError {
    const m = /Unexpected server response: (\d{3})/.exec(err.message);
    const status = m ? Number(m[1]) : 0;
    if (status === 401 || status === 403) return fail(`HTTP ${status}: the key was refused (is it for this region?)`, status);
    return fail(err.message, status);
}

// eslint-disable-next-line @typescript-eslint/no-explicit-any -- server events, read field by field
type Json = Record<string, any>;

interface Session<T> {
    /** Sent once the socket is open. */
    start?(send: (data: string | Buffer) => void): void;
    /** A JSON event; done(...) ends the session. */
    event(ev: Json, send: (data: string | Buffer) => void, done: (err: Error | null, out?: T) => void): void;
    binary?(data: Buffer): void;
    /** The answer when the socket closes first (or null: an error). */
    onClose(): T | null;
}

async function runSession<T>(url: string, headers: Record<string, string>, opts: DashscopeWsOptions, what: string, s: Session<T>): Promise<T> {
    const socket = await (opts.open ?? openDashscopeSocket)(url, headers);
    return new Promise<T>((resolve, reject) => {
        let done = false;
        const finish = (err: Error | null, out?: T) => {
            if (done) return;
            done = true;
            clearTimeout(timer);
            try {
                socket.close();
            } catch {
                // already closed
            }
            if (err) reject(err);
            else resolve(out as T);
        };
        const send = (data: string | Buffer) => {
            try {
                socket.send(data);
            } catch (e) {
                finish(e instanceof Error ? e : new Error(String(e)));
            }
        };
        const timer = setTimeout(() => finish(fail(`no answer from ${what}`)), opts.timeoutMs ?? TIMEOUT_MS);
        socket.on('open', () => s.start?.(send));
        socket.on('message', (data, isBinary) => {
            const buf = Buffer.isBuffer(data) ? data : Buffer.from(data as unknown as ArrayBuffer);
            if (isBinary) {
                s.binary?.(buf);
                return;
            }
            let ev: Json;
            try {
                ev = JSON.parse(buf.toString('utf8')) as Json;
            } catch {
                return;
            }
            s.event(ev, send, finish);
        });
        socket.on('error', err => finish(handshakeError(err)));
        socket.on('close', () => {
            const out = s.onClose();
            if (out !== null) finish(null, out);
            else finish(fail(`${what} closed without a result`));
        });
    });
}

function chunks(data: Buffer, size: number): Buffer[] {
    const out: Buffer[] = [];
    for (let i = 0; i < data.length; i += size) out.push(data.subarray(i, i + size));
    return out;
}

export interface DashscopeWsAudio {
    format: 'pcm' | 'opus' | 'mp3';
    sampleRate: number;
    data: Buffer;
}

function isWav(req: SttRequest): boolean {
    const isRiff = req.audio.length >= 12 && req.audio.toString('ascii', 0, 4) === 'RIFF';
    return isRiff || req.mimeType.toLowerCase().includes('wav') || req.fileName.toLowerCase().endsWith('.wav');
}

/**
 * The recording as the streaming recognizers take it: a WAV as mono PCM at
 * the model's rate; Ogg/Opus and MP3 as they are (pcmOnly: only a WAV).
 */
export function dashscopeWsAudio(model: string, req: SttRequest, rate: number, pcmOnly = false): DashscopeWsAudio {
    if (isWav(req)) {
        const w = parseWav(req.audio);
        if (w.audioFormat !== 1 || w.bitsPerSample !== 16) throw fail(`${model} takes 16-bit PCM WAV, not format ${w.audioFormat} at ${w.bitsPerSample} bits`);
        return { format: 'pcm', sampleRate: rate, data: pcm16Mono(w.data, w.sampleRate, w.channels, rate) };
    }
    const mime = req.mimeType.toLowerCase();
    const name = req.fileName.toLowerCase();
    if (!pcmOnly) {
        if (mime.includes('ogg') || mime.includes('opus') || /\.(ogg|opus|oga)$/.test(name)) return { format: 'opus', sampleRate: rate, data: req.audio };
        if (mime.includes('mpeg') || mime.includes('mp3') || name.endsWith('.mp3')) return { format: 'mp3', sampleRate: rate, data: req.audio };
    }
    throw fail(`${model} takes ${pcmOnly ? 'WAV' : 'WAV, Ogg/Opus or MP3'} recordings, not ${req.mimeType || req.fileName}; qwen3-asr-flash takes any`);
}

const CJK = /[\u3000-\u9fff\uac00-\ud7af\uff00-\uffef]/;

/** Recognized sentences joined: with a space between Latin words, none beside CJK. */
export function joinSentences(parts: string[]): string {
    let out = '';
    for (const p of parts.map(s => s.trim()).filter(Boolean)) {
        out += out && !CJK.test(out.slice(-1)) && !CJK.test(p[0]) ? ` ${p}` : p;
    }
    return out;
}

const inferenceHeaders = (apiKey: string) => ({ Authorization: `Bearer ${apiKey}` });

function taskFailed(ev: Json): Error {
    const h = ev.header ?? {};
    return fail([h.error_code, h.error_message].filter(Boolean).join(': ') || 'task failed');
}

/** Paraformer / Fun-ASR real-time recognition of a whole recording over the inference socket. */
export async function dashscopeStreamTranscribe(
    httpHost: string,
    apiKey: string,
    model: string,
    req: SttRequest,
    opts: DashscopeWsOptions = {}
): Promise<string> {
    const rate = /8k/.test(model) ? 8000 : 16000;
    const audio = dashscopeWsAudio(model, req, rate);
    const taskId = randomUUID().replace(/-/g, '');
    const header = (action: string) => ({ action, task_id: taskId, streaming: 'duplex' });
    const parameters: Json = { format: audio.format, sample_rate: audio.sampleRate };
    if (req.language) parameters.language_hints = [req.language];
    const sentences = new Map<string, string>();
    let finished = false;
    return runSession<string>(dashscopeInferenceUrl(httpHost), inferenceHeaders(apiKey), opts, model, {
        start(send) {
            send(
                JSON.stringify({
                    header: header('run-task'),
                    payload: { task_group: 'audio', task: 'asr', function: 'recognition', model, parameters, input: {} },
                })
            );
        },
        event(ev, send, done) {
            switch (ev.header?.event) {
                case 'task-started':
                    for (const c of chunks(audio.data, PACKET)) send(c);
                    send(JSON.stringify({ header: header('finish-task'), payload: { input: {} } }));
                    break;
                case 'result-generated': {
                    const s = ev.payload?.output?.sentence;
                    if (!s || s.heartbeat || typeof s.text !== 'string') break;
                    sentences.set(String(s.sentence_id ?? s.begin_time ?? sentences.size), s.text);
                    break;
                }
                case 'task-finished':
                    finished = true;
                    done(null, joinSentences([...sentences.values()]));
                    break;
                case 'task-failed':
                    done(taskFailed(ev));
                    break;
            }
        },
        onClose: () => (finished ? joinSentences([...sentences.values()]) : null),
    });
}

/** Qwen3-ASR-Flash-Realtime: the recording in one manual (no VAD) turn. */
export async function dashscopeRealtimeTranscribe(
    httpHost: string,
    apiKey: string,
    model: string,
    req: SttRequest,
    opts: DashscopeWsOptions = {}
): Promise<string> {
    const audio = dashscopeWsAudio(model, req, 16000, true);
    const transcription: Json = {};
    if (req.language) transcription.language = req.language;
    const texts: string[] = [];
    let finished = false;
    const ev = (type: string, rest: Json = {}) => JSON.stringify({ event_id: `event_${randomUUID().replace(/-/g, '')}`, type, ...rest });
    return runSession<string>(dashscopeRealtimeUrl(httpHost, model), { Authorization: `Bearer ${apiKey}`, 'OpenAI-Beta': 'realtime=v1' }, opts, model, {
        event(e, send, done) {
            switch (e.type) {
                case 'session.created':
                    send(
                        ev('session.update', {
                            session: {
                                modalities: ['text'],
                                input_audio_format: 'pcm',
                                sample_rate: 16000,
                                input_audio_transcription: transcription,
                                turn_detection: null,
                            },
                        })
                    );
                    for (const c of chunks(audio.data, PACKET)) send(ev('input_audio_buffer.append', { audio: c.toString('base64') }));
                    send(ev('input_audio_buffer.commit'));
                    send(ev('session.finish'));
                    break;
                case 'conversation.item.input_audio_transcription.completed':
                    if (typeof e.transcript === 'string') texts.push(e.transcript);
                    break;
                case 'conversation.item.input_audio_transcription.failed':
                case 'error': {
                    const err = e.error ?? {};
                    done(fail([err.code, err.message].filter(Boolean).join(': ') || e.type));
                    break;
                }
                case 'session.finished':
                    finished = true;
                    done(null, joinSentences(texts));
                    break;
            }
        },
        onClose: () => (finished || texts.length ? joinSentences(texts) : null),
    });
}

/** CosyVoice over the inference socket: 24 kHz PCM, as a WAV. */
export async function cosyvoiceSynthesize(
    httpHost: string,
    apiKey: string,
    model: string,
    voice: string,
    text: string,
    opts: DashscopeWsOptions = {}
): Promise<Buffer> {
    const taskId = randomUUID().replace(/-/g, '');
    const header = (action: string) => ({ action, task_id: taskId, streaming: 'duplex' });
    const pcm: Buffer[] = [];
    let finished = false;
    const wav = () => pcm16ToWav(Buffer.concat(pcm), DASHSCOPE_WS_TTS_RATE);
    return runSession<Buffer>(dashscopeInferenceUrl(httpHost), inferenceHeaders(apiKey), opts, model, {
        start(send) {
            send(
                JSON.stringify({
                    header: header('run-task'),
                    payload: {
                        task_group: 'audio',
                        task: 'tts',
                        function: 'SpeechSynthesizer',
                        model,
                        parameters: { text_type: 'PlainText', voice, format: 'pcm', sample_rate: DASHSCOPE_WS_TTS_RATE, volume: 50, rate: 1, pitch: 1 },
                        input: {},
                    },
                })
            );
        },
        event(ev, send, done) {
            switch (ev.header?.event) {
                case 'task-started':
                    send(JSON.stringify({ header: header('continue-task'), payload: { input: { text } } }));
                    send(JSON.stringify({ header: header('finish-task'), payload: { input: {} } }));
                    break;
                case 'task-finished':
                    finished = true;
                    if (pcm.length === 0) done(fail(`${model} answered no audio`));
                    else done(null, wav());
                    break;
                case 'task-failed':
                    done(taskFailed(ev));
                    break;
            }
        },
        binary: b => pcm.push(b),
        onClose: () => (finished && pcm.length ? wav() : null),
    });
}

/** Qwen-TTS-Realtime in commit mode: 24 kHz PCM deltas, as a WAV. */
export async function dashscopeRealtimeSynthesize(
    httpHost: string,
    apiKey: string,
    model: string,
    voice: string,
    text: string,
    opts: DashscopeWsOptions = {},
    /** A style instruction (Qwen3-TTS-Instruct realtime only). */
    instructions?: string
): Promise<Buffer> {
    const pcm: Buffer[] = [];
    const wav = () => pcm16ToWav(Buffer.concat(pcm), DASHSCOPE_WS_TTS_RATE);
    const session: Json = { mode: 'commit', voice, response_format: 'pcm', sample_rate: DASHSCOPE_WS_TTS_RATE };
    if (instructions) session.instructions = instructions;
    const ev = (type: string, rest: Json = {}) => JSON.stringify({ event_id: `event_${randomUUID().replace(/-/g, '')}`, type, ...rest });
    return runSession<Buffer>(dashscopeRealtimeUrl(httpHost, model), { Authorization: `Bearer ${apiKey}` }, opts, model, {
        event(e, send, done) {
            switch (e.type) {
                case 'session.created':
                    send(ev('session.update', { session }));
                    send(ev('input_text_buffer.append', { text }));
                    send(ev('input_text_buffer.commit'));
                    break;
                case 'response.audio.delta':
                    if (typeof e.delta === 'string') pcm.push(Buffer.from(e.delta, 'base64'));
                    break;
                case 'response.done':
                    send(ev('session.finish'));
                    break;
                case 'session.finished':
                    if (pcm.length === 0) done(fail(`${model} answered no audio`));
                    else done(null, wav());
                    break;
                case 'error': {
                    const err = e.error ?? {};
                    done(fail([err.code, err.message].filter(Boolean).join(': ') || 'error'));
                    break;
                }
            }
        },
        onClose: () => (pcm.length ? wav() : null),
    });
}
