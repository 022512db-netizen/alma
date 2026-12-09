/**
 * Doubao speech on Volcengine (openspeech.bytedance.com):
 *
 *   - Recognition: the big-model flash API, one synchronous request
 *     POST /api/v3/auc/bigmodel/recognize/flash, resource volc.bigasr.auc_turbo;
 *     success is the X-Api-Status-Code response header 20000000.
 *     https://www.volcengine.com/docs/6561/1631584
 *   - Synthesis: the V3 HTTP unidirectional API
 *     POST /api/v3/tts/unidirectional, which answers with one JSON object per
 *     audio chunk ({code, message, data: base64}) and a last one with code
 *     20000000. PCM is asked for (a WAV header would repeat per chunk) and
 *     wrapped here. https://www.volcengine.com/docs/6561/1598757
 *
 *     When the key has no flash API (a new Volcengine account cannot open it
 *     any more), the streaming recognizer in doubao-stream.ts takes the
 *     recording instead, and is used first from then on (Discord: Kong).
 *
 * Credentials: the console's App ID + Access Token (X-Api-App-Key /
 * X-Api-App-Id with X-Api-Access-Key), or the new console's single API key
 * (X-Api-Key) when no App ID is set.
 */

import { randomUUID } from 'crypto';
import { DoubaoStreamRefused, doubaoStreamTranscribe, type DoubaoSocketOpener } from './doubao-stream';
import { pcm16ToWav } from './wav';
import { SpeechProviderError, type FetchFn, type SttRequest, type SttResult } from './types';

export const DOUBAO_HOST = 'https://openspeech.bytedance.com';
export const DOUBAO_ASR_URL = `${DOUBAO_HOST}/api/v3/auc/bigmodel/recognize/flash`;
export const DOUBAO_TTS_URL = `${DOUBAO_HOST}/api/v3/tts/unidirectional`;
export const DOUBAO_ASR_RESOURCE = 'volc.bigasr.auc_turbo';
export const DOUBAO_TTS_VOICE = 'zh_female_vv_uranus_bigtts';
export const DOUBAO_TTS_RATE = 24000;
export const DOUBAO_OK = 20000000;
/** Recognition of audio with no speech in it. */
export const DOUBAO_SILENT = 20000003;
/** Kept well under the API's 1024 UTF-8 bytes a request. */
export const DOUBAO_TTS_MAX_CHARS = 300;

export interface DoubaoConfig {
    /** The console's App ID; empty for a new-console API key. */
    appId?: string;
    /** The Access Token, or the new console's API key. */
    apiKey: string;
    ttsVoice?: string;
    /** seed-tts-2.0, seed-tts-1.0, seed-icl-…; inferred from the voice when empty. */
    ttsResource?: string;
}

function authHeaders(cfg: DoubaoConfig, appHeader: 'X-Api-App-Key' | 'X-Api-App-Id'): Record<string, string> {
    if (cfg.appId) return { [appHeader]: cfg.appId, 'X-Api-Access-Key': cfg.apiKey };
    return { 'X-Api-Key': cfg.apiKey };
}

/** The TTS resource a voice belongs to: 2.0 voices end in uranus_bigtts, cloned ones start with S_. */
export function doubaoTtsResource(cfg: DoubaoConfig): string {
    if (cfg.ttsResource) return cfg.ttsResource;
    const voice = cfg.ttsVoice || DOUBAO_TTS_VOICE;
    if (voice.startsWith('S_')) return 'seed-icl-1.0';
    if (voice.includes('_uranus_')) return 'seed-tts-2.0';
    return 'seed-tts-1.0';
}

/** The streaming resource a key was last taken with, by key: such a key goes straight to streaming. */
const streamResourceByKey = new Map<string, string>();
const keyOf = (cfg: DoubaoConfig) => `${cfg.appId ?? ''}\n${cfg.apiKey}`;

/** For the tests: forget which keys stream. */
export function forgetDoubaoStreamKeys(): void {
    streamResourceByKey.clear();
}

export interface DoubaoStreamOptions {
    open?: DoubaoSocketOpener;
    timeoutMs?: number;
}

