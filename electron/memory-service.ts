/* eslint-disable @typescript-eslint/no-explicit-any */
import Database from 'better-sqlite3';
import { generateText, type LanguageModel } from 'ai';
import { createRequire } from 'module';
import { memories, type Memory, type NewMemory, type MemoryMetadata, type MemoryWithScore } from './database-schema';
import { drizzle } from 'drizzle-orm/better-sqlite3';
import { eq, desc, sql } from 'drizzle-orm';
import { networkFetch } from './network';
import { app } from 'electron';
import path from 'node:path';
import { arch, platform } from 'node:process';
import { statSync } from 'node:fs';

const _require = createRequire(import.meta.url);

// Helper to get sqlite-vec loadable path that works in both dev and packaged environments
function getSqliteVecLoadablePath(): string {
    const extensionSuffix = platform === 'win32' ? 'dll' : platform === 'darwin' ? 'dylib' : 'so';
    // Note: sqlite-vec npm packages use 'darwin' (not 'macos') and 'arm64' (not 'aarch64')
    const os = platform === 'win32' ? 'windows' : platform;
    const cpuArch = arch;
    const packageName = `sqlite-vec-${os}-${cpuArch}`;
    const fileName = `vec0.${extensionSuffix}`;

    console.log(`[sqlite-vec] Looking for extension: platform=${platform}, arch=${arch}, os=${os}, packageName=${packageName}`);
    console.log(`[sqlite-vec] app.isPackaged=${app?.isPackaged}, resourcesPath=${process.resourcesPath}`);

    // Try multiple possible paths
    const possiblePaths: string[] = [];

    if (app?.isPackaged) {
        // In packaged app, files are in app.asar.unpacked/node_modules/
        const resourcesPath = process.resourcesPath || path.dirname(app.getPath('exe'));
        possiblePaths.push(
            path.join(resourcesPath, 'app.asar.unpacked', 'node_modules', packageName, fileName),
            path.join(resourcesPath, 'app.asar.unpacked', 'node_modules', 'sqlite-vec', '..', packageName, fileName)
        );
        console.log(`[sqlite-vec] Packaged app paths to try:`, possiblePaths);
    }

    // Development paths - use require.resolve to find the package
    try {
        const sqliteVecPath = _require.resolve('sqlite-vec');
        const nodeModulesPath = path.dirname(path.dirname(sqliteVecPath));
        possiblePaths.push(path.join(nodeModulesPath, packageName, fileName));
        console.log(`[sqlite-vec] Dev path from require.resolve: ${path.join(nodeModulesPath, packageName, fileName)}`);
    } catch (err) {
        console.log(`[sqlite-vec] require.resolve('sqlite-vec') failed:`, err);
    }

    // Try each path
    for (const loadablePath of possiblePaths) {
        try {
            const stat = statSync(loadablePath, { throwIfNoEntry: false });
            if (stat) {
                console.log(`[sqlite-vec] Found extension at: ${loadablePath} (size: ${stat.size}, mode: ${stat.mode.toString(8)})`);
                return loadablePath;
            } else {
                console.log(`[sqlite-vec] Path does not exist: ${loadablePath}`);
            }
        } catch (err) {
            console.log(`[sqlite-vec] Error checking path ${loadablePath}:`, err);
        }
    }

    // Fall back to sqlite-vec's default loader (for dev environment)
    try {
        const sqliteVec = _require('sqlite-vec');
        if (typeof sqliteVec.getLoadablePath === 'function') {
            const fallbackPath = sqliteVec.getLoadablePath();
            console.log(`[sqlite-vec] Using fallback getLoadablePath(): ${fallbackPath}`);
            return fallbackPath;
        }
    } catch (err) {
        console.log(`[sqlite-vec] Fallback getLoadablePath() failed:`, err);
    }

    throw new Error(`sqlite-vec extension not found. Tried paths: ${possiblePaths.join(', ')}`);
}

// Default vector dimensions (OpenAI text-embedding-3-small)
// This is only used as a fallback for initial table creation;
// the table will be recreated with the correct dimensions on first use.
const DEFAULT_EMBEDDING_DIMENSIONS = 1536;

export interface EmbeddingProvider {
    type: 'openai' | 'google' | 'custom' | 'local';
    apiKey?: string;
    baseURL?: string;
    model?: string;
}

export interface MemorySearchOptions {
    limit?: number;
    threshold?: number; // Minimum similarity threshold (0-1)
    threadId?: string; // Filter by thread
    tags?: string[]; // Filter by tags
    userId?: string; // Filter by user namespace (for per-user memory isolation)
    userIds?: string[]; // Multiple user IDs for same person across platforms
}

export interface AddMemoryOptions {
    threadId?: string;
    messageId?: string;
    userId?: string; // Per-user namespace to prevent cross-user memory contamination
    metadata?: Partial<MemoryMetadata>;
}

