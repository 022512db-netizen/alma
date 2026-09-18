import { useEffect, useState } from 'react';
import { useLocation, useNavigate } from 'react-router-dom';
import useSWR from 'swr';
import { ArrowLeft, X } from 'lucide-react';
import { useI18n } from '@/hooks';
import { chatApiClient } from '@/services';
import type { ChatThread } from '@/lib/newChatThreads';
import { threadJumpOriginOf } from '@/lib/threadJump';
import { cn } from '@/lib/utils';

/**
 * "← back to <thread>" after a reference jump landed on another thread.
 *
 * Shows only when the current location carries a thread-jump origin (set by
 * useThreadJump), which any other navigation drops, so the pill never
 * lingers past the thread it was made for. Floats over the top of the
 * message column like the scroll-to-bottom button floats over its foot:
 * a transient control, not a row of chrome the layout has to reserve.
 */
export function ThreadReturnPill({ currentThreadId, className }: { currentThreadId: string | undefined; className?: string }) {
    const { t } = useI18n();
    const location = useLocation();
    const navigate = useNavigate();
    const origin = threadJumpOriginOf(location.state);
    const [dismissedKey, setDismissedKey] = useState<string | null>(null);
    const active = !!origin && origin.threadId !== currentThreadId && dismissedKey !== location.key;

    // Same list the sidebar already has in cache; the pill only reads a title.
    const { data: threads } = useSWR<ChatThread[]>(active ? 'threads' : null, () => chatApiClient.getAllThreads(), { revalidateOnFocus: false });
    const originTitle = origin ? threads?.find(th => th.id === origin.threadId)?.title : undefined;

    // Esc goes back too — the jump was a keyboard-less click, but the return
    // should not force the mouse either.
    useEffect(() => {
        if (!active) return;
        const onKey = (e: KeyboardEvent) => {
            if (e.key !== 'Escape' || e.defaultPrevented) return;
            const target = e.target as HTMLElement | null;
            if (target && (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA' || target.isContentEditable)) return;
            setDismissedKey(location.key);
        };
        window.addEventListener('keydown', onKey);
        return () => window.removeEventListener('keydown', onKey);
    }, [active, location.key]);

    if (!active || !origin) return null;
    const label = originTitle ? t('chat.returnToThread', { title: originTitle }) : t('chat.returnToPreviousThread');
    return (
        <div
            data-testid="thread-return-pill"
            className={cn(
                'absolute left-1/2 top-2 z-10 flex max-w-[min(70%,32rem)] -translate-x-1/2 items-center overflow-hidden rounded-full border border-border/60 bg-background/80 text-xs text-foreground/80 shadow-lg supports-[backdrop-filter]:backdrop-blur-lg dark:border-white/10 dark:bg-background/40',
                className
            )}
        >
            <button
                type="button"
                className="flex min-w-0 items-center gap-1.5 py-1 pl-2.5 pr-2 transition-colors hover:bg-muted hover:text-foreground"
                onClick={() => navigate(`/chat/${encodeURIComponent(origin.threadId)}`)}
                title={label}
            >
                <ArrowLeft size={12} className="shrink-0" />
                <span className="truncate">{label}</span>
            </button>
            <button
                type="button"
                aria-label={t('common.close')}
                className="flex h-full items-center border-l border-border/40 px-1.5 py-1 text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
                onClick={() => setDismissedKey(location.key)}
            >
                <X size={11} />
            </button>
        </div>
    );
}
