/* eslint-disable @typescript-eslint/no-explicit-any */
import Database from 'better-sqlite3';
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

    // Try multiple possible paths
    const possiblePaths: string[] = [];

    if (app?.isPackaged) {
        // In packaged app, files are in app.asar.unpacked/node_modules/
        const resourcesPath = process.resourcesPath || path.dirname(app.getPath('exe'));
        possiblePaths.push(
            path.join(resourcesPath, 'app.asar.unpacked', 'node_modules', packageName, fileName),
            path.join(resourcesPath, 'app.asar.unpacked', 'node_modules', 'sqlite-vec', '..', packageName, fileName)
        );
    }

    // Development paths - use require.resolve to find the package
    try {
        const sqliteVecPath = _require.resolve('sqlite-vec');
        const nodeModulesPath = path.dirname(path.dirname(sqliteVecPath));
        possiblePaths.push(path.join(nodeModulesPath, packageName, fileName));
    } catch {
        // Ignore resolve errors
    }

    // Try each path
    for (const loadablePath of possiblePaths) {
        try {
            if (statSync(loadablePath, { throwIfNoEntry: false })) {
                console.log(`Found sqlite-vec extension at: ${loadablePath}`);
                return loadablePath;
            }
        } catch {
            // Continue to next path
        }
    }

    // Fall back to sqlite-vec's default loader (for dev environment)
    const sqliteVec = _require('sqlite-vec');
    if (typeof sqliteVec.getLoadablePath === 'function') {
        return sqliteVec.getLoadablePath();
    }

    throw new Error(`sqlite-vec extension not found. Tried paths: ${possiblePaths.join(', ')}`);
}

// Vector dimensions - OpenAI text-embedding-3-small uses 1536 dimensions
const EMBEDDING_DIMENSIONS = 1536;

export interface EmbeddingProvider {
    type: 'openai' | 'custom';
    apiKey: string;
    baseURL?: string;
    model?: string;
}

export interface MemorySearchOptions {
    limit?: number;
    threshold?: number; // Minimum similarity threshold (0-1)
    threadId?: string; // Filter by thread
    tags?: string[]; // Filter by tags
}

export interface AddMemoryOptions {
    threadId?: string;
    messageId?: string;
    metadata?: Partial<MemoryMetadata>;
}

export class MemoryService {
    private sqlite: Database.Database | null = null;
    private db: ReturnType<typeof drizzle> | null = null;
    private initialized = false;