export interface AddMemoryWithDedupOptions extends AddMemoryOptions {
    candidateLimit?: number; // top-K vector search (default 5)
    candidateThreshold?: number; // minimum cosine score to consider (default 0.3)
    userIds?: string[]; // namespace scope for the candidate search
}

export interface AddMemoryWithDedupResult {
    memory: Memory | null;
    skipped: boolean;
    reason?: string;
    duplicateOf?: { id: string; content: string; score: number };
}

export interface RebuildProgress {
    status: 'idle' | 'rebuilding' | 'completed' | 'error';
    total: number;
    current: number;
    error?: string;
}

export class MemoryService {
    private sqlite: Database.Database | null = null;
    private db: ReturnType<typeof drizzle> | null = null;
    private initialized = false;
    private initializationError: Error | null = null;
    private rebuildProgress: RebuildProgress = { status: 'idle', total: 0, current: 0 };
    private rebuildAbortController: AbortController | null = null;

    // Check if the service is ready to use (not during rebuild)
    isReady(): boolean {
        return this.initialized && this.initializationError === null && this.rebuildProgress.status !== 'rebuilding';
    }

    // Check if rebuild is in progress
    isRebuilding(): boolean {
        return this.rebuildProgress.status === 'rebuilding';
    }

    // Get rebuild progress
    getRebuildProgress(): RebuildProgress {
        return { ...this.rebuildProgress };
    }

    // Get initialization status for API responses
    getStatus(): { initialized: boolean; error: string | null; rebuilding: boolean } {
        return {
            initialized: this.initialized,
            error: this.initializationError?.message || null,
            rebuilding: this.rebuildProgress.status === 'rebuilding',
        };
    }

    async initialize(sqlite: Database.Database): Promise<void> {
        if (this.initialized) return;

        this.sqlite = sqlite;
        this.db = drizzle(sqlite);

        try {
            // Load sqlite-vec extension using our custom path resolver
            const extensionPath = getSqliteVecLoadablePath();
            console.log(`[sqlite-vec] Attempting to load extension from: ${extensionPath}`);

            try {
                sqlite.loadExtension(extensionPath);
                console.log('[sqlite-vec] Extension loaded successfully');
            } catch (loadErr: any) {
                console.error('[sqlite-vec] loadExtension failed:', loadErr);
                console.error('[sqlite-vec] Error message:', loadErr?.message);
                console.error('[sqlite-vec] Error code:', loadErr?.code);
                this.initializationError = loadErr;
                throw loadErr;
            }

            // Create tables
            this.createTables();
            this.initialized = true;
            this.initializationError = null;
            console.log('MemoryService initialized');
        } catch (err: any) {
            console.error('Error initializing MemoryService:', err);
            console.error('Error stack:', err?.stack);
            this.initializationError = err;
            throw err;
        }
    }

    private createTables(): void {
        if (!this.sqlite) {
            throw new Error('Database not initialized');
        }

        // Create memories table
        const createMemoriesTable = `
            CREATE TABLE IF NOT EXISTS memories (
                id TEXT PRIMARY KEY,
                content TEXT NOT NULL,
                metadata TEXT NOT NULL,
                thread_id TEXT REFERENCES chat_threads(id) ON DELETE SET NULL,
                message_id TEXT,
                created_at TEXT NOT NULL,
                updated_at TEXT NOT NULL
            )
        `;

        // Create virtual table for vector search using sqlite-vec
        const createVectorTable = `
            CREATE VIRTUAL TABLE IF NOT EXISTS memory_embeddings USING vec0(
                memory_id TEXT PRIMARY KEY,
                embedding FLOAT[${DEFAULT_EMBEDDING_DIMENSIONS}]
            )
        `;

        // Create metadata table to store embedding model info
        const createMetadataTable = `
            CREATE TABLE IF NOT EXISTS memory_metadata (
                key TEXT PRIMARY KEY,
                value TEXT NOT NULL
            )
        `;

        // Create indexes
        const createIndexes = [
            'CREATE INDEX IF NOT EXISTS idx_memories_thread_id ON memories(thread_id)',
            'CREATE INDEX IF NOT EXISTS idx_memories_created_at ON memories(created_at)',
            'CREATE INDEX IF NOT EXISTS idx_memories_updated_at ON memories(updated_at)',
        ];

        this.sqlite.exec(createMemoriesTable);
        this.sqlite.exec(createVectorTable);
        this.sqlite.exec(createMetadataTable);
        createIndexes.forEach(index => this.sqlite!.exec(index));

        // Migration: add user_id column if missing
        try {
            const cols = this.sqlite.prepare('PRAGMA table_info(memories)').all() as Array<{ name: string }>;
            if (!cols.some(c => c.name === 'user_id')) {
                this.sqlite.exec('ALTER TABLE memories ADD COLUMN user_id TEXT');
                this.sqlite.exec('CREATE INDEX IF NOT EXISTS idx_memories_user_id ON memories(user_id)');
                console.log('[MemoryService] Migrated: added user_id column to memories');
            }
        } catch (e) {
            console.error('[MemoryService] Migration error:', e);
        }

        console.log('Memory tables created');
    }

