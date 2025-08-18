import Database from 'better-sqlite3';
import path from 'path';
import { app } from 'electron';
import { createRequire } from 'module';
import { drizzle } from 'drizzle-orm/better-sqlite3';
import { eq, desc, asc } from 'drizzle-orm';
import {
    chatThreads,
    chatMessages,
    appSettings,
    providers,
    type ChatThread,
    type NewChatThread,
    type ChatMessage,
    type NewChatMessage,
    type ChatThreadWithMessages,
    type AppSettings,
    type NewAppSettings,
    type Provider,
    type NewProvider,
    ChatMessageMetadata,
} from './database-schema';
import { UIMessage } from 'ai';

const require = createRequire(import.meta.url);
const DatabaseConstructor = require('better-sqlite3');

// Re-export types for backward compatibility
export type { ChatThread, ChatMessage, ChatThreadWithMessages, Provider };

export class DatabaseService {
    private sqlite: Database.Database | null = null;
    private db: ReturnType<typeof drizzle> | null = null;
    private dbPath: string;

    constructor() {
        const userDataPath = app?.getPath ? app.getPath('userData') : process.cwd();
        this.dbPath = path.join(userDataPath, 'chat_threads.db');
    }

    async initialize(): Promise<void> {
        try {
            console.log('Connecting to SQLite database at:', this.dbPath);
            const sqlite = new DatabaseConstructor(this.dbPath);
            this.sqlite = sqlite;
            this.db = drizzle(sqlite);
            console.log('Connected to SQLite database at:', this.dbPath);
            this.createTables();
        } catch (err) {
            console.error('Error opening database:', err);
            throw err;
        }
    }

    private createTables(): void {
        if (!this.sqlite) {
            throw new Error('Database not initialized');
        }

        const createThreadsTable = `
            CREATE TABLE IF NOT EXISTS chat_threads (
                id TEXT PRIMARY KEY,
                title TEXT NOT NULL,
                model TEXT,
                is_generating BOOLEAN DEFAULT FALSE,
                metadata TEXT NOT NULL,
                created_at TEXT NOT NULL,
                updated_at TEXT NOT NULL
            )
        `;

        const createMessagesTable = `
            CREATE TABLE IF NOT EXISTS chat_messages (
                id TEXT PRIMARY KEY,
                thread_id TEXT NOT NULL,
                message TEXT NOT NULL,
                timestamp TEXT NOT NULL,
                metadata TEXT NOT NULL,
                created_at TEXT NOT NULL,
                updated_at TEXT NOT NULL,
                FOREIGN KEY (thread_id) REFERENCES chat_threads(id) ON DELETE CASCADE
            )
        `;

        const createSettingsTable = `
            CREATE TABLE IF NOT EXISTS app_settings (
                id TEXT PRIMARY KEY DEFAULT 'default',
                settings_data TEXT NOT NULL,
                created_at TEXT NOT NULL,
                updated_at TEXT NOT NULL
            )
        `;

        const createProvidersTable = `
            CREATE TABLE IF NOT EXISTS providers (
                id TEXT PRIMARY KEY,
                name TEXT NOT NULL,
                type TEXT NOT NULL CHECK (type IN ('openai', 'anthropic', 'google', 'openrouter', 'custom')),
                api_key TEXT NOT NULL,
                models TEXT NOT NULL,
                base_url TEXT,
                enabled BOOLEAN NOT NULL DEFAULT 1,
                created_at TEXT NOT NULL,
                updated_at TEXT NOT NULL
            )
        `;

        const createIndexes = [
            'CREATE INDEX IF NOT EXISTS idx_messages_thread_id ON chat_messages(thread_id)',
            'CREATE INDEX IF NOT EXISTS idx_messages_timestamp ON chat_messages(timestamp)',
            'CREATE INDEX IF NOT EXISTS idx_threads_updated_at ON chat_threads(updated_at)',
            'CREATE INDEX IF NOT EXISTS idx_providers_type ON providers(type)',
            'CREATE INDEX IF NOT EXISTS idx_providers_enabled ON providers(enabled)',
        ];

        this.sqlite.exec(createThreadsTable);
        this.sqlite.exec(createMessagesTable);
        this.sqlite.exec(createSettingsTable);
        this.sqlite.exec(createProvidersTable);
        createIndexes.forEach(index => this.sqlite!.exec(index));
    }

    // Chat Threads CRUD
    getAllThreads(): ChatThread[] {
        if (!this.db) {
            throw new Error('Database not initialized');
        }

        return this.db.select().from(chatThreads).orderBy(desc(chatThreads.updatedAt)).all();
    }

    getThreadById(id: string): ChatThread | undefined {
        if (!this.db) {
            throw new Error('Database not initialized');
        }

        const result = this.db.select().from(chatThreads).where(eq(chatThreads.id, id)).get();
        return result;
    }

