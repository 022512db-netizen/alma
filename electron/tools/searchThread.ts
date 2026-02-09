import { tool, zodSchema } from 'ai';
import { z } from 'zod';
import { databaseService } from '../database-sqlite';

const searchThreadInputSchema = z.object({
    query: z.string().describe('Search keyword or phrase to find in thread titles and message content.'),
    limit: z.number().int().positive().max(20).optional().default(5).describe('Maximum number of threads to return.'),
});

export const searchThreadTool = tool({
    description:
        'Search across all chat threads by keyword. Searches both thread titles and message content using full-text search. Returns matching threads with relevant message snippets.',
    inputSchema: zodSchema(searchThreadInputSchema),
    execute: async ({ query, limit = 5 }) => {
        const results = databaseService.searchThreads(query, {
            limit,
            contextSize: 1,
            maxMessagesPerThread: 6,
        });

        return {
            query,
            total_matches: results.length,
            threads: results.map((r: any) => ({
                thread_id: r.id || r.threadId,
                title: r.title || 'Untitled',
                message_count: r.messageCount ?? r.messages?.length ?? 0,
                updated_at: r.updatedAt || r.updated_at || '',
                snippets: (r.messages || r.snippets || []).slice(0, 4).map((m: any) => ({
                    role: m.role || 'unknown',
                    text: (typeof m.text === 'string' ? m.text : m.content || '').substring(0, 300),
                })),
            })),
        };
    },
});