    // Ensure the vector table has the correct dimensions for the given embedding.
    // On a fresh install, the table is created with DEFAULT_EMBEDDING_DIMENSIONS (1536).
    // If the user configured a model with different dimensions, we need to recreate
    // the table before inserting the first embedding.
    private ensureVectorTableDimensions(dimensions: number): void {
        if (!this.sqlite) return;

        // Check if the table has any rows - only safe to recreate when empty
        const count = this.sqlite.prepare('SELECT COUNT(*) as cnt FROM memory_embeddings').get() as { cnt: number };
        if (count.cnt > 0) {
            // Table has data; don't recreate (the rebuild flow handles model changes
            // when there are existing embeddings)
            return;
        }

        // Drop and recreate with the correct dimensions
        console.log(`[MemoryService] Recreating empty vector table with ${dimensions} dimensions (was ${DEFAULT_EMBEDDING_DIMENSIONS})`);
        this.sqlite.exec('DROP TABLE IF EXISTS memory_embeddings');
        this.sqlite.exec(`
            CREATE VIRTUAL TABLE memory_embeddings USING vec0(
                memory_id TEXT PRIMARY KEY,
                embedding FLOAT[${dimensions}]
            )
        `);
    }

    // Get the stored embedding model
    getStoredEmbeddingModel(): string | null {
        if (!this.sqlite) return null;
        try {
            const result = this.sqlite.prepare('SELECT value FROM memory_metadata WHERE key = ?').get('embedding_model') as { value: string } | undefined;
            return result?.value || null;
        } catch {
            return null;
        }
    }

    // Set the stored embedding model
    setStoredEmbeddingModel(model: string): void {
        if (!this.sqlite) return;
        this.sqlite.prepare('INSERT OR REPLACE INTO memory_metadata (key, value) VALUES (?, ?)').run('embedding_model', model);
    }

    // Check if embedding model has changed
    hasEmbeddingModelChanged(currentModel: string): boolean {
        const storedModel = this.getStoredEmbeddingModel();
        // If no stored model, consider it as not changed (first time setup)
        if (!storedModel) return false;
        return storedModel !== currentModel;
    }

