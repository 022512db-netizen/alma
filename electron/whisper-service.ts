import path from 'path';
import fs from 'fs';
import { fileURLToPath } from 'node:url';
import { Worker } from 'node:worker_threads';
import { app } from './headless/electron-shim';

// Types for @fugood/whisper.node
interface WhisperContext {
    transcribeData(
        audioData: ArrayBuffer,
        options?: {
            language?: string;
            maxThreads?: number;
            onProgress?: (progress: number) => void;
        }
    ): {
        stop: () => Promise<void>;
        promise: Promise<{ result: string; segments: Array<{ text: string; t0: number; t1: number }>; isAborted: boolean }>;
    };
    release(): Promise<void>;
}

type InitWhisperFn = (options: { filePath: string; useGpu?: boolean }) => Promise<WhisperContext>;

let initWhisper: InitWhisperFn | null = null;

/**
 * Load the model in a worker_thread (electron/workers/whisper.worker.ts). The
 * native WhisperContext constructor reads the whole model synchronously, which
 * on the main thread froze every window for as long as the load took.
 */
function spawnWhisperWorker(): Worker {
    // Emitted next to the bundled main entry (electron.vite.config.ts); the main bundle is ESM.
    return new Worker(path.join(path.dirname(fileURLToPath(import.meta.url)), 'whisper.worker.js'));
}

function createWorkerContext(worker: Worker, filePath: string, useGpu: boolean): Promise<WhisperContext> {
    let nextId = 1;
    const pending = new Map<number, { resolve: (value: unknown) => void; reject: (err: Error) => void }>();
    const failAll = (err: Error) => {
        for (const [, p] of pending) p.reject(err);
        pending.clear();
    };
    worker.on('message', (msg: { id: number; ok: boolean; value?: unknown; error?: string }) => {
        const p = pending.get(msg.id);
        if (!p) return;
        pending.delete(msg.id);
        if (msg.ok) p.resolve(msg.value);
        else p.reject(new Error(msg.error || 'whisper worker request failed'));
    });
    worker.on('error', err => failAll(err instanceof Error ? err : new Error(String(err))));
    worker.on('exit', () => failAll(new Error('whisper worker exited')));

    const call = (message: Record<string, unknown>, transfer?: ArrayBuffer[]) =>
        new Promise<unknown>((resolve, reject) => {
            const id = nextId++;
            pending.set(id, { resolve, reject });
            worker.postMessage({ ...message, id }, transfer);
        });

    const context: WhisperContext = {
        transcribeData(audioData, options) {
            return {
                stop: () => call({ type: 'stop' }).then(() => undefined),
                promise: call({ type: 'transcribe', audio: audioData, language: options?.language, maxThreads: options?.maxThreads }, [audioData]).then(
                    value => ({
                        ...(value as { result: string; isAborted: boolean }),
                        segments: [],
                    })
                ),
            };
        },
        async release() {
            try {
                await call({ type: 'release' });
            } finally {
                await worker.terminate();
            }
        },
    };

    return call({ type: 'init', filePath, useGpu }).then(
        () => context,
        async err => {
            await worker.terminate().catch(() => {});
            throw err;
        }
    );
}

// Whisper requires 16kHz audio
const WHISPER_SAMPLE_RATE = 16000;

// Resample audio to target sample rate using linear interpolation
function resampleAudio(audioData: Float32Array, fromSampleRate: number, toSampleRate: number): Float32Array {
    if (fromSampleRate === toSampleRate) {
        return audioData;
    }

    const ratio = fromSampleRate / toSampleRate;
    const newLength = Math.round(audioData.length / ratio);
    const result = new Float32Array(newLength);

    for (let i = 0; i < newLength; i++) {
        const srcIndex = i * ratio;
        const srcIndexFloor = Math.floor(srcIndex);
        const srcIndexCeil = Math.min(srcIndexFloor + 1, audioData.length - 1);
        const t = srcIndex - srcIndexFloor;

        // Linear interpolation
        result[i] = audioData[srcIndexFloor] * (1 - t) + audioData[srcIndexCeil] * t;
    }

    return result;
}

class WhisperService {
    private whisperContext: WhisperContext | null = null;
    private modelsDir: string;
    private currentModelId: string | null = null;
    private currentLanguage: string = 'auto';
    private isInitializing: boolean = false;

    constructor() {
        const userDataPath = app?.getPath ? app.getPath('userData') : process.cwd();
        this.modelsDir = path.join(userDataPath, 'whisper_models');
    }

    private async loadWhisperModule(): Promise<void> {
        if (initWhisper) return;

        try {
            // Dynamic import of the native module
            const whisperModule = await import('@fugood/whisper.node');
            initWhisper = whisperModule.initWhisper || whisperModule.default?.initWhisper;

            if (!initWhisper) {
                throw new Error('initWhisper function not found in whisper module');
            }

            console.log('[WhisperService] Whisper module loaded successfully');
        } catch (error) {
            console.error('[WhisperService] Failed to load @fugood/whisper.node:', error);
            throw new Error('Failed to load whisper module. Please ensure @fugood/whisper.node is installed correctly.');
        }
    }

