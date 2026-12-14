import path from 'path';
import fs from 'fs';
import { fileURLToPath } from 'node:url';
import { Worker } from 'node:worker_threads';
import { app } from './headless/electron-shim';
import {
    WHISPER_MODULE_LOAD_FAILED,
    buildTranscribeOptions,
    defaultWhisperThreads,
    initWhisperWithFallback,
    type WhisperContext,
    type WhisperInitOptions,
    type WhisperInitResult,
} from './whisper-loader';

export interface WhisperWorkerLike {
    on(event: 'message', listener: (msg: { id: number; ok: boolean; value?: unknown; error?: string }) => void): unknown;
    on(event: 'error', listener: (err: unknown) => void): unknown;
    on(event: 'exit', listener: (code: number) => void): unknown;
    postMessage(value: unknown, transferList?: ReadonlyArray<ArrayBuffer>): void;
    terminate(): Promise<number>;
}

export interface WhisperServiceDeps {
    modelsDir?: string;
    spawnWorker?: () => WhisperWorkerLike;
    initLocal?: (options: WhisperInitOptions) => Promise<WhisperInitResult>;
    fileExists?: (filePath: string) => boolean;
}

/**
 * Load the model in a worker_thread (electron/workers/whisper.worker.ts). The
 * native WhisperContext constructor reads the whole model synchronously, which
 * on the main thread froze every window for as long as the load took.
 */
function spawnWhisperWorker(): Worker {
    // Built beside the server bundle (scripts/server-workers.ts); the bundle is ESM.
    return new Worker(path.join(path.dirname(fileURLToPath(import.meta.url)), 'whisper.worker.js'));
}

