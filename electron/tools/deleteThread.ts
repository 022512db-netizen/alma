import { tool, zodSchema } from 'ai';
import { z } from 'zod';
import { databaseService } from '../database-sqlite';
import { coercedBoolean } from './utils';

// Callback to broadcast thread sync events to frontend
let broadcastCallback: ((event: string, data: Record<string, unknown>) => void) | null = null;

export function setDeleteThreadBroadcastCallback(cb: ((event: string, data: Record<string, unknown>) => void) | null) {
    broadcastCallback = cb;
}

const deleteThreadInputSchema = z.object({
    thread_id: z.string().describe('The ID of the thread to delete. Use ReadThread with thread_id="list" first to find thread IDs.'),
    confirm: coercedBoolean().describe(
        'Must be true to confirm deletion. This action is irreversible — all messages in the thread will be permanently removed.'
    ),
});

export const deleteThreadTool = tool({
    description: 'Delete a chat thread and all its messages. This is irreversible. Use ReadThread(thread_id="list") to find thread IDs before deleting.',
    inputSchema: zodSchema(deleteThreadInputSchema),
    execute: async ({ thread_id, confirm }) => {
        if (!confirm) {
            return { success: false, error: 'Deletion not confirmed. Set confirm=true to proceed.' };
        }

        // Verify thread exists first
        const thread = databaseService.getThreadById(thread_id);
        if (!thread) {
            return { success: false, error: `Thread not found: ${thread_id}` };
        }

        const title = thread.title || 'Untitled';
        const deleted = databaseService.deleteThread(thread_id);

        // Notify frontend sidebar
        if (deleted && broadcastCallback) {
            broadcastCallback('thread_deleted', { id: thread_id });
        }

        return {
            success: deleted,
            thread_id,
            title,
            message: deleted
                ? thread.isIncognito
                    ? `Thread "${title}" deleted successfully.`
                    : `Thread "${title}" deleted. It stays in Recently Deleted for 30 days, where the user can restore it.`
                : 'Failed to delete thread.',
        };
    },
});
