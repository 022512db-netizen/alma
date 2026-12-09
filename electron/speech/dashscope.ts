/**
 * Qwen on Alibaba Cloud Model Studio (DashScope), with
 * `Authorization: Bearer <key>`. The Beijing (cn) and Singapore (intl)
 * regions are separate hosts and take separate keys.
 *
 * Each model family has its own API, so the model picks the route:
 *
 *   speech input
 *     qwen3-asr-flash …            multimodal-generation, { audio } content
 *     qwen-audio-3.x-asr-flash     multimodal-generation, input_audio + format
 *     paraformer/fun-asr realtime  inference WebSocket (format, sample_rate)
 *     qwen3-asr-flash-realtime     realtime WebSocket
 *     paraformer-v2, fun-asr, *-filetrans, sensevoice
 *                                  file transcription: the recording goes to
 *                                  DashScope's temporary storage (oss://),
 *                                  then an async task is polled
 *   read aloud
 *     qwen3-tts-flash, qwen-tts …  multimodal-generation, { text, voice }
 *                                  (qwen3-tts-instruct-*: + instructions)
 *     qwen-audio-3.x-tts-*         audio/tts/SpeechSynthesizer (format,
 *                                  sample_rate; a style as input.instruction)
 *     qwen-audio-3.1-tts-next      the same endpoint, but no text or voice:
 *                                  one text_prompt describing the speaker
 *                                  and holding the lines
 *     cosyvoice-*                  inference WebSocket
 *     *-tts-*-realtime             realtime WebSocket
 *
 * A model of a family the user can't reach this way gets an error naming
 * what can (a bare "format missing" from the wrong endpoint was all the
 * user saw before, X: @gpt666666).
 * https://help.aliyun.com/zh/model-studio/qwen-speech-recognition
 * https://help.aliyun.com/zh/model-studio/qwen-tts
 * https://help.aliyun.com/zh/model-studio/get-temporary-file-url
 * https://help.aliyun.com/zh/model-studio/qwen-audio-tts-http-api
 * https://help.aliyun.com/zh/model-studio/audio-generation-api
 */

import { randomUUID } from 'crypto';
import {
    cosyvoiceSynthesize,
    dashscopeRealtimeSynthesize,
    dashscopeRealtimeTranscribe,
    dashscopeStreamTranscribe,
    joinSentences,
    type DashscopeSocketOpener,
} from './dashscope-ws';
import { normalizeWav, parseWav, pcm16Mono, pcm16ToWav } from './wav';
import { SpeechProviderError, primaryLanguage, type FetchFn, type SttRequest, type SttResult } from './types';

export const DASHSCOPE_HOSTS = {
    cn: 'https://dashscope.aliyuncs.com',
    intl: 'https://dashscope-intl.aliyuncs.com',
} as const;
export type DashscopeRegion = keyof typeof DASHSCOPE_HOSTS;
export const DASHSCOPE_PATH = '/api/v1/services/aigc/multimodal-generation/generation';
export const DASHSCOPE_TTS_PATH = '/api/v1/services/audio/tts/SpeechSynthesizer';
export const DASHSCOPE_ASR_FILE_PATH = '/api/v1/services/audio/asr/transcription';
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
    /** A style instruction for the read-aloud models that take one. */
    ttsInstructions?: string;
}

export interface DashscopeOptions {
    /** The WebSocket (tests). */
    open?: DashscopeSocketOpener;
    /** File transcription's status poll gap (tests). */
    pollMs?: number;
    sleep?: (ms: number) => Promise<void>;
    timeoutMs?: number;
}

export function dashscopeHost(region: string | undefined): string {
    return region === 'intl' ? DASHSCOPE_HOSTS.intl : DASHSCOPE_HOSTS.cn;
}

export function dashscopeEndpoint(region: string | undefined): string {
    return dashscopeHost(region) + DASHSCOPE_PATH;
}