function createWorkerContext(worker: WhisperWorkerLike, filePath: string, useGpu: boolean): Promise<WhisperContext> {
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
                promise: call(
                    {
                        type: 'transcribe',
                        audio: audioData,
                        language: options?.language,
                        maxThreads: options?.maxThreads,
                        prompt: options?.prompt,
                    },
                    [audioData]
                ).then(value => ({
                    ...(value as { result: string; isAborted: boolean }),
                    segments: [],
                })),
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

function float32ToPcm16Buffer(audioData: Float32Array): ArrayBuffer {
    const int16Data = new Int16Array(audioData.length);
    for (let i = 0; i < audioData.length; i++) {
        // Clamp and scale from [-1, 1] to [-32768, 32767]
        const sample = Math.max(-1, Math.min(1, audioData[i]));
        int16Data[i] = sample < 0 ? sample * 32768 : sample * 32767;
    }
    return int16Data.buffer;
}

export class WhisperService {
    private whisperContext: WhisperContext | null = null;
    private modelsDir: string;
    private currentModelId: string | null = null;
    private currentModelPath: string | null = null;
    private currentLanguage: string = 'auto';
    private isInitializing: boolean = false;
    private disableGpu: boolean = false;
    private readonly spawnWorker: () => WhisperWorkerLike;
    private readonly initLocal: (options: WhisperInitOptions) => Promise<WhisperInitResult>;
    private readonly fileExists: (filePath: string) => boolean;

    constructor(deps: WhisperServiceDeps = {}) {
        const userDataPath = app?.getPath ? app.getPath('userData') : process.cwd();
        this.modelsDir = deps.modelsDir ?? path.join(userDataPath, 'whisper_models');
        this.spawnWorker = deps.spawnWorker ?? spawnWhisperWorker;
        this.initLocal = deps.initLocal ?? (opts => initWhisperWithFallback(opts));
        this.fileExists = deps.fileExists ?? (filePath => fs.existsSync(filePath));
    }

    getModelPath(modelId: string): string {
        return path.join(this.modelsDir, `ggml-${modelId}.bin`);
    }

    isModelDownloaded(modelId: string): boolean {
        return this.fileExists(this.getModelPath(modelId));
    }

    getDownloadedModels(): string[] {
        if (!fs.existsSync(this.modelsDir)) {
            return [];
        }

        const files = fs.readdirSync(this.modelsDir);
        return files.filter(f => f.startsWith('ggml-') && f.endsWith('.bin')).map(f => f.replace('ggml-', '').replace('.bin', ''));
    }

    private async initContext(modelPath: string): Promise<WhisperContext> {
        let worker: WhisperWorkerLike | null = null;
        try {
            worker = this.spawnWorker();
        } catch (error) {
            console.warn('[WhisperService] Could not start the whisper worker, loading on the main thread:', error);
        }

        const useGpu = !this.disableGpu;

        // Use GPU acceleration (Metal on macOS, Vulkan on Windows with safe CPU fallback).
        if (worker) {
            try {
                return await createWorkerContext(worker, modelPath, useGpu);
            } catch (error) {
                if (useGpu && error instanceof Error && error.message === 'whisper worker exited') {
                    console.warn('[WhisperService] Whisper worker exited during GPU init, retrying on CPU');
                    this.disableGpu = true;
                    const retryWorker = this.spawnWorker();
                    try {
                        return await createWorkerContext(retryWorker, modelPath, false);
                    } catch (retryError) {
                        if (!(retryError instanceof Error && retryError.message.startsWith(WHISPER_MODULE_LOAD_FAILED))) {
                            throw retryError;
                        }
                        console.warn('[WhisperService] Whisper module unavailable in the worker, loading on the main thread:', retryError);
                        worker = null;
                    }
                } else if (error instanceof Error && error.message.startsWith(WHISPER_MODULE_LOAD_FAILED)) {
                    // The native module could not load inside the worker (packaging); keep speech input working.
                    console.warn('[WhisperService] Whisper module unavailable in the worker, loading on the main thread:', error);
                    worker = null;
                } else {
                    throw error;
                }
            }
        }

        try {
            const initialized = await this.initLocal({ filePath: modelPath, useGpu: !this.disableGpu });
            return initialized.context;
        } catch (error) {
            if (error instanceof Error && error.message.startsWith(WHISPER_MODULE_LOAD_FAILED)) {
                console.error('[WhisperService] Failed to load @fugood/whisper.node:', error);
                throw new Error('Failed to load whisper module. Please ensure @fugood/whisper.node is installed correctly.');
            }
            throw error;
        }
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

            if (!this.fileExists(modelPath)) {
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
                this.currentModelPath = null;
            }

            console.log('[WhisperService] Initializing with model:', modelPath);

            this.whisperContext = await this.initContext(modelPath);
            this.currentModelId = modelId;
            this.currentModelPath = modelPath;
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

        console.log('[WhisperService] Transcribing audio data, samples:', audioData.length, 'sampleRate:', sampleRate);

        // Resample to 16kHz if needed
        let processedAudio = audioData;
        if (sampleRate !== WHISPER_SAMPLE_RATE) {
            console.log('[WhisperService] Resampling from', sampleRate, 'to', WHISPER_SAMPLE_RATE);
            processedAudio = resampleAudio(audioData, sampleRate, WHISPER_SAMPLE_RATE);
            console.log('[WhisperService] Resampled to', processedAudio.length, 'samples');
        }

        const runOnce = async (): Promise<string> => {
            const pcmBuffer = float32ToPcm16Buffer(processedAudio);
            const opts = buildTranscribeOptions(
                { language: this.currentLanguage, maxThreads: defaultWhisperThreads() },
                this.currentModelPath ?? this.currentModelId ?? undefined
            );
            const { promise } = this.whisperContext!.transcribeData(pcmBuffer, opts);
            const result = await promise;

            if (result.isAborted) {
                console.log('[WhisperService] Transcription was aborted');
                return '';
            }

            const text = result.result?.trim() || '';
            console.log('[WhisperService] Transcription result:', text);
            return text;
        };

        try {
            return await runOnce();
        } catch (error) {
            if (!this.disableGpu && this.currentModelPath && error instanceof Error && error.message === 'whisper worker exited') {
                console.warn('[WhisperService] Whisper worker exited during GPU transcription, retrying on CPU');
                this.disableGpu = true;
                this.whisperContext = null;
                this.whisperContext = await this.initContext(this.currentModelPath);
                return await runOnce();
            }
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
            this.currentModelPath = null;
            this.currentLanguage = 'auto';
        }
    }
}

export const whisperService = new WhisperService();
