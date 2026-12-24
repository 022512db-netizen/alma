import { tool, zodSchema } from 'ai';
import { z } from 'zod';
import { databaseService } from '../database-sqlite';
import { isBotLaneThread } from '../bot-lane';

const readThreadInputSchema = z.object({
    thread_id: z.string().describe('The ID of the thread to read messages from. Use "list" to list all threads.'),
    limit: z.number().int().positive().max(50).optional().default(10).describe('Maximum number of recent messages to return.'),
});

// No outputSchema: the tool returns different shapes for the two modes
// (a thread listing for thread_id="list", a message digest otherwise).
export const readThreadTool = tool({
    description:
        'Read messages from another chat thread, or list all available threads. Useful when you need context from a previous or concurrent conversation. Use thread_id="list" to see all threads.',
    inputSchema: zodSchema(readThreadInputSchema),
    execute: async ({ thread_id, limit = 10 }) => {
        if (thread_id === 'list') {
            // List all threads
            const threads = (databaseService.getAllThreads() || []).filter(t => !isBotLaneThread(t));
            return {
                threads: threads.slice(0, 20).map(t => ({
                    id: t.id,
                    title: t.title || 'Untitled',
                    model: t.model || '',
                    messageCount: 0,
                    updatedAt: t.updatedAt || '',
                })),
            };
        }

        const thread = databaseService.getThreadById(thread_id);
        if (!thread) {
            throw new Error(`Thread not found: ${thread_id}`);
        }

        const allMessages = databaseService.getMessagesByThreadId(thread_id);
        const messages = (allMessages || []).slice(-limit);
        const formattedMessages = (messages || []).map(m => {
            const msg = typeof m.message === 'string' ? JSON.parse(m.message) : m.message;
            const textPart = (msg.parts || []).find((p: { type?: string; text?: string }) => p.type === 'text');
            return {
                role: msg.role || 'unknown',
                text: (textPart?.text || '').substring(0, 1000),
                timestamp: m.createdAt || m.timestamp || '',
            };
        });

        return {
            thread_id,
            title: thread.title || 'Untitled',
            messages: formattedMessages,
            total_messages: formattedMessages.length,
        };
    },
});