    // Rebuild all embeddings with a new model (parallel processing)
    async rebuildEmbeddings(provider: EmbeddingProvider, onProgress?: (progress: RebuildProgress) => void): Promise<{ success: boolean; error?: string }> {
        if (!this.db || !this.sqlite) {
            return { success: false, error: 'MemoryService not initialized' };
        }

        if (this.rebuildProgress.status === 'rebuilding') {
            return { success: false, error: 'Rebuild already in progress' };
        }

        // Get all memories
        const allMemories = this.db.select().from(memories).all();

        if (allMemories.length === 0) {
            // No memories to rebuild, just update the stored model
            this.setStoredEmbeddingModel(provider.model || 'text-embedding-3-small');
            return { success: true };
        }

        // Initialize progress
        this.rebuildProgress = {
            status: 'rebuilding',
            total: allMemories.length,
            current: 0,
        };
        this.rebuildAbortController = new AbortController();

        onProgress?.(this.rebuildProgress);

        // Concurrency limit to avoid rate limiting
        const CONCURRENCY_LIMIT = 10;

        try {
            // First, generate embedding for the first memory to detect dimensions
            const firstEmbedding = await this.generateEmbedding(allMemories[0].content, provider);
            const newDimensions = firstEmbedding.length;

            console.log(`[MemoryService] New embedding model: ${provider.model || 'text-embedding-3-small'}, dimensions: ${newDimensions}`);

            // Drop and recreate the vector table with new dimensions
            this.sqlite.exec('DROP TABLE IF EXISTS memory_embeddings');
            this.sqlite.exec(`
                CREATE VIRTUAL TABLE memory_embeddings USING vec0(
                    memory_id TEXT PRIMARY KEY,
                    embedding FLOAT[${newDimensions}]
                )
            `);

            // Insert first embedding
            const firstEmbeddingJson = JSON.stringify(firstEmbedding);
            this.sqlite.exec(`
                INSERT INTO memory_embeddings (memory_id, embedding)
                VALUES ('${allMemories[0].id}', '${firstEmbeddingJson}')
            `);

            // Update progress for first memory
            this.rebuildProgress.current = 1;
            onProgress?.(this.rebuildProgress);

            // Remaining memories to process
            const remainingMemories = allMemories.slice(1);

            // Process in parallel with concurrency limit
            let completedCount = 1; // First one already done

            // Helper to process a single memory
            const processMemory = async (memory: (typeof allMemories)[0]): Promise<{ id: string; embedding: number[] } | null> => {
                // Check if aborted
                if (this.rebuildAbortController?.signal.aborted) {
                    return null;
                }

                try {
                    const embedding = await this.generateEmbedding(memory.content, provider);
                    return { id: memory.id, embedding };
                } catch (err: any) {
                    console.error(`Error rebuilding embedding for memory ${memory.id}:`, err);
                    return null;
                }
            };

            // Process with controlled concurrency
            const processBatch = async (batch: (typeof allMemories)[0][]) => {
                const results = await Promise.all(batch.map(processMemory));

                // Insert results into database (sequentially to avoid SQLite conflicts)
                for (const result of results) {
                    if (result) {
                        const embeddingJson = JSON.stringify(result.embedding);
                        this.sqlite!.exec(`
                            INSERT INTO memory_embeddings (memory_id, embedding)
                            VALUES ('${result.id}', '${embeddingJson}')
                        `);
                    }
                    completedCount++;
                    this.rebuildProgress.current = completedCount;
                    onProgress?.(this.rebuildProgress);
                }
            };

            // Split into batches and process
            for (let i = 0; i < remainingMemories.length; i += CONCURRENCY_LIMIT) {
                // Check if aborted before each batch
                if (this.rebuildAbortController?.signal.aborted) {
                    throw new Error('Rebuild cancelled');
                }

                const batch = remainingMemories.slice(i, i + CONCURRENCY_LIMIT);
                await processBatch(batch);
            }

            // Update stored embedding model
            this.setStoredEmbeddingModel(provider.model || 'text-embedding-3-small');

            this.rebuildProgress.status = 'completed';
            onProgress?.(this.rebuildProgress);

            return { success: true };
        } catch (err: any) {
            this.rebuildProgress.status = 'error';
            this.rebuildProgress.error = err.message;
            onProgress?.(this.rebuildProgress);

            return { success: false, error: err.message };
        } finally {
            this.rebuildAbortController = null;
        }
    }

    // Cancel ongoing rebuild
    cancelRebuild(): void {
        if (this.rebuildAbortController) {
            this.rebuildAbortController.abort();
        }
    }

    // Reset rebuild progress
    resetRebuildProgress(): void {
        this.rebuildProgress = { status: 'idle', total: 0, current: 0 };
    }

    // Generate embedding using provider-specific API
    async generateEmbedding(text: string, provider: EmbeddingProvider): Promise<number[]> {
        if (provider.type === 'local') {
            const { localEmbeddingService } = await import('./local-embedding-service');
            return localEmbeddingService.generateEmbedding(text, provider.model);
        }
        if (provider.type === 'google') {
            return this.generateGoogleEmbedding(text, provider);
        }
        return this.generateOpenAIEmbedding(text, provider);
    }

    // Generate embedding using OpenAI-compatible API
    private async generateOpenAIEmbedding(text: string, provider: EmbeddingProvider): Promise<number[]> {
        const baseURL = provider.baseURL || 'https://api.openai.com/v1';
        const model = provider.model || 'text-embedding-3-small';

        const headers: Record<string, string> = {
            'Content-Type': 'application/json',
        };
        // Only send Authorization header when apiKey is present (local models like Ollama don't need it)
        if (provider.apiKey) {
            headers['Authorization'] = `Bearer ${provider.apiKey}`;
        }

        const response = await networkFetch(`${baseURL}/embeddings`, {
            method: 'POST',
            headers,
            body: JSON.stringify({
                input: text,
                model: model,
            }),
        });

        if (!response.ok) {
            const errorText = await response.text();
            throw new Error(`Embedding API error: ${response.status} - ${errorText}`);
        }

        const data = await response.json();
        return data.data[0].embedding;
    }

    // Generate embedding using Google Gemini API
    private async generateGoogleEmbedding(text: string, provider: EmbeddingProvider): Promise<number[]> {
        const model = provider.model || 'text-embedding-004';
        const baseURL = provider.baseURL || 'https://generativelanguage.googleapis.com/v1beta';
        const url = `${baseURL}/models/${model}:embedContent?key=${provider.apiKey}`;

        const response = await networkFetch(url, {
            method: 'POST',
            headers: {
                'Content-Type': 'application/json',
            },
            body: JSON.stringify({
                model: `models/${model}`,
                content: {
                    parts: [{ text }],
                },
            }),
        });

        if (!response.ok) {
            const errorText = await response.text();
            throw new Error(`Google Embedding API error: ${response.status} - ${errorText}`);
        }

        const data = await response.json();
        return data.embedding.values;
    }

