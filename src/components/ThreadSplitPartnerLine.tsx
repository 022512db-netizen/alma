import { useTranslation } from 'react-i18next';
import useSWR from 'swr';
import { PanelBottom, PanelLeft, PanelRight, PanelTop, type LucideIcon } from 'lucide-react';
import { cn } from '@/lib/utils';
import type { ChatSplitSide } from '@/lib/chatSplit';
import { useChatSplitPartner } from '@/hooks/useChatSplitPairs';
import { newChatThreadManager as chatThreadManager } from '@/lib/newChatThreads';

const SIDE_ICON: Record<ChatSplitSide, LucideIcon> = {
    left: PanelLeft,
    right: PanelRight,
    bottom: PanelBottom,
    top: PanelTop,
};

/**
 * The second line under a sidebar thread row for a thread that opens in a
 * split: which thread shares its window, and on which side. Both ends of the
 * pairing show it, so either row tells you what opening it brings along.
 */
export function ThreadSplitPartnerLine({ threadId, className }: { threadId: string; className?: string }) {
    const { t } = useTranslation();
    const pair = useChatSplitPartner(threadId);
    // Same SWR key as useThreads(true): a paired row only joins the shared
    // cache, it does not fetch on its own.
    const { data: threads } = useSWR(pair ? 'threads?showExternal=true' : null, () => chatThreadManager.getThreads(true));
    if (!pair) return null;
    const partner = threads?.find(thread => thread.id === pair.partnerId);
    if (!partner) return null;
    const title = partner.title === 'New Chat' ? t('chat.newChat') : partner.title;
    const Icon = SIDE_ICON[pair.side];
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
