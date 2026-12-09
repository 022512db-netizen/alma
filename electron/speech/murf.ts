/**
 * Murf: text-to-speech over its streaming endpoint, authorized with
 * `api-key`. Read aloud only; Murf has no speech-to-text.
 *
 * https://murf.ai/api/docs/api-reference/text-to-speech/stream
 *   POST https://global.api.murf.ai/v1/speech/stream
 *        {text (≤ 3000 characters), voiceId, model, format, sampleRate, channelType}
 *   → the audio itself, chunked (a streamed WAV's sizes are placeholders,
 *     which normalizeWav fixes).
 *
 * The voice is "en-US-natalie" or the bare "natalie" (GET /v1/speech/voices
 * lists them); the model is Falcon (falcon-2.1, its older names map to it).
 */

import { normalizeWav } from './wav';
import { SpeechProviderError, type FetchFn } from './types';

export const MURF_TTS_URL = 'https://global.api.murf.ai/v1/speech/stream';
export const MURF_TTS_MODEL = 'falcon-2.1';
export const MURF_TTS_VOICE = 'en-US-natalie';
export const MURF_TTS_MAX_CHARS = 3000;

export interface MurfConfig {
    apiKey: string;
    ttsModel?: string;
    ttsVoice?: string;
}

/** A failed response with Murf's own words ({errorMessage} / {message} / {error}, or text). */
async function murfError(res: Response): Promise<SpeechProviderError> {
    let body = '';
    try {
        body = (await res.text()).trim();
    } catch {
        // no body
    }
    let detail = body;
    try {
        const j = JSON.parse(body) as Record<string, unknown>;
        const msg = [j.errorMessage, j.message, j.error, j.detail].find(v => typeof v === 'string' && v.trim() !== '');
        if (typeof msg === 'string') detail = msg.trim();
    } catch {
        // plain text
    }
    if (detail.length > 300) detail = detail.slice(0, 300) + '…';
    return new SpeechProviderError('Murf', res.status, `HTTP ${res.status}${detail ? ` ${detail}` : ''}`);
}

export async function murfSynthesize(cfg: MurfConfig, text: string, fetchFn: FetchFn): Promise<Buffer> {
    const res = await fetchFn(MURF_TTS_URL, {
        method: 'POST',
        headers: { 'api-key': cfg.apiKey, 'Content-Type': 'application/json' },
        body: JSON.stringify({
            text,
            voiceId: cfg.ttsVoice || MURF_TTS_VOICE,
            model: cfg.ttsModel || MURF_TTS_MODEL,
            format: 'WAV',
            sampleRate: 24000,
            channelType: 'MONO',
        }),
    });
    if (!res.ok) throw await murfError(res);
    return normalizeWav(Buffer.from(await res.arrayBuffer()));
}
