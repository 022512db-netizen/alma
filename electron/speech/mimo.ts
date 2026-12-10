/**
 * Xiaomi MiMo speech (MiMo-V2.5-ASR, MiMo-V2.5-TTS) on the MiMo API Open
 * Platform. Both are OpenAI-style chat completions:
 *
 *   POST <host>/v1/chat/completions, Authorization: Bearer <key>
 *
 *   speech input  mimo-v2.5-asr: one user message holding an input_audio
 *                 part (a data URI of a WAV or MP3, at most 10 MB of
 *                 base64); asr_options.language auto | zh | en; the text in
 *                 choices[0].message.content
 *   read aloud    mimo-v2.5-tts: the text to speak as the assistant
 *                 message, a style instruction ("Instruct") as an optional
 *                 user message that is not spoken; audio { format, voice };
 *                 base64 audio in choices[0].message.audio.data
 *
 * Pay-as-you-go keys (sk-…) use api.xiaomimimo.com; Token Plan keys (tp-…,
 * ttp-…) use their cluster's host (China, Singapore or Europe).
 * https://mimo.mi.com/docs/en-US/api/audio/tts-post.md
 * https://mimo.mi.com/docs/en-US/api/audio/Speech-Recognition-post.md
 * https://mimo.mi.com/docs/en-US/quick-start/summary/first-api-call.md
 */

import { normalizeWav, parseWav, pcm16Mono, pcm16ToWav } from './wav';
import { SpeechProviderError, primaryLanguage, type FetchFn, type SttRequest, type SttResult } from './types';

export const MIMO_API = 'https://api.xiaomimimo.com';
export const MIMO_TOKEN_PLAN_HOSTS = {
    cn: 'https://token-plan-cn.xiaomimimo.com',
    sgp: 'https://token-plan-sgp.xiaomimimo.com',
    ams: 'https://token-plan-ams.xiaomimimo.com',
} as const;
export const MIMO_PATH = '/v1/chat/completions';
export const MIMO_STT_MODEL = 'mimo-v2.5-asr';
export const MIMO_TTS_MODEL = 'mimo-v2.5-tts';
/** The model's own default voice (冰糖 on the China cluster, Mia elsewhere). */
export const MIMO_TTS_VOICE = 'mimo_default';
/** The models take 8K tokens; a read-aloud piece stays well under. */
export const MIMO_TTS_MAX_CHARS = 1000;
/** "The encoded string size must not exceed 10 MB." */
const MAX_BASE64 = 10 * 1024 * 1024;

export interface MimoConfig {
    apiKey: string;
    /** A Token Plan key's cluster: cn (default), sgp or ams. */
    region?: string;
    sttModel?: string;
    ttsModel?: string;
    ttsVoice?: string;
    /** A style instruction for read aloud. */
    ttsInstructions?: string;
}

/** The API host for a key: a Token Plan key's cluster, else the pay-as-you-go host. */
export function mimoHost(apiKey: string, region: string | undefined): string {
    if (!/^t?tp-/i.test(apiKey.trim())) return MIMO_API;
    return MIMO_TOKEN_PLAN_HOSTS[region as keyof typeof MIMO_TOKEN_PLAN_HOSTS] ?? MIMO_TOKEN_PLAN_HOSTS.cn;
}

const headers = (apiKey: string) => ({ Authorization: `Bearer ${apiKey}`, 'Content-Type': 'application/json' });

interface MimoResponse {
    error?: { code?: string | number; message?: string; type?: string } | string;
    choices?: Array<{ message?: { content?: string | null; audio?: { data?: string } | null } }>;
}

async function mimoError(res: Response, model: string): Promise<SpeechProviderError> {
    const body = await res.text().catch(() => '');
    let msg = `HTTP ${res.status}`;
    try {
        const j = JSON.parse(body) as MimoResponse & { message?: string };
        const e = j.error;
        const detail = typeof e === 'string' ? e : [e?.code, e?.message].filter(Boolean).join(': ') || j.message;
        if (detail) msg += ` ${detail}`;
    } catch {
        if (body.trim()) msg += ` ${body.trim().slice(0, 300)}`;
    }
    if (res.status === 401) msg += ' (a Token Plan key needs its cluster: Settings → Voice → Advanced → Region)';
    else if (res.status === 400 || res.status === 404) msg += ` (model ${model})`;
    return new SpeechProviderError('Xiaomi MiMo', res.status, msg);
}