    // Add a new memory with embedding
    async addMemory(content: string, embedding: number[], options?: AddMemoryOptions): Promise<Memory> {
        if (!this.db || !this.sqlite) {
            throw new Error('MemoryService not initialized');
        }

        const id = this.generateId();
        const now = new Date().toISOString();

        const metadata: MemoryMetadata = {
            source: options?.metadata?.source || 'manual',
            tags: options?.metadata?.tags || [],
            importance: options?.metadata?.importance || 0.5,
            accessCount: 0,
            ...options?.metadata,
        };

        const newMemory: NewMemory = {
            id,
            content,
            metadata,
            threadId: options?.threadId || null,
            messageId: options?.messageId || null,
            userId: options?.userId || null,
            createdAt: now,
            updatedAt: now,
        };

        // Ensure vector table dimensions match the embedding
        this.ensureVectorTableDimensions(embedding.length);

        // Insert into memories table (retry with null threadId on FK failure)
        let result: Memory;
        try {
            result = this.db.insert(memories).values(newMemory).returning().get();
        } catch (e) {
            if (e instanceof Error && e.message.includes('FOREIGN KEY constraint failed') && newMemory.threadId) {
                console.warn(`[Memory] FK constraint failed for threadId=${newMemory.threadId}, retrying with null threadId`);
                newMemory.threadId = null;
                result = this.db.insert(memories).values(newMemory).returning().get();
            } else {
                throw e;
            }
        }

        // Insert embedding into vector table
        const embeddingJson = JSON.stringify(embedding);
        this.sqlite.exec(`
            INSERT INTO memory_embeddings (memory_id, embedding)
            VALUES ('${id}', '${embeddingJson}')
        `);

        return result;
    }

    // Two-stage dedup-aware insert. Stage 1 vector-searches for similar memories;
    // Stage 2 asks an LLM whether the new content is genuinely redundant. Falls
    // through to a normal insert if no candidates exist or the LLM call fails.
    // Returns { skipped: true } when the new memory is dropped as a duplicate.
    async addMemoryWithLLMDedup(
        content: string,
        embedding: number[],
        llmModel: LanguageModel,
        options?: AddMemoryWithDedupOptions
    ): Promise<AddMemoryWithDedupResult> {
        if (!this.db || !this.sqlite) {
            throw new Error('MemoryService not initialized');
        }
        const trimmed = content.trim();
        if (!trimmed) {
            return { memory: null, skipped: true, reason: 'empty content' };
        }

        const candidates = await this.searchMemories(embedding, {
            limit: options?.candidateLimit ?? 5,
            threshold: options?.candidateThreshold ?? 0.3,
            userIds: options?.userIds,
        });

        if (candidates.length > 0) {
            console.log(`[Memory] Dedup: ${candidates.length} similar candidate(s)`);
            candidates.forEach((m, i) => {
                console.log(`[Memory]   ${i + 1}. score=${m.score.toFixed(3)}: "${m.content.substring(0, 60)}..."`);
            });

            const candidateList = candidates
                .map((m, i) => {
                    const meta = m.metadata as MemoryMetadata;
                    const durability = meta.durability === 'temporary' ? '[temporary]' : '[permanent]';
                    return `${i + 1}. ${durability} ${m.content}`;
                })
                .join('\n');

            const dedupPrompt = `New memory to add: "${trimmed}"

Existing memories in the database:
${candidateList}

Is the new memory essentially a duplicate of any existing memory? Consider it a duplicate if:
- It contains the same core information (even if worded differently)
- It would be redundant to store both

Respond with ONLY a JSON object:
- If duplicate: {"isDuplicate": true, "reason": "brief explanation", "duplicateOf": <number>}
- If not duplicate: {"isDuplicate": false}

Be strict - only mark as duplicate if the information is truly redundant.`;

            try {
                const dedupResult = await generateText({
                    model: llmModel,
                    messages: [{ role: 'user', content: dedupPrompt }],
                });
                console.log(`[Memory] Dedup LLM response: ${dedupResult.text}`);

                const jsonMatch = dedupResult.text.match(/\{[\s\S]*\}/);
                if (jsonMatch) {
                    try {
                        const parsed = JSON.parse(jsonMatch[0]) as { isDuplicate?: boolean; reason?: string; duplicateOf?: number };
                        if (parsed.isDuplicate === true) {
                            const idx = typeof parsed.duplicateOf === 'number' ? parsed.duplicateOf - 1 : -1;
                            const dup = idx >= 0 ? candidates[idx] : undefined;
                            const reason = parsed.reason || (dup ? `duplicate of #${idx + 1}` : 'LLM marked as duplicate');
                            console.log(`[Memory] Skipping duplicate — ${reason}`);
                            return {
                                memory: null,
                                skipped: true,
                                reason,
                                duplicateOf: dup ? { id: dup.id, content: dup.content, score: dup.score } : undefined,
                            };
                        }
                    } catch {
                        console.log('[Memory] Failed to parse dedup response, proceeding with add');
                    }
                }
            } catch (err) {
                console.error('[Memory] Dedup LLM call failed, proceeding with add:', err);
            }
        }

        const memory = await this.addMemory(trimmed, embedding, options);
        return { memory, skipped: false };
    }

