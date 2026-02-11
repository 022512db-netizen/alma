/**
 * Channel Mapping Service
 *
 * Maps external chat IDs (Telegram chat_id, Discord channel_id) to Alma thread IDs.
 * Uses the channelMappings table in SQLite.
 */

import { databaseService } from '../database-sqlite';

export interface ChannelMapping {
    id: string;
    platform: 'telegram' | 'discord';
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
        platform: 'telegram' | 'discord',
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
    getActiveMapping(platform: 'telegram' | 'discord', externalChatId: string, externalUserId: string): ChannelMapping | undefined {
        return databaseService.getActiveChannelMapping(platform, externalChatId, externalUserId);
    }

    /**
     * Set the active thread for a chat/user.
     */
    setActiveThread(platform: 'telegram' | 'discord', externalChatId: string, externalUserId: string, threadId: string): void {
        databaseService.setActiveChannelMapping(platform, externalChatId, externalUserId, threadId);
    }

    /**
     * Get all mappings for a user to list their threads.
     */
    getUserMappings(platform: 'telegram' | 'discord', externalUserId: string): ChannelMapping[] {
        return databaseService.getChannelMappingsForUser(platform, externalUserId);
    }
}

export const channelMappingService = new ChannelMappingService();
