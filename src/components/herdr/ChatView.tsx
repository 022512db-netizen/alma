// An agent pane as a conversation: its transcript, followed live, with what
// the agent is doing and the composer below. A port of the iOS client's
// AgentChatView.

import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { ArrowDown, Loader2, MessageSquareDashed, RotateCw, SquareTerminal } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { useI18n } from '@/hooks/useI18n';
import { AnnotateContext } from '@/lib/herdr/annotate';
import { useChat } from '@/lib/herdr/hooks';
import type { AgentsStore, AgentRestart } from '@/lib/herdr/agentsStore';
import { claudeSuggestion, paneAgentName, type HerdrChatItem, type HerdrPane } from '@/lib/herdr/models';
import { ChatItemView, QueuedStack, StepsGroup } from './ChatItems';
import { Composer, type ComposerHandle } from './Composer';
import { PromptBanner, RestartBar, WorkingBar } from './PaneBars';

/** Within this of the end, the view follows new items. */
const BOTTOM_SLACK = 60;

const NO_ITEMS: HerdrChatItem[] = [];

const sleep = (ms: number) => new Promise(r => setTimeout(r, ms));

function RestartLine({ restart }: { restart: AgentRestart }) {
    const { t } = useI18n();
    const at = new Date(restart.finished ?? Date.now()).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
    return (
        <div className="flex items-center gap-2 py-1 text-[11.5px] text-muted-foreground">
            <span className="h-px flex-1 bg-border" />
            <RotateCw className="size-3" />
            {t('herdr.restart.line', { time: at })}
            <span className="h-px flex-1 bg-border" />
        </div>
    );
}