/** The recording as MiMo takes it: a WAV (16-bit PCM made 16 kHz mono) or an MP3. */
function mimoAudio(req: SttRequest): { mime: string; data: Buffer } {
    const mime = req.mimeType.toLowerCase();
    const name = req.fileName.toLowerCase();
    const riff = req.audio.length >= 4 && req.audio.toString('ascii', 0, 4) === 'RIFF';
    if (riff || mime.includes('wav') || name.endsWith('.wav')) {
        const w = parseWav(req.audio);
        const data = w.audioFormat === 1 && w.bitsPerSample === 16 ? pcm16ToWav(pcm16Mono(w.data, w.sampleRate, w.channels, 16000), 16000) : req.audio;
        return { mime: 'audio/wav', data };
    }
    if (mime.includes('mpeg') || mime.includes('mp3') || name.endsWith('.mp3')) return { mime: 'audio/mpeg', data: req.audio };
    throw new SpeechProviderError('Xiaomi MiMo', 0, `MiMo speech input takes WAV or MP3 recordings, not ${req.mimeType || req.fileName}`);
}

export async function mimoTranscribe(cfg: MimoConfig, req: SttRequest, fetchFn: FetchFn): Promise<SttResult> {
    const model = cfg.sttModel || MIMO_STT_MODEL;
    const audio = mimoAudio(req);
    const b64 = audio.data.toString('base64');
    if (b64.length > MAX_BASE64) throw new SpeechProviderError('Xiaomi MiMo', 0, 'the recording is over MiMo’s 10 MB limit');
    const language = primaryLanguage(req.language);
    const res = await fetchFn(mimoHost(cfg.apiKey, cfg.region) + MIMO_PATH, {
        method: 'POST',
        headers: headers(cfg.apiKey),
        body: JSON.stringify({
            model,
            messages: [{ role: 'user', content: [{ type: 'input_audio', input_audio: { data: `data:${audio.mime};base64,${b64}` } }] }],
            // Only Chinese and English are named; anything else is detected.
            asr_options: { language: language === 'zh' || language === 'en' ? language : 'auto' },
        }),
    });
    if (!res.ok) throw await mimoError(res, model);
    const json = (await res.json()) as MimoResponse;
    return { text: (json.choices?.[0]?.message?.content ?? '').trim(), language: language ?? null };
}

/** A tag holds at most this many styles, each a short word: 温柔 慢一点, "Sad tired". */
const MIMO_TAG_WORDS = 4;
const MIMO_TAG_WORD_CJK = 6;
const MIMO_TAG_WORD_LATIN = 16;

/**
 * The style as MiMo's leading (style) tag on the text it speaks. A user
 * message alone is read as an instruction or as conversation history, and
 * the model often hears it as the latter: the voice came out unchanged
 * (Discord: 慕慕珍珍). The tag at the start of the assistant text is the
 * documented style control, and its styles are short words, (怅然) or
 * (风格1 风格2). A sentence in the tag gets spoken, some of it or all of it
 * and not every time (用极度悲伤、哽咽的语气朗读，带着哭腔…, Discord: 慕慕珍珍
 * again), so only a few short words, separated by spaces, 、 or commas, make
 * a tag; anything longer stays in the user message only.
 */
export function mimoStyleTag(style: string | undefined): string {
    const s = style?.replace(/\s+/g, ' ').trim().replace(/[。.！!]+$/, '');
    if (!s) return '';
    const words = s.split(/[\s、,，/]+/).filter(Boolean);
    if (words.length === 0 || words.length > MIMO_TAG_WORDS) return '';
    for (const w of words) {
        if (!/^[\p{L}\p{N}'-]+$/u.test(w)) return '';
        const cjk = /[\u3400-\u9fff]/.test(w);
        if (Array.from(w).length > (cjk ? MIMO_TAG_WORD_CJK : MIMO_TAG_WORD_LATIN)) return '';
    }
    const tag = words.join(' ');
    return /[\u3400-\u9fff]/.test(tag) ? `（${tag}）` : `(${tag})`;
}

/** Speak text with MiMo TTS, in the style ttsInstructions describes (not spoken). */
export async function mimoSynthesize(cfg: MimoConfig, text: string, fetchFn: FetchFn): Promise<Buffer> {
    const model = cfg.ttsModel || MIMO_TTS_MODEL;
    const style = cfg.ttsInstructions?.trim();
    const messages: Array<{ role: string; content: string }> = [];
    if (style) messages.push({ role: 'user', content: style });
    messages.push({ role: 'assistant', content: mimoStyleTag(style) + text });
    const audio: Record<string, string> = { format: 'wav' };
    if (cfg.ttsVoice) audio.voice = cfg.ttsVoice;
    const res = await fetchFn(mimoHost(cfg.apiKey, cfg.region) + MIMO_PATH, {
        method: 'POST',
        headers: headers(cfg.apiKey),
        body: JSON.stringify({ model, messages, audio }),
    });
    if (!res.ok) throw await mimoError(res, model);
    const json = (await res.json()) as MimoResponse;
    const data = json.choices?.[0]?.message?.audio?.data;
    if (!data) throw new SpeechProviderError('Xiaomi MiMo', res.status, 'no audio in the response');
    return normalizeWav(Buffer.from(data, 'base64'));
}
