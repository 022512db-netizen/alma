/**
 * Deepgram: pre-recorded speech-to-text (POST /v1/listen) and text-to-speech,
 * both authorized with `Token <key>`.
 *
 * Text-to-speech has two endpoints, picked by the model: Aura voices
 * (aura-*, aura-2-*) on POST /v1/speak, Flux TTS voices (flux-<voice>-<lang>,
 * e.g. flux-chiaying-zh) on POST /v2/speak. Each refuses the other's models:
 * "The /v1/speak endpoint does not serve Flux TTS voices", and /v2/speak
 * "Must be a flux-* model". Both take the same body ({text}) and the same
 * encoding / container / sample_rate query.
 * https://developers.deepgram.com/reference/speech-to-text/listen-pre-recorded
 * https://developers.deepgram.com/reference/text-to-speech/speak-request
 * https://developers.deepgram.com/reference/speak/v-2/audio/generate
 * https://developers.deepgram.com/docs/flux-tts/quickstart
 *
 * Flux speech-to-text models (flux-general-en, flux-general-multi) are served
 * only as a live stream on /v2/listen ("Using /v1/listen will not work with
 * Flux STT"); a finished recording goes to a Nova model instead.
 * https://developers.deepgram.com/docs/flux/quickstart
 */

import { normalizeWav } from './wav';
import { SpeechProviderError, primaryLanguage, type FetchFn, type SttRequest, type SttResult } from './types';

export const DEEPGRAM_API = 'https://api.deepgram.com';
export const DEEPGRAM_STT_MODEL = 'nova-3';
/** Aura's model is the voice: aura-2-<voice>-<lang>. */
export const DEEPGRAM_TTS_VOICE = 'aura-2-thalia-en';
/** /v1/speak takes at most 2000 characters (/v2/speak states no limit; the same cut serves both). */
export const DEEPGRAM_TTS_MAX_CHARS = 2000;

/** A Flux model: TTS on /v2/speak, STT only as a /v2/listen stream. */
export function isDeepgramFlux(model: string): boolean {
    return /^flux-/i.test(model.trim());
}

/** The text-to-speech endpoint of a model: /v2/speak for Flux voices, /v1/speak for Aura. */
export function deepgramSpeakPath(model: string): '/v1/speak' | '/v2/speak' {
    return isDeepgramFlux(model) ? '/v2/speak' : '/v1/speak';
}

/**
 * A failed Deepgram response as an error carrying Deepgram's own words. Its
 * bodies are {err_code, err_msg} (legacy), {category, message, details}, or
 * plain text.
 */
export async function deepgramError(res: Response): Promise<SpeechProviderError> {
    let body = '';
    try {
        body = (await res.text()).trim();
    } catch {
        // no body
    }
    let detail = body;
    try {
        const j = JSON.parse(body) as Record<string, unknown>;
        const str = (v: unknown) => (typeof v === 'string' && v.trim() !== '' ? v.trim() : '');
        const code = str(j.err_code) || str(j.category);
        const msg = str(j.err_msg) || str(j.message) || str(j.details);
        if (code || msg) detail = [code, msg].filter(Boolean).join(': ');
    } catch {
        // plain text
    }
    if (detail.length > 300) detail = detail.slice(0, 300) + '…';
    return new SpeechProviderError('Deepgram', res.status, `HTTP ${res.status}${detail ? ` ${detail}` : ''}`);
}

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
    const model = cfg.sttModel || DEEPGRAM_STT_MODEL;
    if (isDeepgramFlux(model)) {
        throw new SpeechProviderError(
            'Deepgram',
            400,
            `${model} is a Flux model, which Deepgram serves only as a live stream (/v2/listen), not for a finished recording. Use a Nova model such as ${DEEPGRAM_STT_MODEL} for speech input.`
        );
    }
    const q = new URLSearchParams({ model, smart_format: 'true' });
    if (req.language) q.set('language', req.language);
    else q.set('detect_language', 'true');
    const res = await fetchFn(`${DEEPGRAM_API}/v1/listen?${q}`, {
        method: 'POST',
        headers: { Authorization: `Token ${cfg.apiKey}`, 'Content-Type': req.mimeType },
        body: new Uint8Array(req.audio),
    });
    if (!res.ok) throw await deepgramError(res);
    const json = (await res.json()) as ListenResponse;
    const channel = json.results?.channels?.[0];
    return {
        text: (channel?.alternatives?.[0]?.transcript ?? '').trim(),
        language: primaryLanguage(channel?.detected_language) ?? req.language ?? null,
    };
}

export async function deepgramSynthesize(cfg: DeepgramConfig, text: string, fetchFn: FetchFn): Promise<Buffer> {
    const model = (cfg.ttsVoice || DEEPGRAM_TTS_VOICE).trim();
    // linear16 in a WAV at 24 kHz: valid on both endpoints (and /v2/speak's
    // own default would be mp3).
    const q = new URLSearchParams({
        model,
        encoding: 'linear16',
        container: 'wav',
        sample_rate: '24000',
    });
    const res = await fetchFn(`${DEEPGRAM_API}${deepgramSpeakPath(model)}?${q}`, {
        method: 'POST',
        headers: { Authorization: `Token ${cfg.apiKey}`, 'Content-Type': 'application/json' },
        body: JSON.stringify({ text }),
    });
    if (!res.ok) throw await deepgramError(res);
    return normalizeWav(Buffer.from(await res.arrayBuffer()));
}
