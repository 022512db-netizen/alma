import { app } from 'electron';
import path from 'node:path';
import fs from 'node:fs';

/**
 * Metadata for a curated local embedding model.
 */
export interface LocalModelInfo {
    id: string;
    name: string;
    huggingfaceId: string;
    dimensions: number;
    sizeLabel: string;
    description: string;
}

/**
 * Curated list of local embedding models available for download.
 * All models are ONNX-exported and tested with @huggingface/transformers.
 */
export const AVAILABLE_LOCAL_MODELS: LocalModelInfo[] = [
    {
        id: 'all-MiniLM-L6-v2',
        name: 'MiniLM L6 v2',
        huggingfaceId: 'Xenova/all-MiniLM-L6-v2',
        dimensions: 384,
        sizeLabel: '~23 MB',
        description: 'Fast and lightweight. Good for general use.',
    },
    {
        id: 'bge-small-en-v1.5',
        name: 'BGE Small EN v1.5',
        huggingfaceId: 'Xenova/bge-small-en-v1.5',
        dimensions: 384,
        sizeLabel: '~33 MB',
        description: 'High quality English embeddings.',
    },
    {
        id: 'multilingual-e5-small',
        name: 'Multilingual E5 Small',
        huggingfaceId: 'Xenova/multilingual-e5-small',
        dimensions: 384,
        sizeLabel: '~118 MB',
        description: 'Multilingual support (100+ languages).',
    },
    {
        id: 'paraphrase-multilingual-MiniLM-L12-v2',
        name: 'Paraphrase Multilingual MiniLM',
        huggingfaceId: 'Xenova/paraphrase-multilingual-MiniLM-L12-v2',
        dimensions: 384,
        sizeLabel: '~118 MB',
        description: 'Good multilingual semantic similarity.',
    },
];

export interface DownloadProgress {
    status: 'idle' | 'downloading' | 'loading' | 'ready' | 'error';
    modelId: string | null;
    progress: number;
    file?: string;
    error?: string;
}

type ProgressListener = (progress: DownloadProgress) => void;

/**
 * Service for managing and running local embedding models.
 * Uses @huggingface/transformers for downloading, caching, and inference.
 */
export class LocalEmbeddingService {
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    private extractor: any = null;
    private loadedModelHfId: string | null = null;
    private cacheDir = '';
    private downloadProgress: DownloadProgress = { status: 'idle', modelId: null, progress: 0 };
    private listeners = new Set<ProgressListener>();
    private loadingPromise: Promise<void> | null = null;

    initialize(): void {
        this.cacheDir = path.join(app.getPath('userData'), 'embedding-models');
        fs.mkdirSync(this.cacheDir, { recursive: true });
        console.log(`[LocalEmbedding] Cache directory: ${this.cacheDir}`);
    }

    getCacheDir(): string {
        return this.cacheDir;
    }

    getProgress(): DownloadProgress {
        return { ...this.downloadProgress };
    }

    onProgress(listener: ProgressListener): () => void {
        this.listeners.add(listener);
        return () => this.listeners.delete(listener);
    }

    private updateProgress(update: Partial<DownloadProgress>): void {
        this.downloadProgress = { ...this.downloadProgress, ...update };
        for (const listener of this.listeners) {
            listener(this.downloadProgress);
        }
    }

    /**
     * Resolve a model ID (short or HuggingFace) to its info from the curated list.
     */
    resolveModel(idOrHfId: string): LocalModelInfo | undefined {
        return AVAILABLE_LOCAL_MODELS.find(m => m.id === idOrHfId || m.huggingfaceId === idOrHfId);
    }

    /**
     * Load a model into memory. Downloads if not cached.
     */
    async loadModel(modelIdOrHfId: string): Promise<void> {
        const info = this.resolveModel(modelIdOrHfId);
        const hfId = info?.huggingfaceId ?? modelIdOrHfId;

        // Already loaded
        if (this.loadedModelHfId === hfId && this.extractor) return;

        // If another load is in progress for the same model, wait for it
        if (this.loadingPromise && this.downloadProgress.modelId === hfId) {
            await this.loadingPromise;
            return;
        }

        this.loadingPromise = this._doLoadModel(hfId);
        try {
            await this.loadingPromise;
        } finally {
            this.loadingPromise = null;
        }
    }

