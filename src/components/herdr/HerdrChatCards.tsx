import { memo, useMemo } from 'react';
import { ArrowUpRight } from 'lucide-react';
import { useInRouterContext, useNavigate } from 'react-router-dom';
import { useI18n } from '@/hooks';
import { LOCAL_HOST_ID } from '@/lib/herdr/backend';
import { herdrHosts } from '@/lib/herdr/hosts';
import { paneRoute, useAgents, useHerdrHosts } from '@/lib/herdr/hooks';
import type { HerdrChatMade } from '@/lib/herdr/taskCards';
import { cn } from '@/lib/utils';
import { AgentMark } from './AgentMark';

const STATUS_DOT: Record<string, string> = { blocked: 'bg-amber-500', working: 'bg-blue-500', done: 'bg-emerald-500' };

/**
 * The herdr chats a turn handed coding work to, at the end of the reply:
 * each opens its chat, and says how it is doing, live.
 */
export const HerdrChatCards = memo(function HerdrChatCards({ chats }: { chats: HerdrChatMade[] }) {
    // Exports and other windows without routes show the cards, not links.
    return useInRouterContext() ? <RoutedCards chats={chats} /> : <Cards chats={chats} />;
});

function RoutedCards({ chats }: { chats: HerdrChatMade[] }) {
    const navigate = useNavigate();
    return <Cards chats={chats} onOpen={pane => navigate(paneRoute(LOCAL_HOST_ID, pane))} />;
}

function Cards({ chats, onOpen }: { chats: HerdrChatMade[]; onOpen?: (pane: string) => void }) {
    const hosts = useHerdrHosts();
    const store = useMemo(() => (hosts.ready ? herdrHosts.store(LOCAL_HOST_ID) : null), [hosts.ready]);
    const state = useAgents(store);
    const { t } = useI18n();
    if (!chats.length) return null;
    return (
        <div className="mt-4 grid grid-cols-[repeat(auto-fit,minmax(16rem,1fr))] gap-2">
            {chats.map(chat => {
                const pane = state?.snapshot.panes.find(p => p.id === chat.paneId);
                const gone = !!state?.live && state.herdrOnline && state.snapshot.panes.length > 0 && !pane;
                const status = pane?.agentStatus ?? 'unknown';
                const title =
                    pane?.turnTitle ||
                    pane?.title ||
                    t('chat.herdrChat.onIt', { agent: chat.agent === 'claude' ? 'Claude Code' : chat.agent === 'codex' ? 'Codex' : chat.agent });
                const kind = gone ? t('chat.herdrChat.closed') : chat.shown ? t('chat.herdrChat.shown') : chat.reused ? t('chat.herdrChat.continued') : t('chat.herdrChat.started');
                const statusText = !gone && pane && status !== 'unknown' ? t(`chat.herdrChat.status.${status}`) : null;
                return (
                    <button
                        key={chat.paneId}
                        type="button"
                        disabled={gone || !onOpen}
                        aria-label={t('chat.herdrChat.open', { title })}
                        onClick={() => onOpen?.(chat.paneId)}
                        className={cn(
                            'group/herdr-chat relative flex w-full min-w-0 items-center gap-2.5 overflow-hidden rounded-lg',
                            'border border-border bg-card/50 px-2.5 py-2 text-left shadow-sm transition-colors',
                            'hover:bg-muted/50 focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ring focus-visible:ring-inset',
                            'disabled:cursor-default disabled:opacity-60 disabled:hover:bg-card/50'
                        )}
                    >
                        <span className="flex size-8 shrink-0 items-center justify-center rounded-md bg-muted text-muted-foreground">
                            <AgentMark agent={pane?.agent ?? chat.agent} />
                        </span>
                        <span className="flex min-w-0 flex-1 flex-col">
                            <span className="truncate text-left text-[13px] font-medium leading-tight text-foreground" title={title}>
                                {title}
                            </span>
                            <span className="mt-0.5 flex min-w-0 items-center gap-1.5 text-[11px] leading-tight text-muted-foreground">
                                <span className="truncate">
                                    {kind} · {chat.workspace}
                                </span>
                                {statusText && (
                                    <span className="inline-flex shrink-0 items-center gap-1">
                                        {STATUS_DOT[status] && <span className={cn('size-1.5 rounded-full', STATUS_DOT[status])} aria-hidden />}
                                        {statusText}
                                    </span>
                                )}
                            </span>
                        </span>
                        {!gone && (
                            <ArrowUpRight className="size-3.5 shrink-0 text-muted-foreground opacity-60 transition-opacity group-hover/herdr-chat:opacity-100" />
                        )}
                    </button>
                );
            })}
        </div>
    );
}