export type DashscopeSttRoute = 'qwen-asr' | 'qwen-audio-asr' | 'stream' | 'realtime' | 'file';
export type DashscopeTtsRoute = 'qwen-tts' | 'qwen-audio-tts' | 'qwen-audio-tts-next' | 'cosyvoice' | 'realtime' | 'unsupported';

/** How a speech-input model is reached. */
export function dashscopeSttRoute(model: string): DashscopeSttRoute {
    const m = model.toLowerCase();
    if (m.includes('realtime')) return m.startsWith('qwen') ? 'realtime' : 'stream';
    if (m.includes('filetrans') || /^(paraformer|fun-asr|sensevoice)/.test(m)) return 'file';
    if (/^qwen-audio-\d/.test(m)) return 'qwen-audio-asr';
    return 'qwen-asr';
}

/** How a read-aloud model is reached. */
export function dashscopeTtsRoute(model: string): DashscopeTtsRoute {
    const m = model.toLowerCase();
    if (m.startsWith('sambert')) return 'unsupported';
    if (m.includes('realtime')) return 'realtime';
    if (m.startsWith('cosyvoice')) return 'cosyvoice';
    if (/^qwen-audio-[\d.]+-tts-next/.test(m)) return 'qwen-audio-tts-next';
    if (/^qwen-audio-\d/.test(m)) return 'qwen-audio-tts';
    return 'qwen-tts';
}

/**
 * Whether a read-aloud model takes a style instruction: Qwen-Audio-TTS
 * (input.instruction; 3.1-tts-next writes it into its text_prompt) and
 * Qwen3-TTS-Instruct (instructions). Mirrored by the desktop's
 * dashscopeTakesInstructions (settings_speechprov.go).
 */
export function dashscopeTtsTakesInstructions(model: string): boolean {
    const m = model.toLowerCase();
    return m.startsWith('qwen3-tts-instruct') || (/^qwen-audio-\d/.test(m) && m.includes('-tts'));
}

/** Qwen-Audio-3.1-TTS-Next's text_prompt: who speaks and how, then the lines. */
export function dashscopeTextPrompt(text: string, style: string | undefined): string {
    const cjk = /[\u3040-\u30ff\u3400-\u9fff\uac00-\ud7af]/.test(text);
    const who = style?.trim().replace(/[\s。.:：,，]+$/u, '') || (cjk ? '一位女性用自然、清晰的语气说' : 'A woman says, in a natural, clear voice');
    return cjk ? `${who}：“${text}”` : `${who}: "${text}"`;
}

/** CosyVoice's and Qwen-Audio-TTS's own voice for a model, when it has one to start with. */
const SYSTEM_VOICES: Array<[RegExp, string]> = [
    [/^cosyvoice-v3-(flash|plus)/, 'longanyang'],
    [/^cosyvoice-v2/, 'longxiaochun_v2'],
    [/^cosyvoice-v1/, 'longxiaochun'],
    [/^qwen-audio-3\.1-tts/, 'longanhuan_v3.1'],
    [/^qwen-audio-3\.0-tts/, 'longanhuan_v3.6'],
];

/**
 * The voice for a CosyVoice / Qwen-Audio-TTS model: the one set, unless it
 * is a Qwen-TTS voice (Cherry, the default, and the rest are capitalized;
 * these models' voices are lower-case ids), else the model's own.
 */
