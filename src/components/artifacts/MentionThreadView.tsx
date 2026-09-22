/**
 * A thread on the `@` page, for a person.
 *
 * The resolver's `summary` and `body` are what the MODEL gets — a sentence of
 * counts and ISO stamps, then a transcript prefaced with evidence rules. Shown
 * as-is they read as a debug dump. This renders the same thread the way the
 * reader already knows it: a few facts, then the conversation, as markdown.
 */
import { useMemo, type ReactNode } from 'react';
import useSWR from 'swr';
import { Loader2 } from 'lucide-react';
import { Streamdown } from 'streamdown';
import { useI18n } from '@/hooks';
import { chatApiClient } from '@/services';
import type { ChatMessage, ChatThreadWithMessages } from '@/types/chat';
import { stripInlineReferences, type ResolvedReference } from '@/lib/references/core';
import { referenceFacts } from '@/components/references/referenceFacts';

// Harness notes folded into a user turn (background-task results, hook output).
// The chat renders them as cards; here they are not the person's words.
const SYSTEM_REMINDER_RE = /<system-reminder>[\s\S]*?<\/system-reminder>/g;

/** The visible words of a message: text parts only, tools and reasoning left out. */
function messageText(message: ChatMessage): string {
    return (message.message.parts ?? [])
        .filter((p): p is { type: 'text'; text: string } => p.type === 'text' && typeof (p as { text?: unknown }).text === 'string')
        .map(p => stripInlineReferences(p.text.replace(SYSTEM_REMINDER_RE, '')).trim())
        .filter(Boolean)
        .join('\n\n');
}

/** Automated-turn failure notices (server.ts `genfail-*`) are receipts, not conversation. */
function isFailureNotice(message: ChatMessage): boolean {
    return message.message.id?.startsWith('genfail-') === true || message.id.startsWith('genfail-');
}

// A long thread is read in the chat, not here; the tail is what says what it is.
const SHOWN = 40;

const PROSE =
    'prose prose-sm dark:prose-invert max-w-none text-sm leading-relaxed [&_h1]:text-sm [&_h2]:text-sm [&_h3]:text-sm [&_h1]:mt-3 [&_h2]:mt-3 [&_h3]:mt-3 [&_h1]:mb-1 [&_h2]:mb-1 [&_h3]:mb-1 [&_li]:my-0.5 [&_p]:my-1 [&_pre]:my-2 [&_pre]:text-xs [&_table]:my-2 [&_table]:text-xs';

export function MentionThreadView({ resolved, actions }: { resolved: ResolvedReference; actions?: ReactNode }) {
    const { t, getCurrentLanguage } = useI18n();
    const locale = getCurrentLanguage();
    const { data: thread, isLoading } = useSWR<ChatThreadWithMessages>(['mention-thread', resolved.id], () => chatApiClient.getThread(resolved.id), {
        revalidateOnFocus: false,
        dedupingInterval: 5000,
    });

    const payload = resolved.payload ?? {};
    const workspacePath = typeof payload.workspacePath === 'string' ? payload.workspacePath : null;
    const facts = referenceFacts(resolved, t, locale);

    const turns = useMemo(() => {
        const rows = (thread?.messages ?? [])
            .filter(m => !m.parentToolCallId && !isFailureNotice(m))
            .map(m => ({ m, text: messageText(m) }))
            .filter(r => r.text);
        return { hidden: Math.max(0, rows.length - SHOWN), rows: rows.slice(-SHOWN) };
    }, [thread]);

    let lastDay = '';
    return (
        <div className="space-y-3">
            <div>
                {facts.length > 0 && <p className="text-xs text-muted-foreground">{facts.join(' · ')}</p>}
                {workspacePath && (
                    <p className="truncate text-xs text-muted-foreground" title={workspacePath}>
                        {workspacePath}
                    </p>
                )}
            </div>

            {actions}

            {isLoading && !thread && (
                <div className="flex items-center gap-2 text-xs text-muted-foreground">
                    <Loader2 className="size-3 animate-spin" />
                    {t('common.loading')}
                </div>
            )}

            {thread && (
                <div className="space-y-4 border-t border-border/60 pt-3">
                    {turns.hidden > 0 && <p className="text-xs text-muted-foreground">{t('mentions.thread.earlier', { count: turns.hidden })}</p>}
                    {turns.rows.map(({ m, text }) => {
                        const isUser = m.message.role === 'user';
                        const author = isUser ? (m.metadata?.teamAuthor?.name ?? t('mentions.thread.you')) : t('mentions.thread.assistant');
                        const at = new Date(m.createdAt);
                        const valid = !Number.isNaN(at.getTime());
                        // One date line per day, then only times: a thread that ran
                        // for weeks stays readable without a date on every turn.
                        const day = valid ? at.toLocaleDateString(locale, { month: 'short', day: 'numeric' }) : '';
                        const newDay = day && day !== lastDay;
                        lastDay = day;
                        return (
                            <div key={m.id} data-selection-thread-id={resolved.id} data-selection-message-id={m.id}>
                                {newDay && <p className="mb-3 text-xs text-muted-foreground">{day}</p>}
                                <div className="flex items-baseline gap-2 text-xs">
                                    <span className="font-medium text-foreground">{author}</span>
                                    {valid && (
                                        <span className="text-muted-foreground">{at.toLocaleTimeString(locale, { hour: '2-digit', minute: '2-digit' })}</span>
                                    )}
                                </div>
                                <div className={PROSE}>
                                    <Streamdown controls={false}>{text}</Streamdown>
                                </div>
                            </div>
                        );
                    })}
                </div>
            )}
        </div>
    );
}
