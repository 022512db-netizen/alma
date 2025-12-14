import path from 'path';
import fs from 'fs';
import { app } from 'electron';

// Dynamic import for whisper-node-addon (native module)
type TranscribeFunction = (options: {
    language?: string;
    model: string;
    use_gpu?: boolean;
    no_prints?: boolean;
    n_threads?: number;
    pcmf32: Float32Array;
}) => Promise<{ transcription: string[][] | string[] }>;

let transcribeFunction: TranscribeFunction | null = null;

class WhisperService {
    private modelsDir: string;
    private currentModelId: string | null = null;
    private currentLanguage: string = 'auto';
    private isInitializing: boolean = false;

    constructor() {
        const userDataPath = app?.getPath ? app.getPath('userData') : process.cwd();
        this.modelsDir = path.join(userDataPath, 'whisper_models');
    }

    private async loadWhisperModule(): Promise<void> {
        if (transcribeFunction) return;

        try {
            // Dynamic import of the native module
            const whisperModule = await import('@kutalia/whisper-node-addon');
            transcribeFunction = whisperModule.transcribe || whisperModule.default?.transcribe;

            if (!transcribeFunction) {
                throw new Error('transcribe function not found in whisper module');
            }

            console.log('[WhisperService] Whisper module loaded successfully');
        } catch (error) {
            console.error('[WhisperService] Failed to load whisper-node-addon:', error);
            throw new Error('Failed to load whisper module. Please ensure @kutalia/whisper-node-addon is installed correctly.');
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

        this.isInitializing = true;

        try {
            await this.loadWhisperModule();

            const modelPath = this.getModelPath(modelId);

            if (!fs.existsSync(modelPath)) {
                throw new Error(`Model not found: ${modelPath}. Please download the model first.`);
            }

            this.currentModelId = modelId;
            this.currentLanguage = language;
            console.log('[WhisperService] Initialized with model:', modelPath);
        } catch (error) {
            console.error('[WhisperService] Initialization failed:', error);
            throw error;
        } finally {
            this.isInitializing = false;
        }
    }

    async transcribe(audioData: Float32Array): Promise<string> {
        if (!transcribeFunction || !this.currentModelId) {
            throw new Error('Whisper not initialized. Call initialize() first.');
        }

        const modelPath = this.getModelPath(this.currentModelId);

        try {
            console.log('[WhisperService] Transcribing audio data, samples:', audioData.length);

            const result = await transcribeFunction({
                model: modelPath,
                pcmf32: audioData,
                language: this.currentLanguage === 'auto' ? undefined : this.currentLanguage,
                no_prints: true,
                n_threads: 4,
            });

            // The transcription result can be string[][] or string[]
            // Flatten and join the result
            let text = '';
            if (result.transcription) {
                if (Array.isArray(result.transcription)) {
                    text = result.transcription
                        .flat()
                        .filter((s): s is string => typeof s === 'string')
                        .join(' ');
                }
            }

            console.log('[WhisperService] Transcription result:', text);
            return text.trim();
        } catch (error) {
            console.error('[WhisperService] Transcription failed:', error);
            throw error;
        }
    }

    isInitialized(): boolean {
        return transcribeFunction !== null && this.currentModelId !== null;
    }

    getCurrentModel(): string | null {
        return this.currentModelId;
    }

    dispose(): void {
        this.currentModelId = null;
        this.currentLanguage = 'auto';
    }
}

export const whisperService = new WhisperService();
