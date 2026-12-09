/**
 * Gladia: pre-recorded speech-to-text, authorized with `x-gladia-key`.
 * Speech input only; Gladia has no text-to-speech.
 *
 * https://docs.gladia.io/api-reference/v2/upload/audio-file
 * https://docs.gladia.io/api-reference/v2/pre-recorded/init
 * https://docs.gladia.io/api-reference/v2/pre-recorded/get
 *   POST /v2/upload (multipart `audio`) → {audio_url}
 *   POST /v2/pre-recorded {audio_url, model, language_config?} → 201 {id, result_url}
 *   GET  /v2/pre-recorded/{id} until status is done (or error)
 *        → {result: {transcription: {full_transcript, languages}}}
 *   then DELETE /v2/pre-recorded/{id}, which deletes the audio with it.
 *
 * Errors are JSON {statusCode, message, validation_errors?}.
 */

import { SpeechProviderError, primaryLanguage, type FetchFn, type SttRequest, type SttResult } from './types';

export const GLADIA_API = 'https://api.gladia.io';
/** Solaria-1: 100+ languages, detected when none is given. */
export const GLADIA_STT_MODEL = 'solaria-1';

export interface GladiaConfig {
    apiKey: string;
    sttModel?: string;
}

export interface GladiaOptions {
    pollMs?: number;
    timeoutMs?: number;
    sleep?: (ms: number) => Promise<void>;
}

const defaultSleep = (ms: number) => new Promise<void>(r => setTimeout(r, ms));

interface Job {
    id?: string;
    status?: 'queued' | 'processing' | 'done' | 'error';
    error_code?: number | null;
    result?: {
        transcription?: { full_transcript?: string; languages?: string[] };
    } | null;
}

async function gladiaError(res: Response): Promise<SpeechProviderError> {
    let body = '';
    try {
        body = (await res.text()).trim();
    } catch {
        // no body
    }
    let detail = body;
    try {
        const j = JSON.parse(body) as { message?: unknown; validation_errors?: unknown };
        if (typeof j.message === 'string' && j.message.trim()) {
            detail = j.message.trim();
            if (Array.isArray(j.validation_errors) && j.validation_errors.length) detail += ` (${j.validation_errors.map(String).join('; ')})`;
        }
    } catch {
        // plain text
    }
    if (detail.length > 300) detail = detail.slice(0, 300) + '…';
    return new SpeechProviderError('Gladia', res.status, `HTTP ${res.status}${detail ? ` ${detail}` : ''}`);
}

export async function gladiaTranscribe(cfg: GladiaConfig, req: SttRequest, fetchFn: FetchFn, opts: GladiaOptions = {}): Promise<SttResult> {
    const auth = { 'x-gladia-key': cfg.apiKey };
    const sleep = opts.sleep ?? defaultSleep;
    const pollMs = opts.pollMs ?? 500;
    const deadline = Date.now() + (opts.timeoutMs ?? 120_000);
    let id: string | null = null;
    try {
        const form = new FormData();
        form.append('audio', new Blob([new Uint8Array(req.audio)], { type: req.mimeType }), req.fileName);
        const up = await fetchFn(`${GLADIA_API}/v2/upload`, { method: 'POST', headers: auth, body: form });
        if (!up.ok) throw await gladiaError(up);
        const audioUrl = ((await up.json()) as { audio_url?: string }).audio_url;
        if (!audioUrl) throw new SpeechProviderError('Gladia', up.status, 'upload returned no audio_url');

        const body: Record<string, unknown> = { audio_url: audioUrl, model: cfg.sttModel || GLADIA_STT_MODEL };
        if (req.language) body.language_config = { languages: [req.language], code_switching: false };
        const created = await fetchFn(`${GLADIA_API}/v2/pre-recorded`, {
            method: 'POST',
            headers: { ...auth, 'Content-Type': 'application/json' },
            body: JSON.stringify(body),
        });
        if (!created.ok) throw await gladiaError(created);
        id = ((await created.json()) as Job).id ?? null;
        if (!id) throw new SpeechProviderError('Gladia', created.status, 'no job id');

        let job: Job = {};
        for (;;) {
            if (Date.now() > deadline) throw new SpeechProviderError('Gladia', 0, 'transcription timed out');
            await sleep(pollMs);
            const s = await fetchFn(`${GLADIA_API}/v2/pre-recorded/${id}`, { method: 'GET', headers: auth });
            if (!s.ok) throw await gladiaError(s);
            job = (await s.json()) as Job;
            if (job.status === 'done') break;
            if (job.status === 'error') throw new SpeechProviderError('Gladia', job.error_code ?? 200, `transcription failed${job.error_code ? ` (${job.error_code})` : ''}`);
        }
        const tr = job.result?.transcription;
        return { text: (tr?.full_transcript ?? '').trim(), language: primaryLanguage(tr?.languages?.[0]) ?? req.language ?? null };
    } finally {
        // Gladia keeps the job and its audio until deleted.
        if (id) await fetchFn(`${GLADIA_API}/v2/pre-recorded/${id}`, { method: 'DELETE', headers: auth }).catch(() => undefined);
    }
}