    getModelPath(modelId: string): string {
        return path.join(this.modelsDir, `ggml-${modelId}.bin`);
    }

    isModelDownloaded(modelId: string): boolean {
        return fs.existsSync(this.getModelPath(modelId));
    }

    getDownloadedModels(): string[] {
        if (!fs.existsSync(this.modelsDir)) {
            return [];
        }

        const files = fs.readdirSync(this.modelsDir);
        return files.filter(f => f.startsWith('ggml-') && f.endsWith('.bin')).map(f => f.replace('ggml-', '').replace('.bin', ''));
    }

    async initialize(modelId: string, language: string = 'auto'): Promise<void> {
        if (this.isInitializing) {
            console.log('[WhisperService] Already initializing, skipping');
            return;
        }

        // If already initialized with the same model, just update language
        if (this.whisperContext && this.currentModelId === modelId) {
            this.currentLanguage = language;
            console.log('[WhisperService] Already initialized with model:', modelId);
            return;
        }

        this.isInitializing = true;

        try {
            const modelPath = this.getModelPath(modelId);

            if (!fs.existsSync(modelPath)) {
                throw new Error(`Model not found: ${modelPath}. Please download the model first.`);
            }

            // Release existing context if any
            if (this.whisperContext) {
                try {
                    await this.whisperContext.release();
                } catch {
                    // Ignore errors when releasing
                }
                this.whisperContext = null;
                this.currentModelId = null;
            }

            console.log('[WhisperService] Initializing with model:', modelPath);

            let worker: Worker | null = null;
            try {
                worker = spawnWhisperWorker();
            } catch (error) {
                console.warn('[WhisperService] Could not start the whisper worker, loading on the main thread:', error);
            }

            // Use GPU acceleration on macOS (Metal)
            if (worker) {
                try {
                    this.whisperContext = await createWorkerContext(worker, modelPath, true);
                } catch (error) {
                    // The native module could not load inside the worker (packaging); keep speech input working.
                    if (!(error instanceof Error && error.message.startsWith('WHISPER_MODULE_LOAD_FAILED'))) throw error;
                    console.warn('[WhisperService] Whisper module unavailable in the worker, loading on the main thread:', error);
                    worker = null;
                }
            }
            if (!worker) {
                await this.loadWhisperModule();
                this.whisperContext = await initWhisper!({ filePath: modelPath, useGpu: true });
            }

            this.currentModelId = modelId;
            this.currentLanguage = language;
            console.log('[WhisperService] Initialized successfully');
        } catch (error) {
            console.error('[WhisperService] Initialization failed:', error);
            throw error;
        } finally {
            this.isInitializing = false;
        }
    }

    async transcribe(audioData: Float32Array, sampleRate: number = WHISPER_SAMPLE_RATE): Promise<string> {
        if (!this.whisperContext) {
            throw new Error('Whisper not initialized. Call initialize() first.');
        }

        try {
            console.log('[WhisperService] Transcribing audio data, samples:', audioData.length, 'sampleRate:', sampleRate);

            // Resample to 16kHz if needed
            let processedAudio = audioData;
            if (sampleRate !== WHISPER_SAMPLE_RATE) {
                console.log('[WhisperService] Resampling from', sampleRate, 'to', WHISPER_SAMPLE_RATE);
                processedAudio = resampleAudio(audioData, sampleRate, WHISPER_SAMPLE_RATE);
                console.log('[WhisperService] Resampled to', processedAudio.length, 'samples');
            }

            // Convert Float32Array (range -1 to 1) to Int16Array (16-bit PCM)
            const int16Data = new Int16Array(processedAudio.length);
            for (let i = 0; i < processedAudio.length; i++) {
                // Clamp and scale from [-1, 1] to [-32768, 32767]
                const sample = Math.max(-1, Math.min(1, processedAudio[i]));
                int16Data[i] = sample < 0 ? sample * 32768 : sample * 32767;
            }

            // transcribeData expects ArrayBuffer
            const { promise } = this.whisperContext.transcribeData(int16Data.buffer, {
                language: this.currentLanguage === 'auto' ? undefined : this.currentLanguage,
                maxThreads: 4,
            });

            const result = await promise;

            if (result.isAborted) {
                console.log('[WhisperService] Transcription was aborted');
                return '';
            }

            const text = result.result?.trim() || '';
            console.log('[WhisperService] Transcription result:', text);
            return text;
        } catch (error) {
            console.error('[WhisperService] Transcription failed:', error);
            throw error;
        }
    }

    isInitialized(): boolean {
        return this.whisperContext !== null;
    }

    getCurrentModel(): string | null {
        return this.currentModelId;
    }

    async dispose(): Promise<void> {
        if (this.whisperContext) {
            try {
                await this.whisperContext.release();
            } catch {
                // Ignore errors when releasing
            }
            this.whisperContext = null;
            this.currentModelId = null;
            this.currentLanguage = 'auto';
        }
    }
}

export const whisperService = new WhisperService();