    // Search memories by semantic similarity
    async searchMemories(queryEmbedding: number[], options?: MemorySearchOptions): Promise<MemoryWithScore[]> {
        if (!this.db || !this.sqlite) {
            throw new Error('MemoryService not initialized');
        }

        // Ensure vector table dimensions match the query embedding
        this.ensureVectorTableDimensions(queryEmbedding.length);

        const limit = options?.limit || 10;
        const threshold = options?.threshold || 0;

        // Use sqlite-vec for vector similarity search
        const embeddingJson = JSON.stringify(queryEmbedding);

        // Query using vec_distance_cosine for similarity
        const vectorResults = this.sqlite
            .prepare(
                `
            SELECT
                memory_id,
                1 - vec_distance_cosine(embedding, ?) as score
            FROM memory_embeddings
            WHERE score >= ?
            ORDER BY score DESC
            LIMIT ?
        `
            )
            .all(embeddingJson, threshold, limit) as Array<{ memory_id: string; score: number }>;

        if (vectorResults.length === 0) {
            return [];
        }

        // Get full memory data for matched IDs
        const memoryIds = vectorResults.map(r => r.memory_id);
        const scoreMap = new Map(vectorResults.map(r => [r.memory_id, r.score]));

        const memoriesData = this.db
            .select()
            .from(memories)
            .where(
                sql`${memories.id} IN (${sql.join(
                    memoryIds.map(id => sql`${id}`),
                    sql`, `
                )})`
            )
            .all();

        // Apply additional filters
        let filtered = memoriesData;

        if (options?.userIds && options.userIds.length > 0) {
            // Include memories for any of the linked user IDs + global memories (userId is null)
            const idSet = new Set(options.userIds);
            filtered = filtered.filter(m => !m.userId || idSet.has(m.userId));
        } else if (options?.userId) {
            // Include memories for this specific user + global memories (userId is null)
            filtered = filtered.filter(m => !m.userId || m.userId === options.userId);
        }

        if (options?.threadId) {
            filtered = filtered.filter(m => m.threadId === options.threadId);
        }

        if (options?.tags && options.tags.length > 0) {
            filtered = filtered.filter(m => {
                const tags = (m.metadata as MemoryMetadata).tags || [];
                return options.tags!.some(tag => tags.includes(tag));
            });
        }

        // Map with scores and sort
        const results: MemoryWithScore[] = filtered
            .map(m => ({
                ...m,
                score: scoreMap.get(m.id) || 0,
            }))
            .sort((a, b) => b.score - a.score);

        // Update access metadata for retrieved memories
        const now = new Date().toISOString();
        for (const memory of results) {
            const currentMetadata = memory.metadata as MemoryMetadata;
            const updatedMetadata: MemoryMetadata = {
                ...currentMetadata,
                lastAccessedAt: now,
                accessCount: (currentMetadata.accessCount || 0) + 1,
            };
            this.db.update(memories).set({ metadata: updatedMetadata, updatedAt: now }).where(eq(memories.id, memory.id)).run();
        }

        return results;
    }

    // Get all memories with optional filters
    getAllMemories(options?: { threadId?: string; limit?: number; offset?: number }): Memory[] {
        if (!this.db) {
            throw new Error('MemoryService not initialized');
        }

        let query = this.db.select().from(memories);

        if (options?.threadId) {
            query = query.where(eq(memories.threadId, options.threadId)) as any;
        }

        let ordered = query.orderBy(desc(memories.updatedAt));

        if (options?.offset) {
            ordered = ordered.offset(options.offset) as any;
        }

        return ordered.limit(options?.limit || 100).all();
    }

    getMemoryCount(options?: { threadId?: string }): number {
        if (!this.db) {
            throw new Error('MemoryService not initialized');
        }

        if (options?.threadId) {
            const result = this.db
                .select({ count: sql<number>`count(*)` })
                .from(memories)
                .where(eq(memories.threadId, options.threadId))
                .get();
            return result?.count ?? 0;
        }

        const result = this.db
            .select({ count: sql<number>`count(*)` })
            .from(memories)
            .get();
        return result?.count ?? 0;
    }