export function dashscopeFamilyVoice(model: string, voice: string | undefined): string {
    const v = voice?.trim();
    if (v && !/^[A-Z]/.test(v)) return v;
    const m = model.toLowerCase();
    const own = SYSTEM_VOICES.find(([re]) => re.test(m))?.[1];
    if (own) return own;
    if (/^cosyvoice-v3\.5/.test(m)) {
        throw new SpeechProviderError('DashScope', 0, `${model} has no system voices: create one with voice design or cloning for ${model} in Model Studio (Beijing), then set Voice to its id (Settings → Voice → Advanced)`);
    }
    throw new SpeechProviderError('DashScope', 0, `${model} has no default voice: set Voice to one of its voice ids (Settings → Voice → Advanced)`);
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
        text?: string;
        sentence?: { text?: string } | Array<{ text?: string }>;
        audio?: { url?: string; data?: string };
        task_id?: string;
        task_status?: string;
        code?: string;
        message?: string;
        result?: { transcription_url?: string };
        results?: Array<{ subtask_status?: string; transcription_url?: string; code?: string; message?: string }>;
    };
}

async function dashscopeError(res: Response, model?: string): Promise<SpeechProviderError> {
    const body = await res.text().catch(() => '');
    let msg = `HTTP ${res.status}`;
    try {
        const j = JSON.parse(body) as DashscopeResponse;
        if (j.code || j.message) msg += ` ${[j.code, j.message].filter(Boolean).join(': ')}`;
    } catch {
        if (body.trim()) msg += ` ${body.trim().slice(0, 300)}`;
    }
    if (model && (res.status === 400 || res.status === 404) && /model|not support|invalid/i.test(msg)) msg += ` (model ${model})`;
    return new SpeechProviderError('DashScope', res.status, msg);
}

const jsonHeaders = (apiKey: string, extra: Record<string, string> = {}) => ({
    Authorization: `Bearer ${apiKey}`,
    'Content-Type': 'application/json',
    ...extra,
});

/** The text of a multimodal-generation answer, in either of its shapes. */
function outputText(json: DashscopeResponse): string {
    const o = json.output;
    const choice = o?.choices?.[0]?.message?.content;
    if (choice?.length) return choice.map(c => c.text ?? '').join('');
    if (typeof o?.text === 'string') return o.text;
    const s = o?.sentence;
    if (Array.isArray(s)) return joinSentences(s.map(x => x.text ?? ''));
    return s?.text ?? '';
}

export async function dashscopeTranscribe(cfg: DashscopeConfig, req: SttRequest, fetchFn: FetchFn, opts: DashscopeOptions = {}): Promise<SttResult> {
    const model = cfg.sttModel || DASHSCOPE_STT_MODEL;
    const host = dashscopeHost(cfg.region);
    const ws = { open: opts.open, timeoutMs: opts.timeoutMs };
    switch (dashscopeSttRoute(model)) {
        case 'stream':
            return { text: (await dashscopeStreamTranscribe(host, cfg.apiKey, model, req, ws)).trim(), language: req.language ?? null };
        case 'realtime':
            return { text: (await dashscopeRealtimeTranscribe(host, cfg.apiKey, model, req, ws)).trim(), language: req.language ?? null };
        case 'file':
            return { text: (await fileTranscribe(cfg, model, req, fetchFn, opts)).trim(), language: req.language ?? null };
        case 'qwen-audio-asr':
            return { text: (await qwenAudioTranscribe(cfg, model, req, fetchFn)).trim(), language: req.language ?? null };
        case 'qwen-asr':
            break;
    }
    const asrOptions: Record<string, unknown> = { enable_itn: false };
    if (req.language) asrOptions.language = req.language;
    const res = await fetchFn(dashscopeEndpoint(cfg.region), {
        method: 'POST',
        headers: jsonHeaders(cfg.apiKey),
        body: JSON.stringify({
            model,
            input: {
                messages: [{ role: 'user', content: [{ audio: `data:${req.mimeType};base64,${req.audio.toString('base64')}` }] }],
            },
            parameters: { asr_options: asrOptions },
        }),
    });
    if (!res.ok) throw await dashscopeError(res, model);
    const json = (await res.json()) as DashscopeResponse;
    const message = json.output?.choices?.[0]?.message;
    return { text: outputText(json).trim(), language: primaryLanguage(message?.annotations?.[0]?.language) ?? req.language ?? null };
}