export async function doubaoTranscribe(cfg: DoubaoConfig, req: SttRequest, fetchFn: FetchFn, stream: DoubaoStreamOptions = {}): Promise<SttResult> {
    const language = req.language ?? null;
    const known = streamResourceByKey.get(keyOf(cfg));
    if (known) {
        try {
            return { text: (await doubaoStreamTranscribe(cfg, req, { ...stream, resources: [known] })).text, language };
        } catch (e) {
            if (!(e instanceof DoubaoStreamRefused)) throw e;
            streamResourceByKey.delete(keyOf(cfg));
        }
    }
    const res = await fetchFn(DOUBAO_ASR_URL, {
        method: 'POST',
        headers: {
            ...authHeaders(cfg, 'X-Api-App-Key'),
            'X-Api-Resource-Id': DOUBAO_ASR_RESOURCE,
            'X-Api-Request-Id': randomUUID(),
            'X-Api-Sequence': '-1',
            'Content-Type': 'application/json',
        },
        body: JSON.stringify({
            user: { uid: 'alma' },
            audio: { data: req.audio.toString('base64') },
            request: { model_name: 'bigmodel' },
        }),
    });
    const status = Number(res.headers.get('X-Api-Status-Code') ?? NaN);
    if (status === DOUBAO_SILENT) return { text: '', language };
    if (!res.ok || status !== DOUBAO_OK) {
        const message = res.headers.get('X-Api-Message') || (await res.text().catch(() => '')).slice(0, 300);
        const flash = `HTTP ${res.status} ${Number.isNaN(status) ? '' : status} ${message}`.replace(/\s+/g, ' ').trim();
        if (res.status !== 401 && res.status !== 403) throw new SpeechProviderError('Doubao', res.status, flash);
        // No flash API for this key: the streaming recognizer, which a new
        // account can open.
        try {
            const out = await doubaoStreamTranscribe(cfg, req, stream);
            streamResourceByKey.set(keyOf(cfg), out.resource);
            return { text: out.text, language };
        } catch (e) {
            const streaming = e instanceof SpeechProviderError ? e.message.replace(/^Doubao: /, '') : e instanceof Error ? e.message : String(e);
            throw new SpeechProviderError('Doubao', res.status, `${flash}; streaming: ${streaming}`);
        }
    }
    const json = (await res.json()) as { result?: { text?: string } };
    return { text: (json.result?.text ?? '').trim(), language };
}

/** The JSON objects of a chunked answer, which arrive back to back (or a line each). */
export function splitJsonObjects(body: string): unknown[] {
    const out: unknown[] = [];
    let depth = 0;
    let start = -1;
    let inString = false;
    let escaped = false;
    for (let i = 0; i < body.length; i++) {
        const ch = body[i];
        if (inString) {
            if (escaped) escaped = false;
            else if (ch === '\\') escaped = true;
            else if (ch === '"') inString = false;
            continue;
        }
        if (ch === '"') inString = true;
        else if (ch === '{') {
            if (depth === 0) start = i;
            depth++;
        } else if (ch === '}' && depth > 0) {
            depth--;
            if (depth === 0 && start >= 0) {
                out.push(JSON.parse(body.slice(start, i + 1)));
                start = -1;
            }
        }
    }
    return out;
}

export async function doubaoSynthesize(cfg: DoubaoConfig, text: string, fetchFn: FetchFn): Promise<Buffer> {
    const res = await fetchFn(DOUBAO_TTS_URL, {
        method: 'POST',
        headers: {
            ...authHeaders(cfg, 'X-Api-App-Id'),
            'X-Api-Resource-Id': doubaoTtsResource(cfg),
            'X-Api-Request-Id': randomUUID(),
            'Content-Type': 'application/json',
        },
        body: JSON.stringify({
            user: { uid: 'alma' },
            req_params: {
                text,
                speaker: cfg.ttsVoice || DOUBAO_TTS_VOICE,
                audio_params: { format: 'pcm', sample_rate: DOUBAO_TTS_RATE },
            },
        }),
    });
    const body = await res.text();
    if (!res.ok) {
        throw new SpeechProviderError('Doubao', res.status, `HTTP ${res.status} ${(res.headers.get('X-Api-Message') || body).slice(0, 300)}`.trim());
    }
    const chunks: Buffer[] = [];
    for (const raw of splitJsonObjects(body)) {
        const o = raw as { code?: number; message?: string; data?: string | null };
        if (typeof o.data === 'string' && o.data !== '') chunks.push(Buffer.from(o.data, 'base64'));
        if (o.code !== undefined && o.code !== 0 && o.code !== DOUBAO_OK) {
            throw new SpeechProviderError('Doubao', res.status, `${o.code} ${o.message ?? ''}`.trim());
        }
    }
    const pcm = Buffer.concat(chunks);
    if (pcm.length === 0) throw new SpeechProviderError('Doubao', res.status, 'no audio in the response');
    return pcm16ToWav(pcm, DOUBAO_TTS_RATE);
}
