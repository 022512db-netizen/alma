/**
 * OpenAI Compatible: speech input through any service that answers OpenAI's
 * POST /audio/transcriptions (a self-hosted faster-whisper / whisper.cpp
 * server, a cloud gateway…). Speech input only. (X: @Oxidane1)
 *
 *   POST <baseUrl>/audio/transcriptions, multipart `file` + `model`
 *        (+ `language` when it is known) → {text} (or plain text, for a
 *        server set to response_format=text)
 *
 * The base URL is the API root, e.g. http://localhost:8000/v1; one that
 * already ends in /audio/transcriptions is taken as the endpoint. The key is
 * optional: without one no Authorization header is sent.
 * https://platform.openai.com/docs/api-reference/audio/createTranscription
 */

import { SpeechProviderError, primaryLanguage, type FetchFn, type SttRequest, type SttResult } from './types';

export const OPENAI_COMPATIBLE_NAME = 'OpenAI Compatible';
/** The model asked for when none is set: OpenAI's, and what most self-hosted servers accept. */
export const OPENAI_COMPATIBLE_STT_MODEL = 'whisper-1';

export interface OpenAICompatibleConfig {
    apiKey?: string;
    baseUrl?: string;
    sttModel?: string;
}

/** The transcription endpoint of a base URL, or null when it is not an http(s) URL. */
export function openaiCompatibleEndpoint(baseUrl: string | undefined): string | null {
    let base = (baseUrl ?? '').trim();
    if (!/^https?:\/\/[^/]/i.test(base)) return null;
    base = base.replace(/\/+$/, '');
    if (/\/audio\/transcriptions$/i.test(base)) return base;
    return `${base}/audio/transcriptions`;
}

/** An OpenAI-style error body ({error: {message}} or {error: '…'} or {message}), else the body. */
async function openaiCompatibleError(res: Response): Promise<SpeechProviderError> {
    let body = '';
    try {
        body = (await res.text()).trim();
    } catch {
        // no body
    }
    let detail = body;
    try {
        const j = JSON.parse(body) as { error?: unknown; message?: unknown; detail?: unknown };
        const str = (v: unknown) => (typeof v === 'string' && v.trim() !== '' ? v.trim() : '');
        const err = j?.error;
        const msg =
            str(err) ||
            (err && typeof err === 'object' ? str((err as { message?: unknown }).message) : '') ||
            str(j?.message) ||
            str(j?.detail);
        if (msg) detail = msg;
    } catch {
        // plain text
    }
    if (detail.length > 300) detail = detail.slice(0, 300) + '…';
    return new SpeechProviderError(OPENAI_COMPATIBLE_NAME, res.status, `HTTP ${res.status}${detail ? ` ${detail}` : ''}`);
}

export async function openaiCompatibleTranscribe(cfg: OpenAICompatibleConfig, req: SttRequest, fetchFn: FetchFn): Promise<SttResult> {
    const url = openaiCompatibleEndpoint(cfg.baseUrl);
    if (!url) throw new SpeechProviderError(OPENAI_COMPATIBLE_NAME, 0, 'the Base URL must start with http:// or https://');
    const form = new FormData();
    form.append('file', new Blob([new Uint8Array(req.audio)], { type: req.mimeType }), req.fileName);
    form.append('model', cfg.sttModel || OPENAI_COMPATIBLE_STT_MODEL);
    if (req.language) form.append('language', req.language);
    const headers: Record<string, string> = {};
    if (cfg.apiKey) headers.Authorization = `Bearer ${cfg.apiKey}`;
    const res = await fetchFn(url, { method: 'POST', headers, body: form });
    if (!res.ok) throw await openaiCompatibleError(res);
    const raw = await res.text();
    let text = raw;
    let language: string | null = null;
    try {
        const j = JSON.parse(raw) as unknown;
        if (j && typeof j === 'object' && !Array.isArray(j)) {
            const o = j as { text?: unknown; language?: unknown };
            text = typeof o.text === 'string' ? o.text : '';
            // verbose_json names the language in full ("english"): only a code is one.
            if (typeof o.language === 'string' && /^[a-z]{2,3}([-_][a-z0-9]+)*$/i.test(o.language.trim())) language = primaryLanguage(o.language);
        } else if (typeof j === 'string') {
            text = j;
        }
    } catch {
        // response_format=text: the body is the transcript
    }
    return { text: text.trim(), language: language ?? req.language ?? null };
}