    getMessageById(id: string): ChatMessage | undefined {
        if (!this.db) {
            throw new Error('Database not initialized');
        }

        const result = this.db.select().from(chatMessages).where(eq(chatMessages.id, id)).get();
        return result;
    }

    getThreadWithMessages(id: string): ChatThreadWithMessages | undefined {
        if (!this.db) {
            throw new Error('Database not initialized');
        }

        const result = this.db
            .select()
            .from(chatThreads)
            .leftJoin(chatMessages, eq(chatThreads.id, chatMessages.threadId))
            .where(eq(chatThreads.id, id))
            .orderBy(asc(chatMessages.timestamp))
            .all();

        if (result.length === 0) return undefined;

        const thread = result[0].chat_threads;
        const messages = result.map(row => row.chat_messages).filter((msg): msg is ChatMessage => msg !== null);

        return {
            ...thread,
            messages,
        };
    }

    createThread(title: string, model?: string): ChatThread {
        if (!this.db) {
            throw new Error('Database not initialized');
        }

        const id = this.generateId();
        const now = new Date().toISOString();

        const newThread: NewChatThread = {
            id,
            title,
            model: model || null,
            isGenerating: false,
            metadata: {},
            createdAt: now,
            updatedAt: now,
        };

        const result = this.db.insert(chatThreads).values(newThread).returning().get();
        return result;
    }

    updateThread(id: string, updates: Partial<Omit<ChatThread, 'id' | 'createdAt'>>): ChatThread | undefined {
        if (!this.db) {
            throw new Error('Database not initialized');
        }

        const now = new Date().toISOString();
        const updateData: Partial<NewChatThread> = {
            ...updates,
            updatedAt: now,
        };

        const result = this.db.update(chatThreads).set(updateData).where(eq(chatThreads.id, id)).returning().get();

        return result;
    }

    deleteThread(id: string): boolean {
        if (!this.db) {
            throw new Error('Database not initialized');
        }

        // Delete messages first (cascade should handle this, but let's be explicit)
        this.db.delete(chatMessages).where(eq(chatMessages.threadId, id)).run();

        // Then delete the thread
        const result = this.db.delete(chatThreads).where(eq(chatThreads.id, id)).run();

        return result.changes > 0;
    }

    // Chat Messages CRUD
    getMessagesByThreadId(threadId: string): ChatMessage[] {
        if (!this.db) {
            throw new Error('Database not initialized');
        }

        return this.db.select().from(chatMessages).where(eq(chatMessages.threadId, threadId)).orderBy(asc(chatMessages.timestamp)).all();
    }

    addMessage(threadId: string, uiMesssage: UIMessage): [ChatMessage, boolean] {
        if (!this.db) {
            throw new Error('Database not initialized');
        }

        const messageId = `${threadId}--${uiMesssage.id}`;
        const message = this.getMessageById(messageId);

        if (message) {
            this.db.update(chatMessages).set({ message: uiMesssage }).where(eq(chatMessages.id, messageId)).run();
            message.message = uiMesssage;
            return [message, true];
        }

        const newMessage: NewChatMessage = {
            id: messageId,
            threadId,
            message: uiMesssage,
            timestamp: new Date().toISOString(),
            metadata: {},
            createdAt: new Date().toISOString(),
            updatedAt: new Date().toISOString(),
        };

        const result = this.db.insert(chatMessages).values(newMessage).returning().get();

        // Update thread's updated_at timestamp
        this.db.update(chatThreads).set({ updatedAt: new Date().toISOString() }).where(eq(chatThreads.id, threadId)).run();

        return [result, false];
    }

    addTextMessage(threadId: string, role: 'user' | 'assistant', content: string): ChatMessage {
        if (!this.db) {
            throw new Error('Database not initialized');
        }

        const uiMessage: UIMessage = {
            id: this.generateId(),
            role,
            parts: [{ type: 'text', text: content }],
        };

        return this.addMessage(threadId, uiMessage)[0];
    }

    updateMessageMetadata(messageId: string, metadata: ChatMessageMetadata): ChatMessage | undefined {
        if (!this.db) {
            throw new Error('Database not initialized');
        }

        const now = new Date().toISOString();

        const result = this.db.update(chatMessages).set({ metadata, updatedAt: now }).where(eq(chatMessages.id, messageId)).returning().get();
        if (!result) {
            return undefined;
        }

        return result;
    }

