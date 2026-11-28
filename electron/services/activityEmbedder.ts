/**
 * Activity Embedder
 *
 * Backfills embeddings for OCR frames so we can do semantic search across
 * activity sessions. Uses the local (@huggingface/transformers) embedding
 * service so we don't pay per-frame API fees.
 */

import { localEmbeddingService, AVAILABLE_LOCAL_MODELS } from '../local-embedding-service';
import type { ActivityStore, ActivityOcrFrameRow } from './activityStore';

export interface EmbedderConfig {
    checkIntervalMs: number;
    batchSize: number;
    maxPerRun: number;
    modelId: string;
}

export const DEFAULT_EMBEDDER_CONFIG: EmbedderConfig = {
    checkIntervalMs: 5 * 60_000,
    batchSize: 4,
    maxPerRun: 32,
    // Default to multilingual model so Chinese / Japanese OCR is covered.
    modelId: 'multilingual-e5-small',
};

/** Re-check interval when a run is deferred because the user is actively using the app. */
const BUSY_RETRY_MS = 30_000;

// Contract tests: a pass every few ms, and a deterministic stand-in for the
// local model (nothing downloaded or loaded).
const testIntervalMs = () => Number(process.env.ALMA_TEST_ACTIVITY_EMBED_INTERVAL_MS) || 0;
const fakeModel = () => process.env.ALMA_TEST_LOCAL_EMBEDDING === 'fake';
function fakeEmbedding(text: string): number[] {
    const v: number[] = new Array(16).fill(0);
    const s = text.toLowerCase();
    for (let i = 0; i < s.length; i++) v[s.charCodeAt(i) % 16] += 1;
    const n = Math.sqrt(v.reduce((a, x) => a + x * x, 0)) || 1;
    return v.map(x => x / n);
}
const embed = (text: string, modelId: string): Promise<number[]> =>
    fakeModel() ? Promise.resolve(fakeEmbedding(text)) : localEmbeddingService.generateEmbedding(text, modelId);

export class ActivityEmbedder {
    private timer: NodeJS.Timeout | null = null;
    private stopped = true;
    private running = false;
    private loaded = false;

    constructor(
        private readonly store: ActivityStore,
        private readonly config: EmbedderConfig = DEFAULT_EMBEDDER_CONFIG,
        /** Optional: returns true while the user is actively interacting, so we
         *  defer model load + inference to keep the UI smooth. */
        private readonly isUserActive?: () => boolean
    ) {}

    start(): void {
        if (this.timer) return;
        // G24: the Go server keeps the schedule and runs a pass here only
        // when this process is up anyway (embed-pass), or before a search
        // (drain).
        if (process.env.ALMA_GO_ACTIVITY_RECORDER === '1') return;
        this.stopped = false;
        // First pass after a longer warmup so we do not load a local model while
        // the app is still opening or while the recorder is compiling helpers.
        this.scheduleNext(testIntervalMs() || Math.max(this.config.checkIntervalMs, 5 * 60_000));
    }

    /** G24: passes until no frame is left to embed (or a pass embeds none). */
    async drain(): Promise<{ embedded: number }> {
        let embedded = 0;
        for (;;) {
            while (this.running) await new Promise(r => setTimeout(r, 50));
            const pass = await this.runOnce();
            embedded += pass.embedded;
            if (pass.embedded === 0) return { embedded };
        }
    }

    stop(): void {
        this.stopped = true;
        if (this.timer) {
            clearTimeout(this.timer);
            this.timer = null;
        }
    }

    isModelLoaded(): boolean {
        // The service unloads idle models, so ask it rather than trusting the flag.
        return this.loaded && (fakeModel() || localEmbeddingService.isReady());
    }

    getModelInfo() {
        return AVAILABLE_LOCAL_MODELS.find(m => m.id === this.config.modelId) ?? null;
    }

    async runOnce(): Promise<{ embedded: number }> {
        if (this.running) return { embedded: 0 };
        this.running = true;
        let embedded = 0;
        try {
            const pending = this.store.listOcrPendingEmbedding(this.config.maxPerRun);
            if (pending.length === 0) return { embedded: 0 };
            await this.ensureModel();

            for (let i = 0; i < pending.length; i += this.config.batchSize) {
                const batch = pending.slice(i, i + this.config.batchSize);
                for (const frame of batch) {
                    try {
                        const vec = await embed(frame.text, this.config.modelId);
                        if (!vec || vec.length === 0) continue;
                        this.store.updateOcrEmbedding(frame.id, new Float32Array(vec), this.config.modelId);
                        embedded++;
                    } catch (err) {
                        // If a single frame fails, log and continue — often a transient tokenizer issue
                        console.error('[ActivityEmbedder] frame embedding failed:', frame.id, err);
                    }
                }
                // Yield between batches so local embedding backfill never owns
                // the main process for an extended stretch.
                await new Promise(r => setTimeout(r, 250));
            }
            if (embedded) console.log(`[ActivityEmbedder] embedded=${embedded} frames (model=${this.config.modelId})`);
        } finally {
            this.running = false;
        }
        return { embedded };
    }

    private scheduleNext(delayMs: number): void {
        this.timer = setTimeout(async () => {
            this.timer = null;
            if (this.stopped) return;
            // Defer while the user is actively interacting — embedding backfill
            // (esp. the first model load) must not compete with active use.
            if (this.isUserActive?.()) {
                this.scheduleNext(BUSY_RETRY_MS);
                return;
            }
            try {
                await this.runOnce();
            } catch (err) {
                console.error('[ActivityEmbedder] periodic error:', err);
            } finally {
                if (!this.stopped) this.scheduleNext(testIntervalMs() || this.config.checkIntervalMs);
            }
        }, delayMs);
    }

    private async ensureModel(): Promise<void> {
        // Always ask the service: it may have unloaded the model while idle,
        // and a resident model makes this a cheap LRU touch.
        try {
            if (fakeModel()) {
                this.loaded = true;
                return;
            }
            await localEmbeddingService.loadModel(this.config.modelId);
            this.loaded = true;
        } catch (err) {
            console.error('[ActivityEmbedder] model load failed:', err);
            throw err;
        }
    }

    async search(query: string, limit: number): Promise<Array<{ frame: ActivityOcrFrameRow; score: number }>> {
        if (!query.trim()) return [];
        await this.ensureModel();
        const queryVec = await embed(query, this.config.modelId);
        const q = new Float32Array(queryVec);

        // Load a large page of embedded frames — fine up to ~50k entries on a laptop
        const frames = this.store.listOcrWithEmbeddings(5000);
        const scored: Array<{ frame: ActivityOcrFrameRow; score: number }> = [];
        for (const f of frames) {
            if (!f.embedding || f.embedding.length !== q.length) continue;
            const s = cosineSimilarity(q, f.embedding);
            if (!Number.isFinite(s)) continue;
            scored.push({ frame: f, score: s });
        }
        scored.sort((a, b) => b.score - a.score);
        return scored.slice(0, Math.min(Math.max(limit, 1), 100));
    }
}

function cosineSimilarity(a: Float32Array, b: Float32Array): number {
    if (a.length !== b.length) return NaN;
    // When the embeddings come from the local service they're already
    // normalized (we pass normalize: true), but double-check.
    let dot = 0;
    let na = 0;
    let nb = 0;
    for (let i = 0; i < a.length; i++) {
        dot += a[i] * b[i];
        na += a[i] * a[i];
        nb += b[i] * b[i];
    }
    const denom = Math.sqrt(na) * Math.sqrt(nb);
    if (denom === 0) return 0;
    return dot / denom;
}