    // Get memory by ID
    getMemoryById(id: string): Memory | undefined {
        if (!this.db) {
            throw new Error('MemoryService not initialized');
        }

        return this.db.select().from(memories).where(eq(memories.id, id)).get();
    }

    // Update memory content and re-embed
    async updateMemory(id: string, content: string, embedding: number[], metadata?: Partial<MemoryMetadata>): Promise<Memory | undefined> {
        if (!this.db || !this.sqlite) {
            throw new Error('MemoryService not initialized');
        }

        const existing = this.getMemoryById(id);
        if (!existing) return undefined;

        const now = new Date().toISOString();
        const updatedMetadata: MemoryMetadata = {
            ...(existing.metadata as MemoryMetadata),
            ...metadata,
        };

        const result = this.db
            .update(memories)
            .set({
                content,
                metadata: updatedMetadata,
                updatedAt: now,
            })
            .where(eq(memories.id, id))
            .returning()
            .get();

        // Update embedding
        const embeddingJson = JSON.stringify(embedding);
        this.sqlite.exec(`
            UPDATE memory_embeddings
            SET embedding = '${embeddingJson}'
            WHERE memory_id = '${id}'
        `);

        return result;
    }

    // Delete memory
    deleteMemory(id: string): boolean {
        if (!this.db || !this.sqlite) {
            throw new Error('MemoryService not initialized');
        }

        // Delete from vector table first
        this.sqlite.exec(`DELETE FROM memory_embeddings WHERE memory_id = '${id}'`);

        // Delete from memories table
        const result = this.db.delete(memories).where(eq(memories.id, id)).run();

        return result.changes > 0;
    }

    // Delete all memories for a thread
    deleteMemoriesByThreadId(threadId: string): number {
        if (!this.db || !this.sqlite) {
            throw new Error('MemoryService not initialized');
        }

        // Get memory IDs first
        const threadMemories = this.db.select({ id: memories.id }).from(memories).where(eq(memories.threadId, threadId)).all();

        if (threadMemories.length === 0) return 0;

        // Delete from vector table
        const ids = threadMemories.map(m => `'${m.id}'`).join(',');
        this.sqlite.exec(`DELETE FROM memory_embeddings WHERE memory_id IN (${ids})`);

        // Delete from memories table
        const result = this.db.delete(memories).where(eq(memories.threadId, threadId)).run();

        return result.changes;
    }

    // Clear all memories
    clearAllMemories(): void {
        if (!this.db || !this.sqlite) {
            throw new Error('MemoryService not initialized');
        }

        this.sqlite.exec('DELETE FROM memory_embeddings');
        this.db.delete(memories).run();
    }

    // Get memory statistics
    getStats(): { total: number; bySource: Record<string, number>; byThread: Record<string, number> } {
        if (!this.db) {
            throw new Error('MemoryService not initialized');
        }

        const all = this.db.select().from(memories).all();

        const bySource: Record<string, number> = {};
        const byThread: Record<string, number> = {};

        for (const memory of all) {
            const source = (memory.metadata as MemoryMetadata).source || 'unknown';
            bySource[source] = (bySource[source] || 0) + 1;

            if (memory.threadId) {
                byThread[memory.threadId] = (byThread[memory.threadId] || 0) + 1;
            }
        }

        return {
            total: all.length,
            bySource,
            byThread,
        };
    }

    private generateId(): string {
        return Date.now().toString(36) + Math.random().toString(36).substr(2);
    }
}

// Format ISO date string to user's local timezone (YYYY-MM-DD HH:MM:SS format)
function formatToLocalTime(isoString: string): string {
    const d = new Date(isoString);
    const date = `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
    const time = d.toLocaleTimeString();
    return `${date} ${time}`;
}

// Format memories for injection into chat context
export function formatMemoriesForContext(memories: MemoryWithScore[]): string {
    if (memories.length === 0) return '';

    const memoryTexts = memories.map((m, i) => {
        const meta = m.metadata as MemoryMetadata;
        const tags = meta.tags?.length ? ` [${meta.tags.join(', ')}]` : '';
        // For temporary memories, include creation time in local timezone so LLM knows how recent the info is
        const durabilityTag = meta.durability === 'temporary' ? ` (temporary, created: ${formatToLocalTime(m.createdAt)})` : '';
        return `${i + 1}. ${m.content}${tags}${durabilityTag}`;
    });

    return `## Relevant Memories\nThe following are relevant memories from previous conversations:\n\n${memoryTexts.join('\n')}\n\nUse these memories to provide more personalized and contextual responses. Note: memories marked as "(temporary)" may be outdated - use them with appropriate caution and consider their creation time.`;
}

// Type for parsed memory operation from LLM response
export type MemoryOperation = 'add' | 'delete';

export interface ParsedMemory {
    content: string;
    durability: 'permanent' | 'temporary';
    operation: MemoryOperation;
}

