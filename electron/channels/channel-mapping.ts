/**
 * Channel Mapping Service
 *
 * Maps external chat IDs (Telegram chat_id, Discord channel_id) to Alma thread IDs.
 * Uses the channelMappings table in SQLite.
 */

import { databaseService } from '../database-sqlite';

/**
 * Resolve the workspace ID for a given channel/chat.
 * Priority: channelWorkspaceMap[channelId] → general.defaultWorkspaceId → built-in default workspace.
 * If the resolved workspace no longer exists, falls back to the next level.
 */
export function getWorkspaceIdForChannel(platform: 'telegram' | 'discord' | 'feishu' | 'lark' | 'weixin' | 'raft', externalChatId: string): string | undefined {
    try {
        const settingsResult = databaseService.getSettings();
        if (settingsResult?.settingsData) {
            const settings = JSON.parse(settingsResult.settingsData);

            // 1. Check channel-specific workspace binding
            const channelMap = settings?.[platform]?.channelWorkspaceMap;
            if (channelMap) {
                const boundWorkspaceId = channelMap[externalChatId];
                if (boundWorkspaceId) {
                    const workspace = databaseService.getWorkspaceById(boundWorkspaceId);
                    if (workspace) return boundWorkspaceId;
                    // Bound workspace was deleted, fall through to default
                }
            }

            // 2. Check global default workspace
            const defaultWorkspaceId = settings?.general?.defaultWorkspaceId;
            if (defaultWorkspaceId) {
                const workspace = databaseService.getWorkspaceById(defaultWorkspaceId);
                if (workspace) return defaultWorkspaceId;
            }
        }

        // 3. Fall back to built-in default workspace
        const defaultWorkspace = databaseService.getOrCreateDefaultWorkspace();
        return defaultWorkspace.id;
    } catch {
        return undefined;
    }
}

export interface ChannelMapping {
    id: string;
    platform: 'telegram' | 'discord' | 'feishu' | 'lark' | 'weixin' | 'raft';
    externalChatId: string;
    externalUserId: string;
    threadId: string;
    isActive: boolean;
    createdAt: string;
    updatedAt: string;
}

type StoredChannelMapping = Omit<ChannelMapping, 'isActive'> & { isActive: boolean | null };

function normalizeChannelMapping(mapping: StoredChannelMapping): ChannelMapping {
    // A legacy NULL is not evidence that this mapping is active.
    return { ...mapping, isActive: mapping.isActive === true };
}

export class ChannelMappingService {
    /**
     * Find or create a mapping from external chat to Alma thread.
     * Returns the Alma threadId.
     */
    async getOrCreateMapping(
        platform: 'telegram' | 'discord' | 'feishu' | 'lark' | 'weixin' | 'raft',
        externalChatId: string,
        externalUserId: string,
        defaultModel?: string,
        workspaceId?: string
    ): Promise<{ threadId: string; isNew: boolean }> {
        // Try to find active mapping
        const existing = databaseService.getActiveChannelMapping(platform, externalChatId, externalUserId);
        if (existing) {
            return { threadId: existing.threadId, isNew: false };
        }

        // Create a new Alma thread with the resolved workspace
        const thread = databaseService.createThread('Telegram Chat', defaultModel, workspaceId);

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
    getActiveMapping(
        platform: 'telegram' | 'discord' | 'feishu' | 'lark' | 'weixin' | 'raft',
        externalChatId: string,
        externalUserId: string
    ): ChannelMapping | undefined {
        const mapping = databaseService.getActiveChannelMapping(platform, externalChatId, externalUserId);
        return mapping ? normalizeChannelMapping(mapping) : undefined;
    }

    /**
     * Set the active thread for a chat/user.
     */
    setActiveThread(platform: 'telegram' | 'discord' | 'feishu' | 'lark' | 'weixin' | 'raft', externalChatId: string, externalUserId: string, threadId: string): void {
        databaseService.setActiveChannelMapping(platform, externalChatId, externalUserId, threadId);
    }

    /**
     * Find the channel mapping for a given thread ID (reverse lookup).
     */
    getMappingByThreadId(threadId: string): { platform: string; chatId: string; userId: string } | undefined {
        const db = databaseService.getSqlite();
        if (!db) return undefined;
        const row = db
            .prepare('SELECT platform, external_chat_id, external_user_id FROM channel_mappings WHERE thread_id = ? AND is_active = 1 LIMIT 1')
            .get(threadId) as { platform: string; external_chat_id: string; external_user_id: string } | undefined;
        if (!row) return undefined;
        return { platform: row.platform, chatId: row.external_chat_id, userId: row.external_user_id };
    }

    /**
     * Find any channel mapping for a given thread ID (including inactive history).
     * Used for policy decisions that should apply to all channel-originated threads,
     * so a chat attached by /continue to a desktop thread does not count: that
     * thread stays the app's, and its channel turns are told by their source.
     */
    getAnyMappingByThreadId(threadId: string): { platform: string; chatId: string; userId: string } | undefined {
        const db = databaseService.getSqlite();
        if (!db) return undefined;
        const row = db
            .prepare('SELECT platform, external_chat_id, external_user_id FROM channel_mappings WHERE thread_id = ? AND COALESCE(attached, 0) = 0 LIMIT 1')
            .get(threadId) as
            | { platform: string; external_chat_id: string; external_user_id: string }
            | undefined;
        if (!row) return undefined;
        return { platform: row.platform, chatId: row.external_chat_id, userId: row.external_user_id };
    }

    /**
     * Get all mappings for a user to list their threads.
     */
    getUserMappings(platform: 'telegram' | 'discord' | 'feishu' | 'lark' | 'weixin' | 'raft', externalUserId: string): ChannelMapping[] {
        return databaseService.getChannelMappingsForUser(platform, externalUserId).map(normalizeChannelMapping);
    }
}

export const channelMappingService = new ChannelMappingService();