    private async _doLoadModel(hfId: string): Promise<void> {
        this.updateProgress({ status: 'downloading', modelId: hfId, progress: 0, error: undefined });

        try {
            // Dynamic import to avoid loading the heavy library at app startup
            const { pipeline, env } = await import('@huggingface/transformers');

            env.cacheDir = this.cacheDir;

            // Track per-file progress to compute overall progress
            const fileProgress = new Map<string, number>();

            this.extractor = await pipeline('feature-extraction', hfId, {
                // eslint-disable-next-line @typescript-eslint/no-explicit-any
                progress_callback: (info: any) => {
                    if (info.status === 'progress' && info.file) {
                        fileProgress.set(info.file, info.progress ?? 0);
                        const values = [...fileProgress.values()];
                        const avg = values.reduce((a, b) => a + b, 0) / values.length;
                        this.updateProgress({ status: 'downloading', progress: Math.round(avg), file: info.file });
                    } else if (info.status === 'done') {
                        this.updateProgress({ status: 'loading', progress: 100 });
                    }
                },
            });

            this.loadedModelHfId = hfId;
            this.updateProgress({ status: 'ready', modelId: hfId, progress: 100 });
            console.log(`[LocalEmbedding] Model loaded: ${hfId}`);
        } catch (err: unknown) {
            this.extractor = null;
            this.loadedModelHfId = null;
            const message = err instanceof Error ? err.message : String(err);
            this.updateProgress({ status: 'error', error: message });
            console.error(`[LocalEmbedding] Failed to load model ${hfId}:`, err);
            throw err;
        }
    }

    /**
     * Generate an embedding for the given text using the currently-loaded (or specified) model.
     * Automatically loads the model if needed.
     */
    async generateEmbedding(text: string, modelIdOrHfId?: string): Promise<number[]> {
        const info = modelIdOrHfId ? this.resolveModel(modelIdOrHfId) : null;
        const hfId = info?.huggingfaceId ?? modelIdOrHfId ?? AVAILABLE_LOCAL_MODELS[0].huggingfaceId;

        if (!this.extractor || this.loadedModelHfId !== hfId) {
            await this.loadModel(hfId);
        }

        const output = await this.extractor!(text, { pooling: 'mean', normalize: true });
        return Array.from(output.data as Float32Array);
    }

    /**
     * Check if a model has been downloaded to the local cache.
     */
    isModelDownloaded(modelIdOrHfId: string): boolean {
        const info = this.resolveModel(modelIdOrHfId);
        const hfId = info?.huggingfaceId ?? modelIdOrHfId;

        // @huggingface/transformers caches models in directories named like "Xenova/all-MiniLM-L6-v2"
        // Try both directory naming conventions
        const directDir = path.join(this.cacheDir, hfId);
        const dashedDir = path.join(this.cacheDir, `models--${hfId.replace('/', '--')}`);

        return fs.existsSync(directDir) || fs.existsSync(dashedDir);
    }

    /**
     * Delete a downloaded model from the cache.
     */
    deleteModel(modelIdOrHfId: string): void {
        const info = this.resolveModel(modelIdOrHfId);
        const hfId = info?.huggingfaceId ?? modelIdOrHfId;

        // Unload if currently active
        if (this.loadedModelHfId === hfId) {
            this.extractor = null;
            this.loadedModelHfId = null;
            this.updateProgress({ status: 'idle', modelId: null, progress: 0 });
        }

        const directDir = path.join(this.cacheDir, hfId);
        const dashedDir = path.join(this.cacheDir, `models--${hfId.replace('/', '--')}`);

        for (const dir of [directDir, dashedDir]) {
            if (fs.existsSync(dir)) {
                fs.rmSync(dir, { recursive: true, force: true });
                console.log(`[LocalEmbedding] Deleted model cache: ${dir}`);
            }
        }
    }

    /**
     * Return the curated model list with download status.
     */
    getAvailableModels(): (LocalModelInfo & { downloaded: boolean })[] {
        return AVAILABLE_LOCAL_MODELS.map(m => ({
            ...m,
            downloaded: this.isModelDownloaded(m.id),
        }));
    }

    getLoadedModelId(): string | null {
        return this.loadedModelHfId;
    }

    isReady(): boolean {
        return this.extractor !== null;
    }
}

export const localEmbeddingService = new LocalEmbeddingService();
