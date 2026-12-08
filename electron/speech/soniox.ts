/**
 * Soniox: async file transcription and REST text-to-speech, both with
 * `Authorization: Bearer <key>`.
 *
 * Speech-to-text (https://soniox.com/docs/stt/api-reference):
 *   POST /v1/files (multipart `file`) → {id}
 *   POST /v1/transcriptions {model, file_id, language_hints?} → {id, status}
 *   GET  /v1/transcriptions/{id} until status is completed (or error)
 *   GET  /v1/transcriptions/{id}/transcript → {text, tokens}
 *   then DELETE the transcription and the file, so nothing stays stored.
 *
 * Text-to-speech (https://soniox.com/docs/tts/api-reference):
 *   POST https://tts-rt.soniox.com/tts {model, language, voice, audio_format, text}
 *   → the audio itself; a failure is JSON {error_code, error_type, error_message}.
 */

import { normalizeWav } from './wav';
import { SpeechProviderError, primaryLanguage, responseError, type FetchFn, type SttRequest, type SttResult } from './types';

export const SONIOX_API = 'https://api.soniox.com';
export const SONIOX_TTS_URL = 'https://tts-rt.soniox.com/tts';
export const SONIOX_STT_MODEL = 'stt-async-v6';
export const SONIOX_TTS_MODEL = 'tts-rt-v2';
export const SONIOX_TTS_VOICE = 'Adrian';
export const SONIOX_TTS_MAX_CHARS = 5000;

export interface SonioxConfig {
    apiKey: string;
    sttModel?: string;
    ttsModel?: string;
    ttsVoice?: string;
}

export interface SonioxOptions {
    /** Gap between status polls. */
    pollMs?: number;
    /** How long a transcription may take before it is given up. */
    timeoutMs?: number;
    sleep?: (ms: number) => Promise<void>;
}

const defaultSleep = (ms: number) => new Promise<void>(r => setTimeout(r, ms));

interface Transcription {
    id?: string;
    status?: 'queued' | 'processing' | 'completed' | 'error';
    error_type?: string | null;
    error_message?: string | null;
}

interface Transcript {
    text?: string;
    tokens?: Array<{ text?: string; language?: string | null }>;
}

export async function sonioxTranscribe(cfg: SonioxConfig, req: SttRequest, fetchFn: FetchFn, opts: SonioxOptions = {}): Promise<SttResult> {
    const auth = { Authorization: `Bearer ${cfg.apiKey}` };
    const json = { ...auth, 'Content-Type': 'application/json' };
    const sleep = opts.sleep ?? defaultSleep;
    const pollMs = opts.pollMs ?? 500;
    const deadline = Date.now() + (opts.timeoutMs ?? 120_000);
    let fileId: string | null = null;
    let transcriptionId: string | null = null;
    try {
        const form = new FormData();
        form.append('file', new Blob([new Uint8Array(req.audio)], { type: req.mimeType }), req.fileName);
        const up = await fetchFn(`${SONIOX_API}/v1/files`, { method: 'POST', headers: auth, body: form });
        if (!up.ok) throw await responseError('Soniox', up);
        fileId = ((await up.json()) as { id?: string }).id ?? null;
        if (!fileId) throw new SpeechProviderError('Soniox', up.status, 'upload returned no file id');

        const body: Record<string, unknown> = { model: cfg.sttModel || SONIOX_STT_MODEL, file_id: fileId };
        if (req.language) body.language_hints = [req.language];
        const created = await fetchFn(`${SONIOX_API}/v1/transcriptions`, { method: 'POST', headers: json, body: JSON.stringify(body) });
        if (!created.ok) throw await responseError('Soniox', created);
        let t = (await created.json()) as Transcription;
        transcriptionId = t.id ?? null;
        if (!transcriptionId) throw new SpeechProviderError('Soniox', created.status, 'no transcription id');

        while (t.status !== 'completed') {
            if (t.status === 'error') {
                throw new SpeechProviderError('Soniox', 200, `${t.error_type ?? 'error'}: ${t.error_message ?? 'transcription failed'}`);
            }
            if (Date.now() > deadline) throw new SpeechProviderError('Soniox', 0, 'transcription timed out');
            await sleep(pollMs);
            const s = await fetchFn(`${SONIOX_API}/v1/transcriptions/${transcriptionId}`, { method: 'GET', headers: auth });
            if (!s.ok) throw await responseError('Soniox', s);
            t = (await s.json()) as Transcription;
        }

        const tr = await fetchFn(`${SONIOX_API}/v1/transcriptions/${transcriptionId}/transcript`, { method: 'GET', headers: auth });
        if (!tr.ok) throw await responseError('Soniox', tr);
        const out = (await tr.json()) as Transcript;
        return { text: (out.text ?? '').trim(), language: dominantTokenLanguage(out.tokens) ?? req.language ?? null };
    } finally {
        // Soniox keeps files and transcriptions until deleted.
        if (transcriptionId) await fetchFn(`${SONIOX_API}/v1/transcriptions/${transcriptionId}`, { method: 'DELETE', headers: auth }).catch(() => undefined);
        if (fileId) await fetchFn(`${SONIOX_API}/v1/files/${fileId}`, { method: 'DELETE', headers: auth }).catch(() => undefined);
    }
}

/** The language most tokens are in, when the tokens carry one. */
function dominantTokenLanguage(tokens: Transcript['tokens']): string | null {
    const counts = new Map<string, number>();
    for (const tok of tokens ?? []) {
        const lang = primaryLanguage(tok.language);
        if (lang) counts.set(lang, (counts.get(lang) ?? 0) + 1);
    }
    let best: string | null = null;
    let n = 0;
    for (const [lang, c] of counts) {
        if (c > n) {
            best = lang;
            n = c;
        }
    }
    return best;
}

/** language is required by Soniox: the text's own (zh / en …). */
export async function sonioxSynthesize(cfg: SonioxConfig, text: string, language: string, fetchFn: FetchFn): Promise<Buffer> {
    const res = await fetchFn(SONIOX_TTS_URL, {
        method: 'POST',
        headers: { Authorization: `Bearer ${cfg.apiKey}`, 'Content-Type': 'application/json' },
        body: JSON.stringify({
            model: cfg.ttsModel || SONIOX_TTS_MODEL,
            language,
            voice: cfg.ttsVoice || SONIOX_TTS_VOICE,
            audio_format: 'wav',
            text,
        }),
    });
    if (!res.ok) {
        const body = await res.text().catch(() => '');
        let msg = `HTTP ${res.status}`;
        try {
            const j = JSON.parse(body) as { error_type?: string; error_message?: string };
            if (j.error_message) msg += ` ${j.error_type ?? 'error'}: ${j.error_message}`;
        } catch {
            if (body.trim()) msg += ` ${body.trim().slice(0, 300)}`;
        }
        throw new SpeechProviderError('Soniox', res.status, msg);
    }
    return normalizeWav(Buffer.from(await res.arrayBuffer()));
}
