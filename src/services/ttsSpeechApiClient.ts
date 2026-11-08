/**
 * Client for the on-device "Read Aloud" TTS endpoints (sherpa-onnx).
 * Distinct from the channel-bridge TTS (`/api/tts/generate`); these power the
 * in-app streaming speaker button and auto-read features.
 */

import type { APIServerInfo } from '@/types';
import { fetchWithTimeout } from './fetchWithTimeout';

export type SpeechLang = 'zh' | 'en';

export interface TtsModelStatus {
    /** A Chinese / English voice can read: the active MLX engine, or the sherpa model on disk. */
    zh: boolean;
    en: boolean;
    /** On-device speech works: an MLX engine is active or sherpa can run. */
    available: boolean;
    /** The engine reading now (absent from older servers). */
    engine?: SpeechEngineId;
}

export interface TtsDownloadEvent {
    type: 'download-progress' | 'model-ready' | 'model-error' | 'model-cancelled';
    lang: SpeechLang;
    fileName?: string;
    downloaded?: number;
    total?: number;
    bytesPerSec?: number;
    message?: string;
}

export type SpeechEngineId = 'cosyvoice2' | 'cosyvoice3' | 'qwen3' | 'sherpa';
export type MlxEngineId = Exclude<SpeechEngineId, 'sherpa'>;

export interface EngineInstallState {
    phase: 'runtime' | 'download';
    downloaded: number;
    total: number;
}

export interface SpeechEngineInfo {
    id: MlxEngineId;
    installable: boolean;
    installed: boolean;
    installing: EngineInstallState | null;
    approxBytes: number;
    running: boolean;
}

export interface SpeechEnginesStatus {
    /** Apple Silicon: the MLX engines can run here. */
    supported: boolean;
    /** The engine settings ask for (default applied). */
    engine: SpeechEngineId;
    /** Set when ALMA_TTS_ENGINE pins the engine (the setting is ignored). */
    override?: SpeechEngineId | 'auto' | null;
    /** The engine reading right now (sherpa while the chosen one isn't ready). */
    active: SpeechEngineId;
    engines: SpeechEngineInfo[];
}

export type TtsEngineEvent =
    | ({ type: 'engine-progress'; engine: MlxEngineId } & EngineInstallState)
    | { type: 'engine-ready' | 'engine-error' | 'engine-cancelled'; engine: MlxEngineId; message?: string };

export type TtsSpeechEvent = TtsDownloadEvent | TtsEngineEvent;

class TtsSpeechApiClient {
    private baseURL: string | null = null;

    private async getBaseURL(): Promise<string> {
        if (this.baseURL) return this.baseURL;
        if (typeof window !== 'undefined' && window.apiServer) {
            const info: APIServerInfo = await window.apiServer.getInfo();
            if (info?.baseURL) {
                this.baseURL = info.baseURL;
                return info.baseURL;
            }
        }
        throw new Error('API server not available');
    }

    private async post<T>(endpoint: string, body: unknown): Promise<T> {
        const base = await this.getBaseURL();
        const res = await fetchWithTimeout(
            `${base}${endpoint}`,
            {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify(body),
            },
            120_000
        );
        if (!res.ok) {
            const data = await res.json().catch(() => ({ error: `HTTP ${res.status}` }));
            throw new Error(data.error || `HTTP ${res.status}`);
        }
        return res.json();
    }

    /** Clean + split text into sentence-sized chunks for streaming synthesis. */
    async split(text: string): Promise<string[]> {
        const { sentences } = await this.post<{ sentences: string[] }>('/api/tts/speech/split', { text });
        return sentences;
    }

    /** Synthesize one chunk; returns a base64-encoded WAV. */
    async synthesize(text: string): Promise<string> {
        const { audio } = await this.post<{ audio: string }>('/api/tts/speech/synthesize', { text });
        return audio;
    }

    /** Best-effort background model load for the languages in `text` (no-op if not on disk). */
    async prewarm(text: string): Promise<void> {
        await this.post('/api/tts/speech/prewarm', { text }).catch(() => {});
    }

    /** Force-download + load a voice model (used when enabling an auto-speak toggle). */
    async ensureModel(lang: SpeechLang): Promise<void> {
        await this.post('/api/tts/speech/ensure-model', { lang });
    }

    /** Delete a voice model from disk so it can be re-downloaded. */
    async deleteModel(lang: SpeechLang): Promise<void> {
        await this.post('/api/tts/speech/delete-model', { lang });
    }

    async getModelStatus(): Promise<TtsModelStatus> {
        const base = await this.getBaseURL();
        const res = await fetchWithTimeout(`${base}/api/tts/speech/model-status`);
        if (!res.ok) throw new Error(`HTTP ${res.status}`);
        return res.json();
    }

    async getEngines(): Promise<SpeechEnginesStatus> {
        const base = await this.getBaseURL();
        const res = await fetchWithTimeout(`${base}/api/tts/speech/engines`);
        if (!res.ok) throw new Error(`HTTP ${res.status}`);
        return res.json();
    }

    /** Start installing an engine in the background; progress comes as engine-* events. */
    async installEngine(id: MlxEngineId): Promise<void> {
        await this.post(`/api/tts/speech/engines/${id}/install`, {});
    }

    async cancelEngineInstall(id: MlxEngineId): Promise<void> {
        await this.post(`/api/tts/speech/engines/${id}/cancel`, {});
    }

    async removeEngine(id: MlxEngineId): Promise<void> {
        await this.post(`/api/tts/speech/engines/${id}/remove`, {});
    }

    /** Upload a CosyVoice reference clip; returns the stored path for tts.cosyvoice.refAudioPath. */
    async uploadReferenceVoice(file: File): Promise<string> {
        const buf = new Uint8Array(await file.arrayBuffer());
        let bin = '';
        for (let i = 0; i < buf.length; i += 0x8000) bin += String.fromCharCode(...buf.subarray(i, i + 0x8000));
        const { path } = await this.post<{ path: string }>('/api/tts/speech/reference-voice', { name: file.name, data: btoa(bin) });
        return path;
    }

    /** Subscribe to model download/ready/error events via SSE. Returns an unsubscribe fn. */
    async subscribeEvents(onEvent: (event: TtsSpeechEvent) => void): Promise<() => void> {
        const base = await this.getBaseURL();
        const source = new EventSource(`${base}/api/tts/speech/events`);
        source.onmessage = e => {
            try {
                onEvent(JSON.parse(e.data) as TtsSpeechEvent);
            } catch {
                // ignore malformed events
            }
        };
        return () => source.close();
    }
}

export const ttsSpeechApiClient = new TtsSpeechApiClient();
