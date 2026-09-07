/**
 * Client for the on-device "Read Aloud" TTS endpoints (sherpa-onnx).
 * Distinct from the channel-bridge TTS (`/api/tts/generate`); these power the
 * in-app streaming speaker button and auto-read features.
 */

import type { APIServerInfo } from '@/types';
import { fetchWithTimeout } from './fetchWithTimeout';

export type SpeechLang = 'zh' | 'en';

export interface TtsModelStatus {
    zh: boolean;
    en: boolean;
    available: boolean;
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

    /** Subscribe to model download/ready/error events via SSE. Returns an unsubscribe fn. */
    async subscribeEvents(onEvent: (event: TtsDownloadEvent) => void): Promise<() => void> {
        const base = await this.getBaseURL();
        const source = new EventSource(`${base}/api/tts/speech/events`);
        source.onmessage = e => {
            try {
                onEvent(JSON.parse(e.data) as TtsDownloadEvent);
            } catch {
                // ignore malformed events
            }
        };
        return () => source.close();
    }
}

export const ttsSpeechApiClient = new TtsSpeechApiClient();
