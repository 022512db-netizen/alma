import { sqliteTable, text, integer } from 'drizzle-orm/sqlite-core';
import { relations, InferSelectModel, InferInsertModel } from 'drizzle-orm';
import { UIMessage } from 'ai';

export interface ChatMessageMetadata {
    reasoningDuration?: number;
}

export const chatThreads = sqliteTable('chat_threads', {
    id: text('id').primaryKey(),
    title: text('title').notNull(),
    model: text('model'),
    isGenerating: integer('is_generating', { mode: 'boolean' }).default(false),
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    metadata: text('metadata', { mode: 'json' }).$type<any>().notNull(),
    createdAt: text('created_at').notNull(),
    updatedAt: text('updated_at').notNull(),
});

export const chatMessages = sqliteTable('chat_messages', {
    id: text('id').primaryKey(),
    threadId: text('thread_id')
        .notNull()
        .references(() => chatThreads.id, { onDelete: 'cascade' }),
    message: text('message', { mode: 'json' }).$type<UIMessage>().notNull(),
    timestamp: text('timestamp').notNull(),
    metadata: text('metadata', { mode: 'json' }).$type<ChatMessageMetadata>().notNull(),
    createdAt: text('created_at').notNull(),
    updatedAt: text('updated_at').notNull(),
});

export const appSettings = sqliteTable('app_settings', {
    id: text('id').primaryKey().default('default'),
    settingsData: text('settings_data').notNull(), // JSON string of all settings
    createdAt: text('created_at').notNull(),
    updatedAt: text('updated_at').notNull(),
});

export const providers = sqliteTable('providers', {
    id: text('id').primaryKey(),
    name: text('name').notNull(),
    type: text('type', { enum: ['openai', 'anthropic', 'google', 'openrouter', 'custom'] }).notNull(),
    models: text('models', { mode: 'json' }).$type<{ id: string; name: string }[]>().notNull(),
    apiKey: text('api_key').notNull(),
    baseURL: text('base_url'),
    enabled: integer('enabled', { mode: 'boolean' }).default(true).notNull(),
    createdAt: text('created_at').notNull(),
    updatedAt: text('updated_at').notNull(),
});

// Relations
export const chatThreadsRelations = relations(chatThreads, ({ many }) => ({
    messages: many(chatMessages),
}));

export const chatMessagesRelations = relations(chatMessages, ({ one }) => ({
    thread: one(chatThreads, {
        fields: [chatMessages.threadId],
        references: [chatThreads.id],
    }),
}));

// Types
export type ChatThread = InferSelectModel<typeof chatThreads>;
export type NewChatThread = InferInsertModel<typeof chatThreads>;
export type ChatMessage = InferSelectModel<typeof chatMessages>;
export type NewChatMessage = InferInsertModel<typeof chatMessages>;
export type AppSettings = InferSelectModel<typeof appSettings>;
export type NewAppSettings = InferInsertModel<typeof appSettings>;
export type Provider = InferSelectModel<typeof providers>;
export type NewProvider = InferInsertModel<typeof providers>;

export interface ChatThreadWithMessages extends ChatThread {
    messages: ChatMessage[];
}
