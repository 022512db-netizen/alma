import { tool, zodSchema } from 'ai';
import { z } from 'zod';
import { databaseService } from '../database-sqlite';
import { coercedBoolean } from './utils';

// Callback to notify message bridge about thread switch
let pendingSwitchCallback: ((threadId: string) => void) | null = null;

export function setPendingSwitchCallback(cb: ((threadId: string) => void) | null) {
    pendingSwitchCallback = cb;
}

// Callback to broadcast thread sync events to frontend
let broadcastCallback: ((event: string, data: Record<string, unknown>) => void) | null = null;

export function setCreateThreadBroadcastCallback(cb: ((event: string, data: Record<string, unknown>) => void) | null) {
    broadcastCallback = cb;
}

const createThreadInputSchema = z.object({
    title: z.string().describe('Title for the new thread.'),
    model: z.string().optional().describe('Model identifier to use for the thread (e.g. "gpt-5.2"). If omitted, uses the default model.'),
    switch_to: coercedBoolean().optional().default(true).describe('Whether to switch the user to the new thread immediately. Defaults to true.'),
});

export const createThreadTool = tool({
    description:
        'Create a new chat thread and optionally switch the user to it. Returns the new thread ID and title. When switch_to is true (default), the user will be moved to the new thread for subsequent messages.',
    inputSchema: zodSchema(createThreadInputSchema),
    execute: async ({ title, model, switch_to = true }) => {
        // Respect default workspace setting
        let workspaceId: string | undefined;
        try {
            const settingsResult = databaseService.getSettings();
            if (settingsResult?.settingsData) {
                const settings = JSON.parse(settingsResult.settingsData);
                const id = settings?.general?.defaultWorkspaceId;
                if (id && databaseService.getWorkspaceById(id)) workspaceId = id;
            }
            if (!workspaceId) workspaceId = databaseService.getOrCreateDefaultWorkspace().id;
        } catch {
            /* fallback to no workspace */
        }
        const thread = databaseService.createThread(title, model, workspaceId);

        // Notify frontend sidebar
        if (broadcastCallback) {
            broadcastCallback('thread_created', thread);
        }

        if (switch_to && pendingSwitchCallback) {
            pendingSwitchCallback(thread.id);
        }

        return {
            thread_id: thread.id,
            title: thread.title,
            model: thread.model || 'default',
            created_at: thread.createdAt,
            switched: switch_to,
        };
    },
});
