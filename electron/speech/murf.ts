/**
 * Murf: text-to-speech over its streaming endpoint, authorized with
 * `api-key`. Read aloud only; Murf has no speech-to-text.
 *
 * https://murf.ai/api/docs/api-reference/text-to-speech/stream
 *   POST https://api.murf.ai/v1/speech/stream
 *        {text (≤ 3000 characters), voiceId, model, format, sampleRate, channelType}
 *   → the audio itself, chunked (a streamed WAV's sizes are placeholders,
 *     which normalizeWav fixes).
 *
 * https://murf.ai/api/docs/api-reference/text-to-speech/generate
 *   POST https://api.murf.ai/v1/speech/generate
 *        {text, voiceId, locale, modelVersion: "GEN3", format, sampleRate, channelType}
 *   → JSON {audioFile: a URL to fetch, or encodedAudio: base64}.
 *
 * The voice is "en-US-natalie" or the bare "Natalie" (GET /v1/speech/voices
 * lists them); the model is Falcon (falcon-2.1, its older names map to it),
 * or GEN3, which goes to the generate endpoint. locale says which language the
 * voice speaks: zh-CN for a part in Chinese (Falcon 2.1 reads Chinese only when
 * asked to), else the voice's own (en-US-natalie → en-US), else en-US; Murf's
 * own examples pass a bare voice with a locale (Discord: 慕慕珍珍).
 */

import { normalizeWav } from './wav';
import { SpeechProviderError, type FetchFn } from './types';

/**
 * api.murf.ai (US East), not global.api.murf.ai: global sends a request to the
 * nearest region whether the key has any quota there or not, and a
 * pay-as-you-go key has none outside US East and India, so from China or
 * Tokyo every piece came back 429 "Concurrency limit reached in region
 * 'us-west-2'" with a limit of 0 (Discord: 慕慕珍珍).
 */
export const MURF_TTS_URL = 'https://api.murf.ai/v1/speech/stream';
export const MURF_GENERATE_URL = 'https://api.murf.ai/v1/speech/generate';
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

/** Whether the model set is Gen3 ("GEN3", "gen3", "Gen 3"), which only the generate endpoint serves. */
export function murfIsGen3(model: string | undefined): boolean {
    return /^gen[\s_-]*3$/i.test((model ?? '').trim());
}

/** The locale a part is read in: Chinese text as zh-CN, else the voice's own, else en-US. */
export function murfLocale(voice: string, text: string): string {
    if (/\p{Script=Han}/u.test(text)) return 'zh-CN';
    const m = /^([a-z]{2})-([a-z]{2})-/i.exec(voice.trim());
    return m ? `${m[1].toLowerCase()}-${m[2].toUpperCase()}` : 'en-US';
}

export async function murfSynthesize(cfg: MurfConfig, text: string, fetchFn: FetchFn): Promise<Buffer> {
    const voiceId = cfg.ttsVoice?.trim() || MURF_TTS_VOICE;
    const locale = murfLocale(voiceId, text);
    const audio = { format: 'WAV', sampleRate: 24000, channelType: 'MONO' };
    if (murfIsGen3(cfg.ttsModel)) return murfGenerate(cfg.apiKey, { text, voiceId, locale, modelVersion: 'GEN3', ...audio }, fetchFn);
    const res = await fetchFn(MURF_TTS_URL, {
        method: 'POST',
        headers: { 'api-key': cfg.apiKey, 'Content-Type': 'application/json' },
        body: JSON.stringify({ text, voiceId, model: cfg.ttsModel?.trim() || MURF_TTS_MODEL, locale, ...audio }),
    });
    if (!res.ok) throw await murfError(res);
    return normalizeWav(Buffer.from(await res.arrayBuffer()));
}

/** Gen3: the generate endpoint answers with a link to the audio (or the audio in base64). */
async function murfGenerate(apiKey: string, body: Record<string, unknown>, fetchFn: FetchFn): Promise<Buffer> {
    const res = await fetchFn(MURF_GENERATE_URL, {
        method: 'POST',
        headers: { 'api-key': apiKey, 'Content-Type': 'application/json', Accept: 'application/json' },
        body: JSON.stringify(body),
    });
    if (!res.ok) throw await murfError(res);
    const j = (await res.json().catch(() => null)) as { audioFile?: unknown; encodedAudio?: unknown } | null;
    if (j && typeof j.encodedAudio === 'string' && j.encodedAudio !== '') return normalizeWav(Buffer.from(j.encodedAudio, 'base64'));
    if (!j || typeof j.audioFile !== 'string' || j.audioFile === '') throw new SpeechProviderError('Murf', 502, 'no audio in the reply');
    const audio = await fetchFn(j.audioFile, { method: 'GET' });
    if (!audio.ok) throw await murfError(audio);
    return normalizeWav(Buffer.from(await audio.arrayBuffer()));
}
