import type { ChatThread } from '@/types/chat';

/**
 * Threads that GET /api/threads deliberately leaves out of the sidebar list
 * (see the route in electron/server.ts): cron/routine runs, prompt-app threads
 * and team channels. A WebSocket thread_updated for one of them still reaches
 * the renderer (an open cron run thread needs it), so every path that inserts
 * into the thread list must apply this same filter, or the thread shows up
 * until the next refetch removes it again.
 */
export function isHiddenFromThreadList(thread: Pick<ChatThread, 'title' | 'metadata'> & { promptAppId?: string | null }): boolean {
    if (thread.metadata?.isCron) return true;
    // Legacy cron threads carry only the title prefix.
    if (typeof thread.title === 'string' && thread.title.startsWith('⏰ Cron:')) return true;
    if (thread.metadata?.teamChannel) return true;
    if (thread.promptAppId) return true;
    return false;
}