export function ChatView({
    store,
    pane,
    restart,
    onShowScreen,
}: {
    store: AgentsStore;
    pane: HerdrPane;
    restart: AgentRestart | undefined;
    onShowScreen: () => void;
}) {
    const { t } = useI18n();
    const { chat, state } = useChat(store, pane.id);
    const [suggestion, setSuggestion] = useState<string | null>(null);
    const [sent, setSent] = useState(0);
    const composer = useRef<ComposerHandle>(null);
    const annotate = useCallback((src: string) => composer.current?.annotate(src), []);
    const scroller = useRef<HTMLDivElement>(null);
    const following = useRef(true);
    const [atBottom, setAtBottom] = useState(true);
    const items = state?.items ?? NO_ITEMS;

    // Anything that may mean a transcript now exists, or moved on.
    useEffect(() => chat?.nudge(), [chat, pane.agentStatus, pane.sessionID, sent, restart?.phase.kind]);

    // Where the "Restarted" line goes: after what was last said when it began.
    const lastID = items.at(-1)?.id ?? null;
    const lastRef = useRef(lastID);
    lastRef.current = lastID;
    useEffect(() => {
        if (restart) store.anchorRestart(pane.id, lastRef.current);
    }, [store, pane.id, restart?.started]); // eslint-disable-line react-hooks/exhaustive-deps

    // Claude Code thinks up its suggestion a moment after a turn ends: read
    // the prompt line a few times then, and not while it works.
    useEffect(() => {
        if (pane.agent !== 'claude' || pane.agentStatus === 'working' || pane.agentStatus === 'blocked') {
            setSuggestion(null);
            return;
        }
        let cancelled = false;
        void (async () => {
            for (const delay of [300, 1200, 2000, 4500]) {
                await sleep(delay);
                if (cancelled) return;
                try {
                    const next = claudeSuggestion(await store.screen(pane, true));
                    if (cancelled) return;
                    setSuggestion(next);
                    if (next) return;
                } catch {
                    /* no suggestion then */
                }
            }
        })();
        return () => void (cancelled = true);
    }, [store, pane.id, pane.agent, pane.agentStatus]); // eslint-disable-line react-hooks/exhaustive-deps

    // What the agent is doing: its last tool call while that runs.
    const activity = useMemo(() => {
        const tool = [...items].reverse().find(i => i.kind === 'tool')?.tool;
        if (!tool || tool.done) return null;
        return [tool.name, tool.summary].filter(Boolean).join(' ');
    }, [items]);
    const turnStart = useMemo(() => [...items].reverse().find(i => i.kind === 'user' && !i.queued)?.time ?? null, [items]);

    // Follow the end while the reader is there; keep their place when older
    // history is put above.
    const olderAnchor = useRef<{ height: number; top: number } | null>(null);
    useLayoutEffect(() => {
        const el = scroller.current;
        if (!el) return;
        if (olderAnchor.current) {
            el.scrollTop = olderAnchor.current.top + (el.scrollHeight - olderAnchor.current.height);
            olderAnchor.current = null;
        } else if (following.current) {
            el.scrollTop = el.scrollHeight;
        }
    }, [items, state?.queued, pane.agentStatus, restart?.phase.kind]);

    // The view grows from below too (bars, attachments): stay at the end.
    useEffect(() => {
        const el = scroller.current;
        if (!el) return;
        const ro = new ResizeObserver(() => following.current && (el.scrollTop = el.scrollHeight));
        ro.observe(el);
        return () => ro.disconnect();
    }, []);

    const loadOlder = () => {
        const el = scroller.current;
        if (!chat || !el || state?.loadingOlder) return;
        olderAnchor.current = { height: el.scrollHeight, top: el.scrollTop };
        void chat.loadOlder();
    };

    const toBottom = () => {
        const el = scroller.current;
        if (!el) return;
        following.current = true;
        el.scrollTo({ top: el.scrollHeight, behavior: 'smooth' });
    };

    const agent = paneAgentName(pane);
    const phase = state?.phase ?? { kind: 'loading' as const };
    const anchored = restart?.anchored && restart.finished ? restart : null;
    // Tool calls and thinking between two messages fold into one line.
    const groups = useMemo(() => {
        const out: HerdrChatItem[][] = [];
        for (const item of items) {
            const step = item.kind === 'tool' || item.kind === 'thinking';
            const last = out[out.length - 1];
            if (step && last && (last[0].kind === 'tool' || last[0].kind === 'thinking')) last.push(item);
            else out.push([item]);
        }
        return out;
    }, [items]);
    const renderGroup = (group: HerdrChatItem[]) => (
        <div key={group[0].id} className="flex flex-col gap-4">
            {group[0].kind === 'tool' || group[0].kind === 'thinking' ? (
                <StepsGroup backend={store.backend} paneID={pane.id} items={group} />
            ) : (
                <ChatItemView backend={store.backend} paneID={pane.id} item={group[0]} />
            )}
            {anchored && group.some(item => item.id === anchored.afterItemID) && <RestartLine restart={anchored} />}
        </div>
    );

    const unavailable =
        phase.kind === 'unavailable'
            ? phase.code === 'transcript_not_found'
                ? t('herdr.chat.noTranscriptYet')
                : phase.code === 'unsupported_agent'
                  ? t('herdr.chat.unsupportedAgent', { name: agent })
                  : t('herdr.chat.noTranscript')
            : null;

    return (
        <AnnotateContext.Provider value={annotate}>
            <div className="flex min-h-0 flex-1 flex-col">
                <div className="relative flex min-h-0 flex-1 flex-col">
                    <div
                        ref={scroller}
                        onScroll={e => {
                            const el = e.currentTarget;
                            const near = el.scrollHeight - el.scrollTop - el.clientHeight <= BOTTOM_SLACK;
                            following.current = near;
                            if (near !== atBottom) setAtBottom(near);
                            if (el.scrollTop < 200 && state?.hasOlder) loadOlder();
                        }}
                        className="min-h-0 flex-1 overflow-y-auto"
                    >
                        <div className="mx-auto flex w-full max-w-[728px] flex-col gap-[18px] px-6 pt-6 pb-6">
                            {state?.hasOlder && (
                                <button
                                    type="button"
                                    onClick={loadOlder}
                                    className="mx-auto flex h-7 items-center text-[12px] text-muted-foreground hover:text-foreground"
                                >
                                    {state.loadingOlder ? <Loader2 className="size-3.5 animate-spin" /> : t('herdr.chat.loadEarlier')}
                                </button>
                            )}
                            {phase.kind === 'loading' && !items.length && (
                                <div className="flex justify-center pt-16">
                                    <Loader2 className="size-5 animate-spin text-muted-foreground" />
                                </div>
                            )}
                            {(unavailable || phase.kind === 'failed') && !items.length && (
                                <div className="flex flex-col items-center gap-2 pt-16 text-center">
                                    <MessageSquareDashed className="size-6 text-muted-foreground/70" strokeWidth={1.5} />
                                    <div className="max-w-[340px] text-[13px] text-muted-foreground">
                                        {unavailable ?? (phase.kind === 'failed' ? phase.message : '')}
                                    </div>
                                    <Button type="button" variant="outline" size="sm" className="mt-1" onClick={onShowScreen}>
                                        <SquareTerminal className="size-3.5" />
                                        {t('herdr.pane.showScreen')}
                                    </Button>
                                </div>
                            )}
                            {groups.map(renderGroup)}
                            <QueuedStack queued={state?.queued ?? []} />
                        </div>
                    </div>

                    {!atBottom && (
                        <Button
                            type="button"
                            variant="outline"
                            size="icon-sm"
                            onClick={toBottom}
                            aria-label={t('herdr.chat.toBottom')}
                            className="absolute bottom-3 left-1/2 z-10 -translate-x-1/2 rounded-full bg-background shadow-md animate-in fade-in"
                        >
                            <ArrowDown className="size-4" />
                        </Button>
                    )}
                </div>

                <div className="mx-auto flex w-full max-w-[728px] flex-col gap-2.5 px-6 pb-[18px]">
                    {restart && restart.phase.kind !== 'done' ? (
                        <RestartBar
                            restart={restart}
                            onShowScreen={onShowScreen}
                            onDismiss={() => store.dismissRestart(pane.id)}
                            onRetry={() => {
                                store.dismissRestart(pane.id);
                                store.restartAgent(pane, restart.thenPrompt);
                            }}
                        />
                    ) : pane.agentStatus === 'blocked' ? (
                        <PromptBanner store={store} pane={pane} onChat={() => composer.current?.focus()} />
                    ) : pane.agentStatus === 'working' ? (
                        <WorkingBar store={store} pane={pane} activity={activity} turnStart={turnStart} />
                    ) : null}
                    <Composer
                        ref={composer}
                        store={store}
                        pane={pane}
                        placeholder={t('herdr.composer.placeholder', { name: agent })}
                        suggestion={pane.agentStatus === 'working' || pane.agentStatus === 'blocked' ? null : suggestion}
                        onSent={() => {
                            setSuggestion(null);
                            setSent(n => n + 1);
                            following.current = true;
                        }}
                    />
                </div>
            </div>
        </AnnotateContext.Provider>
    );
}
