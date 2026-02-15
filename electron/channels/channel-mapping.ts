/**
 * Channel Mapping Service
 *
 * Maps external chat IDs (Telegram chat_id, Discord channel_id) to Alma thread IDs.
 * Uses the channelMappings table in SQLite.
 */

import { databaseService } from '../database-sqlite';

export interface ChannelMapping {
    id: string;
    platform: 'telegram' | 'discord' | 'feishu';
    externalChatId: string;
    externalUserId: string;
    threadId: string;
    isActive: boolean;
    createdAt: string;
    updatedAt: string;
}

export class ChannelMappingService {
    /**
     * Find or create a mapping from external chat to Alma thread.
     * Returns the Alma threadId.
     */
    async getOrCreateMapping(
        platform: 'telegram' | 'discord' | 'feishu',
        externalChatId: string,
        externalUserId: string,
        defaultModel?: string
    ): Promise<{ threadId: string; isNew: boolean }> {
        // Try to find active mapping
        const existing = databaseService.getActiveChannelMapping(platform, externalChatId, externalUserId);
        if (existing) {
            return { threadId: existing.threadId, isNew: false };
        }

        // Create a new Alma thread
        const thread = databaseService.createThread('Telegram Chat', defaultModel);

        // Create channel mapping
        const mappingId = crypto.randomUUID();
        databaseService.createChannelMapping({
            id: mappingId,
            platform,
            externalChatId: String(externalChatId),
            externalUserId: String(externalUserId),
            threadId: thread.id,
            isActive: true,
            createdAt: new Date().toISOString(),
            updatedAt: new Date().toISOString(),
        });

        return { threadId: thread.id, isNew: true };
    }

    /**
     * Get the current active mapping for a chat/user.
     */
    getActiveMapping(platform: 'telegram' | 'discord' | 'feishu', externalChatId: string, externalUserId: string): ChannelMapping | undefined {
        return databaseService.getActiveChannelMapping(platform, externalChatId, externalUserId);
    }

    /**
     * Set the active thread for a chat/user.
     */
    setActiveThread(platform: 'telegram' | 'discord' | 'feishu', externalChatId: string, externalUserId: string, threadId: string): void {
        databaseService.setActiveChannelMapping(platform, externalChatId, externalUserId, threadId);
    }

    /**
     * Find the channel mapping for a given thread ID (reverse lookup).
     */
    getMappingByThreadId(threadId: string): { platform: string; chatId: string; userId: string } | undefined {
        const db = databaseService.getSqlite();
        const row = db
            .prepare('SELECT platform, external_chat_id, external_user_id FROM channel_mappings WHERE thread_id = ? AND is_active = 1 LIMIT 1')
            .get(threadId) as { platform: string; external_chat_id: string; external_user_id: string } | undefined;
        if (!row) return undefined;
        return { platform: row.platform, chatId: row.external_chat_id, userId: row.external_user_id };
    }

    /**
     * Get all mappings for a user to list their threads.
     */
    getUserMappings(platform: 'telegram' | 'discord' | 'feishu', externalUserId: string): ChannelMapping[] {
        return databaseService.getChannelMappingsForUser(platform, externalUserId);
    }
}

export const channelMappingService = new ChannelMappingService();