    async initialize(sqlite: Database.Database): Promise<void> {
        if (this.initialized) return;

        this.sqlite = sqlite;
        this.db = drizzle(sqlite);

        try {
            // Load sqlite-vec extension using our custom path resolver
            const extensionPath = getSqliteVecLoadablePath();
            sqlite.loadExtension(extensionPath);
            console.log('sqlite-vec extension loaded successfully from:', extensionPath);

            // Create tables
            this.createTables();
            this.initialized = true;
            console.log('MemoryService initialized');
        } catch (err) {
            console.error('Error initializing MemoryService:', err);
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
                embedding FLOAT[${EMBEDDING_DIMENSIONS}]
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
        createIndexes.forEach(index => this.sqlite!.exec(index));

        console.log('Memory tables created');
    }

    // Generate embedding using OpenAI-compatible API
    async generateEmbedding(text: string, provider: EmbeddingProvider): Promise<number[]> {
        const baseURL = provider.baseURL || 'https://api.openai.com/v1';
        const model = provider.model || 'text-embedding-3-small';

        const response = await networkFetch(`${baseURL}/embeddings`, {
            method: 'POST',
            headers: {
                'Content-Type': 'application/json',
                Authorization: `Bearer ${provider.apiKey}`,
            },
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
            createdAt: now,
            updatedAt: now,
        };

        // Insert into memories table
        const result = this.db.insert(memories).values(newMemory).returning().get();

        // Insert embedding into vector table
        const embeddingJson = JSON.stringify(embedding);
        this.sqlite.exec(`
            INSERT INTO memory_embeddings (memory_id, embedding)
            VALUES ('${id}', '${embeddingJson}')
        `);

        return result;
    }

    // Search memories by semantic similarity
    async searchMemories(queryEmbedding: number[], options?: MemorySearchOptions): Promise<MemoryWithScore[]> {
        if (!this.db || !this.sqlite) {
            throw new Error('MemoryService not initialized');
        }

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
    getAllMemories(options?: { threadId?: string; limit?: number }): Memory[] {
        if (!this.db) {
            throw new Error('MemoryService not initialized');
        }

        let query = this.db.select().from(memories);

        if (options?.threadId) {
            query = query.where(eq(memories.threadId, options.threadId)) as any;
        }

        return query
            .orderBy(desc(memories.updatedAt))
            .limit(options?.limit || 100)
            .all();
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

// Format memories for injection into chat context
export function formatMemoriesForContext(memories: MemoryWithScore[]): string {
    if (memories.length === 0) return '';

    const memoryTexts = memories.map((m, i) => {
        const meta = m.metadata as MemoryMetadata;
        const tags = meta.tags?.length ? ` [${meta.tags.join(', ')}]` : '';
        const durabilityTag = meta.durability === 'temporary' ? ' (temporary)' : '';
        return `${i + 1}. ${m.content}${tags}${durabilityTag}`;
    });

    return `## Relevant Memories\nThe following are relevant memories from previous conversations:\n\n${memoryTexts.join('\n')}\n\nUse these memories to provide more personalized and contextual responses. Note: memories marked as "(temporary)" may be outdated - use them with appropriate caution.`;
}

// Type for parsed memory operation from LLM response
export type MemoryOperation = 'add' | 'delete';

export interface ParsedMemory {
    content: string;
    durability: 'permanent' | 'temporary';
    operation: MemoryOperation;
}

// Prompt for summarizing conversations and managing memories
export const MEMORY_SUMMARIZATION_PROMPT = `You are a memory management assistant. Your task is to:
1. Extract important information from the conversation that should be remembered
2. Identify any requests to forget/delete existing memories

## Memory Operations

### ADD - New memories to store

**Permanent memories** (long-term, unlikely to change):
- User's core preferences, habits, or personality traits
- Personal facts (name, occupation, location, family)
- Long-term goals and values
- Technical preferences and coding style
- Important decisions or principles

**Temporary memories** (short-term, may become outdated):
- Current projects or tasks being worked on
- Ongoing situations or temporary states
- Time-sensitive information
- Current focus or context that may change soon

### DELETE - Memories to remove

Detect when the user wants to forget/delete memories:
- "Forget that I...", "Delete the memory about...", "I don't want you to remember..."
- "That's no longer true", "I was wrong about...", "Please remove..."
- Corrections that invalidate previous information
- Explicit requests to clear certain memories

**IMPORTANT for DELETE**: The content field should be a specific description that would match the stored memory. Use distinctive keywords. For example:
- If user says "forget where I'm from", use "User is from" or "User's hometown" (NOT "User's location")
- If user says "forget my job", use "User works as" or "User's occupation"
- Be specific to maximize matching accuracy

## What to Extract (for ADD)

1. User preferences, habits, or personal information shared
2. Important decisions or conclusions reached
3. Specific facts, names, or details mentioned
4. User's goals, projects, or ongoing tasks
5. Any corrections or clarifications the user made

## Guidelines

- Prioritize permanent memories - they are more valuable for long-term use
- Include temporary memories when they provide useful context
- For DELETE operations, describe what memory should be removed (will be matched semantically)
- Be concise but include all relevant details
- If there's nothing to add or delete, respond with "NO_MEMORY"

## Response Format

Respond with a JSON array of memory operation objects, or ["NO_MEMORY"] if nothing to do.

Each object should have:
- "operation": either "add" or "delete"
- "content": the memory text (for add) or description of memory to delete (for delete)
- "durability": "permanent" or "temporary" (only required for "add" operation)

Example:
[
  {"operation": "add", "content": "User prefers TypeScript over JavaScript", "durability": "permanent"},
  {"operation": "add", "content": "User is currently working on the Alma project", "durability": "temporary"},
  {"operation": "delete", "content": "User's name is Mike"},
  {"operation": "add", "content": "User's name is John", "durability": "permanent"}
]`;

export const memoryService = new MemoryService();