    deleteMessage(messageId: string): boolean {
        if (!this.db) {
            throw new Error('Database not initialized');
        }

        // First get the message to know which thread to update
        const message = this.db.select({ threadId: chatMessages.threadId }).from(chatMessages).where(eq(chatMessages.id, messageId)).get();

        if (!message) {
            return false;
        }

        // Delete the message
        const result = this.db.delete(chatMessages).where(eq(chatMessages.id, messageId)).run();

        if (result.changes > 0) {
            // Update thread's updated_at timestamp
            this.db.update(chatThreads).set({ updatedAt: new Date().toISOString() }).where(eq(chatThreads.id, message.threadId)).run();
            return true;
        }

        return false;
    }

    // Providers CRUD
    getAllProviders(): Provider[] {
        if (!this.db) {
            throw new Error('Database not initialized');
        }

        return this.db.select().from(providers).orderBy(desc(providers.createdAt)).all();
    }

    getProviderById(id: string): Provider | undefined {
        if (!this.db) {
            throw new Error('Database not initialized');
        }

        const result = this.db.select().from(providers).where(eq(providers.id, id)).get();
        if (!result) return undefined;

        return result;
    }

    getEnabledProviders(): Provider[] {
        if (!this.db) {
            throw new Error('Database not initialized');
        }

        return this.db.select().from(providers).where(eq(providers.enabled, true)).orderBy(desc(providers.createdAt)).all();
    }

    createProvider(name: string, type: 'openai' | 'anthropic' | 'google' | 'custom', apiKey: string, baseURL?: string): Provider {
        if (!this.db) {
            throw new Error('Database not initialized');
        }

        const id = this.generateId();
        const now = new Date().toISOString();

        const newProvider: NewProvider = {
            id,
            name,
            type,
            apiKey,
            models: [],
            baseURL: baseURL || null,
            enabled: true,
            createdAt: now,
            updatedAt: now,
        };

        const result = this.db.insert(providers).values(newProvider).returning().get();
        return result;
    }

    updateProvider(id: string, updates: Partial<Omit<Provider, 'id' | 'createdAt'>>): Provider | undefined {
        if (!this.db) {
            throw new Error('Database not initialized');
        }

        const now = new Date().toISOString();
        const updateData: Partial<NewProvider> = {
            ...updates,
            updatedAt: now,
        };

        const result = this.db.update(providers).set(updateData).where(eq(providers.id, id)).returning().get();

        return result;
    }

    deleteProvider(id: string): boolean {
        if (!this.db) {
            throw new Error('Database not initialized');
        }

        const result = this.db.delete(providers).where(eq(providers.id, id)).run();

        return result.changes > 0;
    }

    updateProviderModels(providerId: string, models: { id: string; name: string }[]): Provider | undefined {
        if (!this.db) {
            throw new Error('Database not initialized');
        }

        const provider = this.getProviderById(providerId);
        if (!provider) {
            return undefined;
        }

        this.db.update(providers).set({ models }).where(eq(providers.id, providerId)).run();

        provider.models = models;
        return provider;
    }

    // Settings CRUD
    getSettings(): { settingsData: string } | undefined {
        if (!this.db) {
            throw new Error('Database not initialized');
        }

        const result = this.db.select().from(appSettings).where(eq(appSettings.id, 'default')).get();
        return result ? { settingsData: result.settingsData } : undefined;
    }

    saveSettings(settingsData: string): AppSettings {
        if (!this.db) {
            throw new Error('Database not initialized');
        }

        const now = new Date().toISOString();
        const existingSettings = this.db.select().from(appSettings).where(eq(appSettings.id, 'default')).get();

        if (existingSettings) {
            // Update existing settings
            const result = this.db
                .update(appSettings)
                .set({
                    settingsData,
                    updatedAt: now,
                })
                .where(eq(appSettings.id, 'default'))
                .returning()
                .get();
            return result;
        } else {
            // Create new settings
            const newSettings: NewAppSettings = {
                id: 'default',
                settingsData,
                createdAt: now,
                updatedAt: now,
            };
            const result = this.db.insert(appSettings).values(newSettings).returning().get();
            return result;
        }
    }

    resetSettings(): boolean {
        if (!this.db) {
            throw new Error('Database not initialized');
        }

        const result = this.db.delete(appSettings).where(eq(appSettings.id, 'default')).run();
        return result.changes > 0;
    }

    // Utility methods
    generateId(): string {
        return Date.now().toString(36) + Math.random().toString(36).substr(2);
    }

    close(): void {
        if (this.sqlite) {
            this.sqlite.close();
            console.log('Database connection closed');
            this.sqlite = null;
            this.db = null;
        }
    }

    // Migration and maintenance
    clearAllData(): void {
        if (!this.db) {
            throw new Error('Database not initialized');
        }

        this.db.delete(chatMessages).run();
        this.db.delete(chatThreads).run();
        this.db.delete(appSettings).run();
        this.db.delete(providers).run();
    }
}

export const databaseService = new DatabaseService();
