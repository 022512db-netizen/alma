/**
 * Deepgram: pre-recorded speech-to-text (POST /v1/listen) and Aura
 * text-to-speech (POST /v1/speak), both authorized with `Token <key>`.
 * https://developers.deepgram.com/reference/speech-to-text/listen-pre-recorded
 * https://developers.deepgram.com/reference/text-to-speech/speak-request
 */

import { normalizeWav } from './wav';
import { primaryLanguage, responseError, type FetchFn, type SttRequest, type SttResult } from './types';

export const DEEPGRAM_API = 'https://api.deepgram.com';
export const DEEPGRAM_STT_MODEL = 'nova-3';
/** Aura's model is the voice: aura-2-<voice>-<lang>. */
export const DEEPGRAM_TTS_VOICE = 'aura-2-thalia-en';
/** /v1/speak takes at most 2000 characters. */
export const DEEPGRAM_TTS_MAX_CHARS = 2000;

export interface DeepgramConfig {
    apiKey: string;
    sttModel?: string;
    ttsVoice?: string;
}

interface ListenResponse {
    results?: {
        channels?: Array<{
            detected_language?: string;
            alternatives?: Array<{ transcript?: string }>;
        }>;
    };
}

export async function deepgramTranscribe(cfg: DeepgramConfig, req: SttRequest, fetchFn: FetchFn): Promise<SttResult> {
    const q = new URLSearchParams({ model: cfg.sttModel || DEEPGRAM_STT_MODEL, smart_format: 'true' });
    if (req.language) q.set('language', req.language);
    else q.set('detect_language', 'true');
    const res = await fetchFn(`${DEEPGRAM_API}/v1/listen?${q}`, {
        method: 'POST',
        headers: { Authorization: `Token ${cfg.apiKey}`, 'Content-Type': req.mimeType },
        body: new Uint8Array(req.audio),
    });
    if (!res.ok) throw await responseError('Deepgram', res);
    const json = (await res.json()) as ListenResponse;
    const channel = json.results?.channels?.[0];
    return {
        text: (channel?.alternatives?.[0]?.transcript ?? '').trim(),
        language: primaryLanguage(channel?.detected_language) ?? req.language ?? null,
    };
}

export async function deepgramSynthesize(cfg: DeepgramConfig, text: string, fetchFn: FetchFn): Promise<Buffer> {
    const q = new URLSearchParams({
        model: cfg.ttsVoice || DEEPGRAM_TTS_VOICE,
        encoding: 'linear16',
        container: 'wav',
        sample_rate: '24000',
    });
    const res = await fetchFn(`${DEEPGRAM_API}/v1/speak?${q}`, {
        method: 'POST',
        headers: { Authorization: `Token ${cfg.apiKey}`, 'Content-Type': 'application/json' },
        body: JSON.stringify({ text }),
    });
    if (!res.ok) throw await responseError('Deepgram', res);
    return normalizeWav(Buffer.from(await res.arrayBuffer()));
}
