/**
 * Qwen on Alibaba Cloud Model Studio (DashScope): Qwen3-ASR-Flash and
 * Qwen3-TTS-Flash, both through the multimodal-generation endpoint with
 * `Authorization: Bearer <key>`. The Beijing (cn) and Singapore (intl)
 * regions are separate hosts and take separate keys.
 * https://help.aliyun.com/zh/model-studio/qwen-speech-recognition
 * https://help.aliyun.com/zh/model-studio/qwen-tts
 */

import { normalizeWav } from './wav';
import { SpeechProviderError, primaryLanguage, type FetchFn, type SttRequest, type SttResult } from './types';

export const DASHSCOPE_HOSTS = {
    cn: 'https://dashscope.aliyuncs.com',
    intl: 'https://dashscope-intl.aliyuncs.com',
} as const;
export type DashscopeRegion = keyof typeof DASHSCOPE_HOSTS;
export const DASHSCOPE_PATH = '/api/v1/services/aigc/multimodal-generation/generation';
export const DASHSCOPE_STT_MODEL = 'qwen3-asr-flash';
export const DASHSCOPE_TTS_MODEL = 'qwen3-tts-flash';
export const DASHSCOPE_TTS_VOICE = 'Cherry';
/** Qwen3-TTS takes up to 600 characters a request. */
export const DASHSCOPE_TTS_MAX_CHARS = 500;

export interface DashscopeConfig {
    apiKey: string;
    region?: DashscopeRegion | string;
    sttModel?: string;
    ttsModel?: string;
    ttsVoice?: string;
}

export function dashscopeEndpoint(region: string | undefined): string {
    return (region === 'intl' ? DASHSCOPE_HOSTS.intl : DASHSCOPE_HOSTS.cn) + DASHSCOPE_PATH;
}

interface DashscopeResponse {
    code?: string;
    message?: string;
    output?: {
        choices?: Array<{
            message?: {
                content?: Array<{ text?: string }>;
                annotations?: Array<{ language?: string }>;
            };
        }>;
        audio?: { url?: string; data?: string };
    };
}

async function dashscopeError(res: Response): Promise<SpeechProviderError> {
    const body = await res.text().catch(() => '');
    let msg = `HTTP ${res.status}`;
    try {
        const j = JSON.parse(body) as DashscopeResponse;
        if (j.code || j.message) msg += ` ${[j.code, j.message].filter(Boolean).join(': ')}`;
    } catch {
        if (body.trim()) msg += ` ${body.trim().slice(0, 300)}`;
    }
    return new SpeechProviderError('DashScope', res.status, msg);
}

export async function dashscopeTranscribe(cfg: DashscopeConfig, req: SttRequest, fetchFn: FetchFn): Promise<SttResult> {
    const asrOptions: Record<string, unknown> = { enable_itn: false };
    if (req.language) asrOptions.language = req.language;
    const res = await fetchFn(dashscopeEndpoint(cfg.region), {
        method: 'POST',
        headers: { Authorization: `Bearer ${cfg.apiKey}`, 'Content-Type': 'application/json' },
        body: JSON.stringify({
            model: cfg.sttModel || DASHSCOPE_STT_MODEL,
            input: {
                messages: [{ role: 'user', content: [{ audio: `data:${req.mimeType};base64,${req.audio.toString('base64')}` }] }],
            },
            parameters: { asr_options: asrOptions },
        }),
    });
    if (!res.ok) throw await dashscopeError(res);
    const json = (await res.json()) as DashscopeResponse;
    const message = json.output?.choices?.[0]?.message;
    const text = (message?.content ?? []).map(c => c.text ?? '').join('');
    return { text: text.trim(), language: primaryLanguage(message?.annotations?.[0]?.language) ?? req.language ?? null };
}

export async function dashscopeSynthesize(cfg: DashscopeConfig, text: string, fetchFn: FetchFn): Promise<Buffer> {
    const res = await fetchFn(dashscopeEndpoint(cfg.region), {
        method: 'POST',
        headers: { Authorization: `Bearer ${cfg.apiKey}`, 'Content-Type': 'application/json' },
        body: JSON.stringify({
            model: cfg.ttsModel || DASHSCOPE_TTS_MODEL,
            input: { text, voice: cfg.ttsVoice || DASHSCOPE_TTS_VOICE },
        }),
    });
    if (!res.ok) throw await dashscopeError(res);
    const json = (await res.json()) as DashscopeResponse;
    const url = json.output?.audio?.url;
    if (!url) throw new SpeechProviderError('DashScope', res.status, json.message || 'no audio url in the response');
    // A signed OSS link (24 h): fetched as it is, without the key.
    const audio = await fetchFn(url, { method: 'GET' });
    if (!audio.ok) throw new SpeechProviderError('DashScope', audio.status, `audio download HTTP ${audio.status}`);
    return normalizeWav(Buffer.from(await audio.arrayBuffer()));
}