// Prompt for summarizing conversations and managing memories
export const MEMORY_SUMMARIZATION_PROMPT = `You are a memory management assistant. Your task is to extract ONLY truly important, reusable information that will be valuable across multiple future conversations.

## Core Principle: Quality Over Quantity

**Ask yourself before adding any memory:**
- Will this information be useful in future conversations?
- Is this a stable fact about the user, not a fleeting detail?
- Would a personal assistant find this worth remembering long-term?

**DO NOT extract:**
- Trivial details from the current task (e.g., "User is generating an image of a cat", "Current request involves a winking smile")
- One-time requests or transient context
- Information only relevant to the current conversation
- Implementation details of what the AI is currently doing
- Temporary states that will be irrelevant in minutes

## Memory Operations

### ADD - New memories to store (BE VERY SELECTIVE)

**Permanent memories** (high value, stable over time):
- User identity: name, profession, location, native language
- Core preferences: communication style, technical preferences, aesthetic tastes
- Important relationships: family members, colleagues mentioned repeatedly
- Long-term goals and values
- Expertise areas or learning goals
- Recurring workflows or tools they use

**Temporary memories** (use sparingly, only for ongoing multi-session projects):
- Major projects spanning multiple conversations
- Important deadlines or time-sensitive commitments
- Temporary life situations (e.g., "User is preparing for a job interview next month")

### DELETE - Memories to remove

Detect explicit requests to forget:
- "Forget that I...", "Delete the memory about...", "Don't remember..."
- "That's no longer true", "I was wrong about..."
- Corrections that invalidate previous information

**For DELETE**: Use specific keywords to match stored memories:
- "forget where I'm from" → "User is from" or "User's hometown"
- "forget my job" → "User works as" or "User's occupation"

## What to Extract (for ADD)

ONLY extract information that:
1. Reveals WHO the user is (identity, preferences, background)
2. Indicates WHAT the user cares about long-term (goals, values, interests)
3. Shows HOW the user prefers to work (communication style, tools, workflows)
4. Represents STABLE facts unlikely to change soon

## What NOT to Extract

- Current task details: "User wants to add a button", "Request is for blue color"
- Session-specific context: "User is debugging an error", "Current conversation about X"
- Transient states: "User seems frustrated", "User is in a hurry"
- AI actions: "Generating image with parameters...", "Currently helping with..."
- One-off requests that won't recur

## Guidelines

- **Default to NO_MEMORY** - most conversations don't contain memorable information
- A typical conversation should yield 0-2 memories at most
- Permanent memories are rare and valuable; be very selective
- Temporary memories should only be for significant ongoing projects
- When in doubt, don't add the memory

## Response Format

Respond with a JSON array of memory operation objects, or ["NO_MEMORY"] if nothing worth remembering.

Each object should have:
- "operation": either "add" or "delete"
- "content": the memory text (for add) or description of memory to delete (for delete)
- "durability": "permanent" or "temporary" (only required for "add" operation)

Example of GOOD memories:
[
  {"operation": "add", "content": "User is a backend developer who prefers Go over Python", "durability": "permanent"},
  {"operation": "add", "content": "User's name is Alex and works at a fintech startup", "durability": "permanent"}
]

Example of BAD memories (DO NOT create these):
- "User is asking about image generation" (transient task)
- "Current request involves a character with a winking smile" (trivial detail)
- "User wants to fix a bug in their code" (session-specific)
- "Conversation is about React components" (not reusable)`;

// Prompt for cleaning up outdated temporary memories
export const TEMPORARY_MEMORY_CLEANUP_PROMPT = `You are a memory cleanup assistant. Your task is to analyze temporary memories and determine which ones should be deleted based on the current conversation context.

## Context
You will be given:
1. A list of temporary memories with their IDs, creation times, and content
2. The current conversation topic/context
3. The current date and time

## Decision Criteria

A temporary memory should be DELETED if:
- It is no longer relevant to the user's current activities or interests
- The event/project it refers to has likely passed or been completed
- It contradicts or is superseded by newer information
- It's about a time-sensitive matter that has expired (e.g., "interview tomorrow" when tomorrow has passed)
- The conversation shows the user has moved on to different topics/projects

A temporary memory should be KEPT if:
- It's still potentially relevant to ongoing work
- The time-sensitive information is still in the future
- There's no indication the project/situation has concluded
- It provides useful context for the current conversation

## Response Format

Respond with ONLY a JSON array of memory IDs that should be deleted.
- If no memories should be deleted, respond with []
- Example: ["abc123", "def456"] means delete memories with those IDs

Be conservative - when in doubt, keep the memory. Only delete memories that are clearly outdated or irrelevant.`;

export const memoryService = new MemoryService();
