/**
 * AssemblyAI: pre-recorded speech-to-text, authorized with the bare key in
 * `authorization` (no Bearer). Speech input only; AssemblyAI has no
 * text-to-speech.
 *
 * https://www.assemblyai.com/docs/api-reference/files/upload
 * https://www.assemblyai.com/docs/api-reference/transcripts/submit
 * https://www.assemblyai.com/docs/pre-recorded-audio/select-the-speech-model
 *   POST /v2/upload (the raw bytes, application/octet-stream) → {upload_url}
 *   POST /v2/transcript {audio_url, speech_models, language_code | language_detection}
 *        → {id, status}
 *   GET  /v2/transcript/{id} until status is completed (or error) → {text, language_code}
 *   then DELETE /v2/transcript/{id}, which also deletes the upload.
 *
 * EU data residency is its own host (api.eu.assemblyai.com), for the upload
 * as well as the transcript: speechProviders.assemblyai.region = 'eu'.
 */

import { SpeechProviderError, primaryLanguage, type FetchFn, type SttRequest, type SttResult } from './types';

export const ASSEMBLYAI_API = 'https://api.assemblyai.com';
export const ASSEMBLYAI_EU_API = 'https://api.eu.assemblyai.com';
/**
 * The default model list: AssemblyAI-STT-3.7, with Universal-2 for a
 * detected language 3.7 does not cover (without it in the list, detection
 * never falls back).
 */
export const ASSEMBLYAI_STT_MODELS = ['assemblyai-stt-3-7', 'universal-2'];

export interface AssemblyaiConfig {
    apiKey: string;
    region?: string;
    /** One model, or several separated by commas (a fallback list). */
    sttModel?: string;
}

export interface AssemblyaiOptions {
    pollMs?: number;
    timeoutMs?: number;
    sleep?: (ms: number) => Promise<void>;
}

const defaultSleep = (ms: number) => new Promise<void>(r => setTimeout(r, ms));

export function assemblyaiBase(region: string | undefined): string {
    return region?.trim().toLowerCase() === 'eu' ? ASSEMBLYAI_EU_API : ASSEMBLYAI_API;
}

interface Transcript {
    id?: string;
    status?: 'queued' | 'processing' | 'completed' | 'error';
    text?: string | null;
    language_code?: string | null;
    error?: string | null;
}

/** A failed response with AssemblyAI's own words: {error} JSON, or plain text (a 422 upload). */
async function assemblyaiError(res: Response): Promise<SpeechProviderError> {
    let body = '';
    try {
        body = (await res.text()).trim();
    } catch {
        // no body
    }
    let detail = body;
    try {
        const j = JSON.parse(body) as { error?: unknown; message?: unknown };
        const msg = typeof j.error === 'string' ? j.error : typeof j.message === 'string' ? j.message : '';
        if (msg.trim()) detail = msg.trim();
    } catch {
        // plain text
    }
    if (detail.length > 300) detail = detail.slice(0, 300) + '…';
    return new SpeechProviderError('AssemblyAI', res.status, `HTTP ${res.status}${detail ? ` ${detail}` : ''}`);
}

export async function assemblyaiTranscribe(cfg: AssemblyaiConfig, req: SttRequest, fetchFn: FetchFn, opts: AssemblyaiOptions = {}): Promise<SttResult> {
    const base = assemblyaiBase(cfg.region);
    const auth = { authorization: cfg.apiKey };
    const sleep = opts.sleep ?? defaultSleep;
    const pollMs = opts.pollMs ?? 500;
    const deadline = Date.now() + (opts.timeoutMs ?? 120_000);
    let id: string | null = null;
    try {
        const up = await fetchFn(`${base}/v2/upload`, {
            method: 'POST',
            headers: { ...auth, 'Content-Type': 'application/octet-stream' },
            body: new Uint8Array(req.audio),
        });
        if (!up.ok) throw await assemblyaiError(up);
        const audioUrl = ((await up.json()) as { upload_url?: string }).upload_url;
        if (!audioUrl) throw new SpeechProviderError('AssemblyAI', up.status, 'upload returned no url');

        const models = (cfg.sttModel ?? '')
            .split(',')
            .map(m => m.trim())
            .filter(Boolean);
        const body: Record<string, unknown> = { audio_url: audioUrl, speech_models: models.length ? models : ASSEMBLYAI_STT_MODELS };
        if (req.language) body.language_code = req.language;
        else body.language_detection = true;
        const created = await fetchFn(`${base}/v2/transcript`, {
            method: 'POST',
            headers: { ...auth, 'Content-Type': 'application/json' },
            body: JSON.stringify(body),
        });
        if (!created.ok) throw await assemblyaiError(created);
        let t = (await created.json()) as Transcript;
        id = t.id ?? null;
        if (!id) throw new SpeechProviderError('AssemblyAI', created.status, 'no transcript id');

        while (t.status !== 'completed') {
            if (t.status === 'error') throw new SpeechProviderError('AssemblyAI', 200, t.error || 'transcription failed');
            if (Date.now() > deadline) throw new SpeechProviderError('AssemblyAI', 0, 'transcription timed out');
            await sleep(pollMs);
            const s = await fetchFn(`${base}/v2/transcript/${id}`, { method: 'GET', headers: auth });
            if (!s.ok) throw await assemblyaiError(s);
            t = (await s.json()) as Transcript;
        }
        return { text: (t.text ?? '').trim(), language: primaryLanguage(t.language_code) ?? req.language ?? null };
    } finally {
        // AssemblyAI keeps the transcript and the upload until the transcript is deleted.
        if (id) await fetchFn(`${base}/v2/transcript/${id}`, { method: 'DELETE', headers: auth }).catch(() => undefined);
    }
}
