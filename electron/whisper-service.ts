import path from 'path';
import fs from 'fs';
import { app } from 'electron';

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
            await this.loadWhisperModule();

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

            // Initialize whisper context
            this.whisperContext = await initWhisper!({
                filePath: modelPath,
                useGpu: true, // Use GPU acceleration on macOS (Metal)
            });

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
