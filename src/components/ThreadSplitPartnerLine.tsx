import { useTranslation } from 'react-i18next';
import useSWR from 'swr';
import { Columns2, Rows2 } from 'lucide-react';
import { cn } from '@/lib/utils';
import { containerOf } from '@/lib/chatSplitTrees';
import { leavesOf } from '@/lib/chatSplit';
import { useChatSplitTree } from '@/hooks/useChatSplitTrees';
import { newChatThreadManager as chatThreadManager } from '@/lib/newChatThreads';

/**
 * The second line under a sidebar thread row for a thread that opens in a
 * split: the other threads sharing its window, in their order, and whether
 * this one sits beside or on top of its nearest neighbours. Every member's
 * row shows it, so any of them tells you what opening it brings along.
 */
export function ThreadSplitPartnerLine({ threadId, className }: { threadId: string; className?: string }) {
    const { t } = useTranslation();
    const tree = useChatSplitTree(threadId);
    // Same SWR key as useThreads(true): a grouped row only joins the shared
    // cache, it does not fetch on its own.
    const { data: threads } = useSWR(tree ? 'threads?showExternal=true' : null, () => chatThreadManager.getThreads(true));
    if (!tree) return null;
    const others = leavesOf(tree)
        .filter(pane => pane !== threadId)
        .map(pane => threads?.find(thread => thread.id === pane))
        .filter(thread => thread !== undefined)
        .map(thread => (thread.title === 'New Chat' ? t('chat.newChat') : thread.title));
    if (others.length === 0) return null;
    const title = others.join(' · ');
    const Icon = containerOf(tree, threadId)?.branch.axis === 'column' ? Rows2 : Columns2;
    return (
        <div
            data-capture-redact=""
            data-testid="thread-split-partner"
            title={t('chat.splitPane.pairedWith', { title })}
            className={cn('mt-px flex min-w-0 items-center gap-1 text-[10px] text-muted-foreground/60', className)}
        >
            <Icon size={10} className="shrink-0" strokeWidth={1.75} />
            <span className="min-w-0 truncate text-left">{title}</span>
        </div>
    );
}