/** The audio format name DashScope's recognizers take for a recording, or null. */
function audioFormat(req: SttRequest): 'wav' | 'mp3' | 'opus' | null {
    const mime = req.mimeType.toLowerCase();
    const name = req.fileName.toLowerCase();
    if ((req.audio.length >= 4 && req.audio.toString('ascii', 0, 4) === 'RIFF') || mime.includes('wav') || name.endsWith('.wav')) return 'wav';
    if (mime.includes('mpeg') || mime.includes('mp3') || name.endsWith('.mp3')) return 'mp3';
    if (mime.includes('ogg') || mime.includes('opus') || /\.(ogg|opus|oga)$/.test(name)) return 'opus';
    return null;
}

/**
 * Qwen-Audio-ASR (qwen-audio-3.x-asr-flash): the multimodal endpoint, but
 * with an input_audio item and a required format. The recording goes as a
 * data URI; refused that way (400), it goes again through temporary storage.
 */
async function qwenAudioTranscribe(cfg: DashscopeConfig, model: string, req: SttRequest, fetchFn: FetchFn): Promise<string> {
    const format = audioFormat(req);
    if (!format)
        throw new SpeechProviderError(
            'DashScope',
            0,
            `${model} takes WAV, MP3 or Ogg/Opus recordings, not ${req.mimeType || req.fileName}; qwen3-asr-flash takes any`
        );
    let audio = req.audio;
    const parameters: Record<string, unknown> = { format };
    if (format === 'wav') {
        const w = parseWav(audio);
        if (w.audioFormat === 1 && w.bitsPerSample === 16) audio = pcm16ToWav(pcm16Mono(w.data, w.sampleRate, w.channels, 16000), 16000);
        parameters.sample_rate = '16000';
    }
    if (req.language) parameters.language_hints = [req.language];
    const mime = format === 'wav' ? 'audio/wav' : format === 'mp3' ? 'audio/mpeg' : 'audio/ogg';
    const call = (data: string, extra: Record<string, string> = {}) =>
        fetchFn(dashscopeEndpoint(cfg.region), {
            method: 'POST',
            headers: jsonHeaders(cfg.apiKey, extra),
            body: JSON.stringify({
                model,
                input: { messages: [{ role: 'user', content: [{ type: 'input_audio', input_audio: { data } }] }] },
                parameters,
            }),
        });
    let res = await call(`data:${mime};base64,${audio.toString('base64')}`);
    if (res.status === 400) {
        const url = await dashscopeUpload(cfg, model, { ...req, audio, mimeType: mime }, fetchFn);
        res = await call(url, { 'X-DashScope-OssResourceResolve': 'enable' });
    }
    if (!res.ok) throw await dashscopeError(res, model);
    return outputText((await res.json()) as DashscopeResponse);
}

const EXT: Record<string, string> = { wav: 'wav', mp3: 'mp3', opus: 'ogg' };

/**
 * The recording in DashScope's temporary storage (48 hours) for a model
 * that takes only a file URL: an oss:// URL, read with the header
 * X-DashScope-OssResourceResolve: enable.
 */
