// iOS-side window.whisper replacement using the WebKit Speech Recognition
// API (available in iOS 14.5+ WKWebView). The desktop bridge expects:
//
//   getStatus(): Promise<{ initialized; currentModel; downloadedModels }>
//   transcribe(audioData, sampleRate): Promise<{ text; error? }>
//   initialize(model, language): Promise<...>
//   requestMicrophonePermission(): Promise<...>
//   openMicrophoneSettings(): Promise<void>
//
// The Web Speech API doesn't accept raw audio buffers — it captures live
// audio itself. SpeechInputAction's existing flow records to MediaRecorder
// then hands the bytes to `transcribe`. To avoid rewriting that component,
// we expose `transcribeLive()` here and the iOS-aware component can call
// it instead when running on iOS. For backwards compat, we also satisfy
// the legacy `transcribe()` signature with an error pointing at the live
// path.

type WebkitSpeechRecognitionEvent = {
    resultIndex: number;
    results: SpeechRecognitionResultList;
};
type SpeechRecognitionInstance = {
    lang: string;
    continuous: boolean;
    interimResults: boolean;
    start(): void;
    stop(): void;
    abort(): void;
    onresult: ((event: WebkitSpeechRecognitionEvent) => void) | null;
    onerror: ((event: { error: string; message?: string }) => void) | null;
    onend: (() => void) | null;
    onstart: (() => void) | null;
};

declare global {
    interface Window {
        SpeechRecognition?: { new (): SpeechRecognitionInstance };
        webkitSpeechRecognition?: { new (): SpeechRecognitionInstance };
    }
}

function getSpeechCtor(): { new (): SpeechRecognitionInstance } | null {
    return window.SpeechRecognition ?? window.webkitSpeechRecognition ?? null;
}

export function isWebSpeechAvailable(): boolean {
    return getSpeechCtor() !== null;
}

export const whisperShim = {
    async getStatus(): Promise<{ initialized: boolean; currentModel: string | null; downloadedModels: string[] }> {
        return {
            initialized: isWebSpeechAvailable(),
            currentModel: isWebSpeechAvailable() ? 'ios-dictation' : null,
            downloadedModels: isWebSpeechAvailable() ? ['ios-dictation'] : [],
        };
    },
    async initialize(_model: string, _language?: string) {
        return { success: isWebSpeechAvailable() };
    },
    async transcribe(_audioData: unknown, _sampleRate: unknown): Promise<{ text: string; error?: string }> {
        // The MediaRecorder→PCM→transcribe flow used by desktop Whisper doesn't
        // map onto the Web Speech API. SpeechInputAction should fall back to
        // transcribeLive() on iOS instead.
        return { text: '', error: 'use-transcribe-live-on-ios' };
    },
    async requestMicrophonePermission(): Promise<{ granted: boolean }> {
        try {
            const stream = await navigator.mediaDevices.getUserMedia({ audio: true });
            stream.getTracks().forEach(t => t.stop());
            return { granted: true };
        } catch {
            return { granted: false };
        }
    },
    async openMicrophoneSettings(): Promise<void> {
        // Capacitor cannot deep-link to iOS Settings → App; the user has to
        // visit Settings manually if the permission was previously denied.
    },
    transcribeLive,
};

interface LiveSession {
    stop: () => Promise<string>;
    abort: () => void;
}

/**
 * Start a live iOS dictation session. Resolves the partial-or-final transcript
 * via `onUpdate`, and the final transcript via the returned `stop()`.
 */
export function transcribeLive(opts: { language?: string; interim?: boolean; onUpdate?: (partial: string, isFinal: boolean) => void }): LiveSession | null {
    const Ctor = getSpeechCtor();
    if (!Ctor) return null;
    const recognition = new Ctor();
    recognition.lang = opts.language ?? 'en-US';
    recognition.continuous = true;
    recognition.interimResults = opts.interim ?? true;

    let finalTranscript = '';
    let resolved = false;
    let resolveStop: ((text: string) => void) | null = null;

    recognition.onresult = event => {
        let interim = '';
        for (let i = event.resultIndex; i < event.results.length; i++) {
            const r = event.results[i];
            const text = r[0]?.transcript ?? '';
            if (r.isFinal) {
                finalTranscript += text;
                opts.onUpdate?.(text, true);
            } else {
                interim += text;
            }
        }
        if (interim) opts.onUpdate?.(interim, false);
    };
    recognition.onerror = err => {
        console.warn('[ios] SpeechRecognition error', err.error, err.message);
    };
    recognition.onend = () => {
        if (!resolved && resolveStop) {
            resolved = true;
            resolveStop(finalTranscript.trim());
        }
    };

    try {
        recognition.start();
    } catch (err) {
        console.warn('[ios] SpeechRecognition start failed', err);
        return null;
    }

    return {
        stop: () => {
            return new Promise<string>(resolve => {
                resolveStop = resolve;
                try {
                    recognition.stop();
                } catch {
                    resolve(finalTranscript.trim());
                }
            });
        },
        abort: () => {
            try {
                recognition.abort();
            } catch {
                /* noop */
            }
        },
    };
}
