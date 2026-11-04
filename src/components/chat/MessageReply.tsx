/**
 * Telegram-style replies in the chat (data model: src/lib/messageReply.ts).
 *
 *   • MessageReplyQuote — the quote a reply carries; click jumps to the
 *                         original and flashes it, unless the original is no
 *                         longer listed (then it is a plain, inert quote).
 *   • ComposerReplyBar  — "Replying to …" strip above the composer input.
 *
 * The right-click menu and the jump flash live in useMessageReplyMenu.tsx.
 */

import { memo, useMemo } from 'react';
import { useAtomValue, useSetAtom } from 'jotai';
import { selectAtom } from 'jotai/utils';
import { Reply, X } from 'lucide-react';

import { useI18n } from '@/hooks';
import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';
import { listedMessageIdsAtom, replyJumpAtom } from '@/atoms/messageReply';
import type { ChatMessageReplyTo } from '@/types/chat';

function roleLabel(t: (key: string) => string, role: ChatMessageReplyTo['role']): string {
    return role === 'user' ? t('chat.reply.you') : t('chat.reply.assistant');
}

/** The quote a reply carries, drawn above the reply's own content. */
export const MessageReplyQuote = memo(function MessageReplyQuote({
    replyTo,
    threadId,
    align,
}: {
    replyTo: ChatMessageReplyTo;
    threadId: string;
    align: 'start' | 'end';
}) {
    const { t } = useI18n();
    const setJump = useSetAtom(replyJumpAtom);
    // Subscribe to "is the original listed" only — not to every list change.
    const isListedAtom = useMemo(
        () => selectAtom(listedMessageIdsAtom, listed => listed[threadId]?.has(replyTo.messageId) ?? false),
        [threadId, replyTo.messageId]
    );
    const listed = useAtomValue(isListedAtom);
    const body = replyTo.excerpt || t('chat.reply.noText');
    const label = roleLabel(t, replyTo.role);

    const content = (
        <>
            <span className="block truncate text-[11px] font-medium text-primary">{label}</span>
            <span className="line-clamp-2 whitespace-pre-wrap break-words text-xs text-muted-foreground">{body}</span>
        </>
    );
    const frame = 'block max-w-[min(80%,28rem)] rounded-md border-l-2 border-primary/70 bg-muted/40 py-1 pl-2 pr-3 text-left';

    return (
        <div className={cn('mb-1 flex px-2', align === 'end' ? 'justify-end' : 'justify-start')} data-reply-quote>
            {listed ? (
                <button
                    type="button"
                    className={cn(
                        frame,
                        'cursor-pointer transition-colors hover:bg-muted/70 focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ring'
                    )}
                    title={t('chat.reply.jump')}
                    onClick={() => setJump({ token: Date.now(), threadId, messageId: replyTo.messageId })}
                >
                    {content}
                </button>
            ) : (
                <div className={cn(frame, 'opacity-80')} title={t('chat.reply.unavailable')}>
                    {content}
                </div>
            )}
        </div>
    );
});

/** "Replying to …" strip above the composer input. */
export const ComposerReplyBar = memo(function ComposerReplyBar({ replyTo, onCancel }: { replyTo: ChatMessageReplyTo; onCancel: () => void }) {
    const { t } = useI18n();
    return (
        <div className="mx-2 mt-2 flex items-center gap-2 rounded-md border-l-2 border-primary/70 bg-muted/40 py-1 pl-2 pr-1" data-composer-reply>
            <Reply className="h-3.5 w-3.5 flex-shrink-0 text-primary" />
            <div className="min-w-0 flex-1 text-left">
                <div className="truncate text-[11px] font-medium text-primary">{t('chat.reply.replyingTo', { name: roleLabel(t, replyTo.role) })}</div>
                <div className="truncate text-xs text-muted-foreground">{replyTo.excerpt || t('chat.reply.noText')}</div>
            </div>
            <Button
                type="button"
                variant="ghost"
                size="icon-xs"
                aria-label={t('chat.reply.cancel')}
                title={t('chat.reply.cancel')}
                className="flex-shrink-0 text-muted-foreground hover:text-foreground"
                onClick={onCancel}
            >
                <X className="h-3.5 w-3.5" />
            </Button>
        </div>
    );
});