export async function dashscopeUpload(cfg: DashscopeConfig, model: string, req: SttRequest, fetchFn: FetchFn): Promise<string> {
    const host = dashscopeHost(cfg.region);
    const res = await fetchFn(`${host}/api/v1/uploads?action=getPolicy&model=${encodeURIComponent(model)}`, {
        method: 'GET',
        headers: jsonHeaders(cfg.apiKey),
    });
    if (!res.ok) throw await dashscopeError(res, model);
    const p = ((await res.json()) as { data?: Record<string, unknown> }).data ?? {};
    const s = (k: string) => (p[k] === undefined || p[k] === null ? '' : String(p[k]));
    if (!s('upload_host') || !s('upload_dir') || !s('policy')) throw new SpeechProviderError('DashScope', res.status, 'no upload policy in the answer');
    const ext = EXT[audioFormat(req) ?? ''] ?? (req.fileName.split('.').pop() || 'bin');
    const key = `${s('upload_dir')}/alma-${randomUUID()}.${ext}`;
    const form = new FormData();
    form.append('OSSAccessKeyId', s('oss_access_key_id'));
    form.append('Signature', s('signature'));
    form.append('policy', s('policy'));
    form.append('x-oss-object-acl', s('x_oss_object_acl'));
    form.append('x-oss-forbid-overwrite', s('x_oss_forbid_overwrite'));
    form.append('key', key);
    form.append('success_action_status', '200');
    form.append('file', new Blob([new Uint8Array(req.audio)], { type: req.mimeType || 'application/octet-stream' }), key.split('/').pop());
    const up = await fetchFn(s('upload_host'), { method: 'POST', body: form });
    if (!up.ok) {
        const body = await up.text().catch(() => '');
        throw new SpeechProviderError('DashScope', up.status, `upload HTTP ${up.status} ${body.trim().slice(0, 200)}`.trim());
    }
    return `oss://${key}`;
}

const defaultSleep = (ms: number) => new Promise<void>(r => setTimeout(r, ms));

/** No speech in the file: Paraformer's way of saying the text is empty. */
const NO_SPEECH = 'SUCCESS_WITH_NO_VALID_FRAGMENT';

/**
 * File transcription (Paraformer, Fun-ASR, *-filetrans): the recording to
 * temporary storage, an async task, its status polled, the result file read.
 */
async function fileTranscribe(cfg: DashscopeConfig, model: string, req: SttRequest, fetchFn: FetchFn, opts: DashscopeOptions): Promise<string> {
    const host = dashscopeHost(cfg.region);
    const url = await dashscopeUpload(cfg, model, req, fetchFn);
    const single = /^qwen/i.test(model);
    const parameters: Record<string, unknown> = single ? { channel_id: [0], enable_itn: false } : {};
    if (req.language) {
        if (single) parameters.language = req.language;
        else parameters.language_hints = [req.language];
    }
    const res = await fetchFn(host + DASHSCOPE_ASR_FILE_PATH, {
        method: 'POST',
        headers: jsonHeaders(cfg.apiKey, { 'X-DashScope-Async': 'enable', 'X-DashScope-OssResourceResolve': 'enable' }),
        body: JSON.stringify({ model, input: single ? { file_url: url } : { file_urls: [url] }, parameters }),
    });
    if (!res.ok) throw await dashscopeError(res, model);
    const taskId = ((await res.json()) as DashscopeResponse).output?.task_id;
    if (!taskId) throw new SpeechProviderError('DashScope', res.status, 'no task id in the answer');
    const sleep = opts.sleep ?? defaultSleep;
    const deadline = Date.now() + (opts.timeoutMs ?? 120_000);
    for (;;) {
        await sleep(opts.pollMs ?? 1000);
        const st = await fetchFn(`${host}/api/v1/tasks/${encodeURIComponent(taskId)}`, { method: 'GET', headers: { Authorization: `Bearer ${cfg.apiKey}` } });
        if (!st.ok) throw await dashscopeError(st, model);
        const out = ((await st.json()) as DashscopeResponse).output ?? {};
        const status = out.task_status;
        if (status === 'SUCCEEDED' || status === 'FAILED') {
            const sub = out.results ?? [];
            if (sub.length && sub.every(r => r.code === NO_SPEECH)) return '';
            const resultUrl = out.result?.transcription_url ?? sub.find(r => r.transcription_url)?.transcription_url;
            if (status === 'SUCCEEDED' && resultUrl) return readTranscription(resultUrl, fetchFn);
            const bad = sub.find(r => r.code || r.message) ?? out;
            if (bad.code === NO_SPEECH) return '';
            throw new SpeechProviderError('DashScope', 0, [bad.code, bad.message].filter(Boolean).join(': ') || `task ${status}`);
        }
        if (status === 'CANCELED' || status === 'UNKNOWN') throw new SpeechProviderError('DashScope', 0, `task ${status}`);
        if (Date.now() > deadline) throw new SpeechProviderError('DashScope', 0, 'transcription timed out');
    }
}

async function readTranscription(url: string, fetchFn: FetchFn): Promise<string> {
    // A signed OSS link: fetched as it is, without the key.
    const res = await fetchFn(url, { method: 'GET' });
    if (!res.ok) throw new SpeechProviderError('DashScope', res.status, `result download HTTP ${res.status}`);
    const json = (await res.json()) as { transcripts?: Array<{ text?: string }> };
    return joinSentences((json.transcripts ?? []).map(t => t.text ?? ''));
}

export async function dashscopeSynthesize(cfg: DashscopeConfig, text: string, fetchFn: FetchFn, opts: DashscopeOptions = {}): Promise<Buffer> {
    const model = cfg.ttsModel || DASHSCOPE_TTS_MODEL;
    const host = dashscopeHost(cfg.region);
    const ws = { open: opts.open, timeoutMs: opts.timeoutMs };
    const style = dashscopeTtsTakesInstructions(model) ? cfg.ttsInstructions?.trim() || undefined : undefined;
    let res: Response;
    switch (dashscopeTtsRoute(model)) {
        case 'unsupported':
            throw new SpeechProviderError('DashScope', 0, `${model} is not supported: use qwen3-tts-flash, cosyvoice-v3-flash or qwen-audio-3.1-tts-flash`);
        case 'cosyvoice':
            return cosyvoiceSynthesize(host, cfg.apiKey, model, dashscopeFamilyVoice(model, cfg.ttsVoice), text, ws);
        case 'realtime':
            return dashscopeRealtimeSynthesize(host, cfg.apiKey, model, cfg.ttsVoice || DASHSCOPE_TTS_VOICE, text, ws, style);
        case 'qwen-audio-tts': {
            const input: Record<string, unknown> = { text, voice: dashscopeFamilyVoice(model, cfg.ttsVoice), format: 'wav', sample_rate: 24000 };
            if (style) input.instruction = style;
            res = await fetchFn(host + DASHSCOPE_TTS_PATH, { method: 'POST', headers: jsonHeaders(cfg.apiKey), body: JSON.stringify({ model, input }) });
            break;
        }
        case 'qwen-audio-tts-next':
            // No voice ids: the prompt describes the speaker (the style, or a
            // plain clear voice) and quotes the lines.
            res = await fetchFn(host + DASHSCOPE_TTS_PATH, {
                method: 'POST',
                headers: jsonHeaders(cfg.apiKey),
                body: JSON.stringify({ model, input: { text_prompt: dashscopeTextPrompt(text, style), format: 'wav', sample_rate: 24000, channels: 1 } }),
            });
            break;
        case 'qwen-tts': {
            const body: Record<string, unknown> = { model, input: { text, voice: cfg.ttsVoice || DASHSCOPE_TTS_VOICE } };
            if (style) body.parameters = { instructions: style };
            res = await fetchFn(dashscopeEndpoint(cfg.region), { method: 'POST', headers: jsonHeaders(cfg.apiKey), body: JSON.stringify(body) });
            break;
        }
    }
    if (!res.ok) throw await dashscopeError(res, model);
    const json = (await res.json()) as DashscopeResponse;
    const url = json.output?.audio?.url;
    if (!url) throw new SpeechProviderError('DashScope', res.status, json.message || 'no audio url in the response');
    // A signed OSS link (24 h): fetched as it is, without the key.
    const audio = await fetchFn(url, { method: 'GET' });
    if (!audio.ok) throw new SpeechProviderError('DashScope', audio.status, `audio download HTTP ${audio.status}`);
    return normalizeWav(Buffer.from(await audio.arrayBuffer()));
}
