// An agent pane as a conversation: its transcript, followed live, with what
// the agent is doing and the composer below. A port of the iOS client's
// AgentChatView.

import { useEffect, useId, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { ArrowDown, Loader2, MessageSquareDashed, RotateCw, SquareTerminal } from 'lucide-react';
import { AnimatePresence, MotionConfig, motion } from 'framer-motion';
import { Button } from '@/components/ui/button';
import { CHAT_COMPOSER_INSET, CHAT_PANE_INSET, CHAT_ROW_GUTTER } from '@/lib/chatColumn';
import { cn } from '@/lib/utils';
import { useI18n } from '@/hooks/useI18n';
import { AnnotateContext, type LightboxAnnotation } from '@/lib/herdr/annotate';
import { useChat } from '@/lib/herdr/hooks';
import type { AgentsStore, AgentRestart } from '@/lib/herdr/agentsStore';
import {
    agentStatusLine,
    claudeSuggestion,
    type AgentStatusLine,
    claudeLocalCommand,
    commandCount,
    commandShowsOnScreen,
    type LocalCommandEcho,
    paneAgentName,
    paneOpensAsChat,
    type HerdrChatItem,
    type HerdrPane,
    type HerdrQueuedMessage,
    withCommandEchoes,
} from '@/lib/herdr/models';
import { ChatItemView, QueuedStack, StepsGroup } from './ChatItems';
import { Composer, type ComposerHandle } from './Composer';
import { PromptBanner, RestartBar, WorkingBar } from './PaneBars';
import { SessionInfo } from './SessionInfo';
import { ENTER, LEAVE, RISE, SPRING } from './motion';
import { isRunningSubagent, SubagentList, SubagentPill } from './Subagents';
import { isTextEntry, usePaneFocusRequest } from './paneFocus';

/** Within this of the end, the view follows new items. */
const BOTTOM_SLACK = 60;

const NO_ITEMS: HerdrChatItem[] = [];
const NO_QUEUED: HerdrQueuedMessage[] = [];

/** How long a slash command has to show up in the transcript before the chat shows it itself. */
const ECHO_AFTER_MS = 2500;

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
    // Picked in the sidebar: ready to type, unless someone is typing elsewhere.
    usePaneFocusRequest(pane.id, () => {
        if (!isTextEntry(document.activeElement)) composer.current?.focus();
    });
    // This chat's name to the lightbox, which hands a marked-up image back by it.
    const lightboxChat = useId();
    const annotate = useMemo(() => ({ open: (src: string) => composer.current?.annotate(src), chat: lightboxChat }), [lightboxChat]);
    useEffect(() => {
        const ipc = window.ipcRenderer;
        if (!ipc) return;
        const take = (_: unknown, a: LightboxAnnotation) => {
            if (a?.chat !== lightboxChat || !a.image) return;
            void fetch(a.image)
                .then(r => r.blob())
                .then(image => composer.current?.attachAnnotated({ image, draft: a.draft ?? '' }));
        };
        ipc.on('herdr-annotated', take);
        return () => {
            ipc.off('herdr-annotated', take);
        };
    }, [lightboxChat]);
    const scroller = useRef<HTMLDivElement>(null);
    const following = useRef(true);
    const [atBottom, setAtBottom] = useState(true);
    const transcript = state?.items ?? NO_ITEMS;
    const queued = state?.queued ?? NO_QUEUED;
    // Claude Code keeps /status, /cost and /help out of the transcript: the
    // chat shows such a command itself, until the transcript has it.
    const [echoes, setEchoes] = useState<LocalCommandEcho[]>([]);
    const latest = useRef({ transcript, queued, session: `${pane.id}\0${pane.sessionID}` });
    latest.current = { transcript, queued, session: `${pane.id}\0${pane.sessionID}` };
    useEffect(() => setEchoes([]), [pane.id, pane.sessionID]);
    const items = useMemo(() => withCommandEchoes(transcript, queued, echoes), [transcript, queued, echoes]);
    const echoTimers = useRef<number[]>([]);
    useEffect(() => () => echoTimers.current.forEach(t => window.clearTimeout(t)), []);
    const echoIfUnrecorded = (message: string) => {
        const name = claudeLocalCommand(pane, message);
        if (!name) return;
        const { transcript: atSend, queued: queuedAtSend, session } = latest.current;
        const echo: LocalCommandEcho = {
            id: `local-command:${Date.now()}:${name}`,
            name,
            text: message.trim(),
            afterID: atSend.at(-1)?.id ?? null,
            countAtSend: commandCount(atSend, queuedAtSend, name),
            time: new Date(),
        };
        // A command Claude Code records lands within a moment of being sent.
        const timer = window.setTimeout(() => {
            const now = latest.current;
            if (commandCount(now.transcript, now.queued, name) > echo.countAtSend) return;
            // The pane moved to another session meanwhile (/resume): the command is the old one's.
            if (now.session !== session) return;
            setEchoes(list => [...list, echo]);
        }, ECHO_AFTER_MS);
        echoTimers.current.push(timer);
    };
    // Subagents still at work, oldest first, and whether their list is unfolded from the pill.
    const subagents = useMemo(() => items.filter(isRunningSubagent), [items]);
    const [subagentsShown, setSubagentsShown] = useState(false);
    useEffect(() => {
        if (!subagents.length) setSubagentsShown(false);
    }, [subagents.length]);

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

    // What the terminal says the agent is doing, read while it works:
    // compacting, running hooks or waiting on agents leave no transcript item.
    // Read for a moment after it stops too: herdr calls a pane done while
    // PreCompact hooks run, a second or so before compaction streams.
    const [statusLine, setStatusLine] = useState<AgentStatusLine | null>(null);
    const [elapsedFrom, setElapsedFrom] = useState<number | null>(null);
    useEffect(() => {
        const working = pane.agentStatus === 'working';
        if (!working) setStatusLine(null);
        if (!working && (pane.agent !== 'claude' || pane.agentStatus === 'blocked')) return;
        let cancelled = false;
        void (async () => {
            const since = Date.now();
            while (!cancelled) {
                let next: AgentStatusLine | null = null;
                try {
                    next = agentStatusLine(await store.screen(pane, false));
                } catch {
                    /* nothing read this time */
                }
                if (cancelled) return;
                if (!working && !next?.live) next = null;
                setStatusLine(next);
                if (next?.elapsedMs != null) {
                    const from = Date.now() - next.elapsedMs;
                    // Whole seconds on a 2s poll: move only when it really jumps.
                    setElapsedFrom(prev => (prev !== null && Math.abs(prev - from) < 3000 ? prev : from));
                }
                // Not working: a few looks, then only while a spinner keeps running (capped).
                if (!working && ((!next && Date.now() - since > 2500) || Date.now() - since > 60_000)) return;
                await sleep(working ? 2000 : next ? 1000 : 600);
            }
        })();
        return () => void (cancelled = true);
    }, [store, pane.id, pane.agent, pane.agentStatus]); // eslint-disable-line react-hooks/exhaustive-deps
    const showsWorking = pane.agentStatus === 'working' || !!statusLine?.live;

    // What the agent is doing: the terminal's status line, else its last tool call while that runs.
    const activity = useMemo(() => {
        if (statusLine) return statusLine.text;
        const tool = [...items].reverse().find(i => i.kind === 'tool')?.tool;
        if (!tool || tool.done) return null;
        return [tool.name, tool.summary].filter(Boolean).join(' ');
    }, [items, statusLine]);
    // The agent's own counter when its spinner shows one: a message that is
    // still being compacted isn't in the transcript yet, and the last one
    // there started an earlier turn.
    const lastUserTime = useMemo(() => [...items].reverse().find(i => i.kind === 'user' && !i.queued)?.time ?? null, [items]);
    const turnStart = statusLine?.elapsedMs != null && elapsedFrom !== null ? new Date(elapsedFrom) : lastUserTime;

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
    // What was on screen once the transcript first showed: anything after it
    // arrived live and rises into place; the history and older pages just appear.
    const known = useRef<Set<string> | null>(null);
    useEffect(() => {
        if (!groups.length) return;
        const set = (known.current ??= new Set());
        for (const group of groups) set.add(group[0].id);
    }, [groups]);
    let lastKnown = -1;
    if (known.current) groups.forEach((group, i) => known.current?.has(group[0].id) && (lastKnown = i));
    const renderGroup = (group: HerdrChatItem[], i: number) => (
        <motion.div
            key={group[0].id}
            initial={known.current && i > lastKnown ? { opacity: 0, y: 10 } : false}
            animate={{ opacity: 1, y: 0, transition: { duration: 0.32, ease: ENTER.ease } }}
            className="flex flex-col gap-4"
        >
            {group[0].kind === 'tool' || group[0].kind === 'thinking' ? (
                <StepsGroup backend={store.backend} paneID={pane.id} items={group} />
            ) : (
                <ChatItemView backend={store.backend} paneID={pane.id} item={group[0]} onShowScreen={onShowScreen} />
            )}
            {anchored && group.some(item => item.id === anchored.afterItemID) && <RestartLine restart={anchored} />}
        </motion.div>
    );

    // Background subagents outlive the turn that started them, so their
    // pill stands alone once the working bar goes.
    const bar =
        restart && restart.phase.kind !== 'done' ? 'restart' : pane.agentStatus === 'blocked' ? 'prompt' : showsWorking || subagents.length ? 'working' : null;

    // An agent that hasn't been given anything yet has written nothing; one
    // that has worked has, and then a missing transcript is Alma's to say,
    // not "nothing written" over a terminal full of reply (Discord: sunset3279).
    const agentHasWorked = pane.agentStatus === 'working' || pane.agentStatus === 'done' || pane.agentStatus === 'blocked';
    const unavailable =
        phase.kind === 'unavailable'
            ? phase.code === 'transcript_not_found'
                ? agentHasWorked
                    ? t('herdr.chat.transcriptMissing')
                    : t('herdr.chat.noTranscriptYet')
                : phase.code === 'no_agent_session' && paneOpensAsChat(pane)
                  ? agentHasWorked && pane.agent === 'claude'
                      ? t('herdr.chat.sessionUnknown')
                      : t('herdr.chat.noTranscriptYet')
                  : phase.code === 'remote_unavailable'
                    ? t('herdr.chat.remoteUnavailable', { name: agent })
                    : phase.code === 'unsupported_agent'
                      ? t('herdr.chat.unsupportedAgent', { name: agent })
                      : t('herdr.chat.noTranscript')
            : null;

    return (
        <AnnotateContext.Provider value={annotate}>
            <MotionConfig reducedMotion="user">
                {/* The lightbox pages through the images inside (ChatItems' openInLightbox). */}
                {/* Same geometry as an Alma chat (lib/chatColumn): the conversation
                    and the composer fill the pane instead of a centered column. */}
                <div data-herdr-chat="" className={cn('flex min-h-0 flex-1 flex-col', CHAT_PANE_INSET)}>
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
                            <div className={cn('flex w-full flex-col gap-[18px] pt-6 pb-6', CHAT_ROW_GUTTER)}>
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

                        <AnimatePresence initial={false}>
                            {!atBottom && (
                                <motion.div
                                    key="to-bottom"
                                    initial={{ opacity: 0, scale: 0.9, y: 6 }}
                                    animate={{ opacity: 1, scale: 1, y: 0, transition: ENTER }}
                                    exit={{ opacity: 0, scale: 0.9, y: 6, transition: LEAVE }}
                                    className="absolute bottom-3 left-1/2 z-10 -ml-4"
                                >
                                    <Button
                                        type="button"
                                        variant="ghost"
                                        size="icon-sm"
                                        onClick={toBottom}
                                        aria-label={t('herdr.chat.toBottom')}
                                        // Opaque glass: the outline variant's dark fill is see-through, so the
                                        // transcript showed through it and hover turned it accent green.
                                        className="rounded-full bg-popover/90 text-muted-foreground shadow-[0_2px_10px_rgba(0,0,0,0.12)] ring-1 ring-border/70 backdrop-blur-md transition-[transform,color,background-color] duration-150 ease-out hover:bg-popover hover:text-foreground active:scale-[0.92] dark:bg-muted/90 dark:text-foreground/75 dark:shadow-[0_2px_12px_rgba(0,0,0,0.45)] dark:ring-input/70 dark:hover:bg-muted dark:hover:text-foreground"
                                    >
                                        <ArrowDown className="size-[15px]" strokeWidth={2.25} />
                                    </Button>
                                </motion.div>
                            )}
                        </AnimatePresence>
                    </div>

                    <div className={cn('flex w-full flex-col', CHAT_COMPOSER_INSET)}>
                        {/* The bar above the composer opens room for itself and rises into it,
                        and one bar handing over to another crossfades in place. */}
                        <AnimatePresence initial={false}>
                            {bar && (
                                <motion.div
                                    key="bar"
                                    initial={{ height: 0, opacity: 0 }}
                                    animate={{ height: 'auto', opacity: 1, transition: { height: SPRING, opacity: ENTER } }}
                                    exit={{ height: 0, opacity: 0, transition: { height: SPRING, opacity: LEAVE } }}
                                    className="-mx-2 -mt-2 shrink-0 overflow-hidden px-2 pt-2 pb-2.5"
                                >
                                    <AnimatePresence initial={false} mode="popLayout">
                                        <motion.div key={bar} {...RISE}>
                                            {bar === 'restart' && restart ? (
                                                <RestartBar
                                                    restart={restart}
                                                    onShowScreen={onShowScreen}
                                                    onDismiss={() => store.dismissRestart(pane.id)}
                                                    onRetry={() => {
                                                        store.dismissRestart(pane.id);
                                                        store.restartAgent(pane, restart.thenPrompt);
                                                    }}
                                                />
                                            ) : bar === 'prompt' ? (
                                                <PromptBanner store={store} pane={pane} onChat={() => composer.current?.focus()} />
                                            ) : (
                                                <>
                                                    <AnimatePresence initial={false}>
                                                        {subagentsShown && subagents.length > 0 && (
                                                            <SubagentList key="subagents" backend={store.backend} paneID={pane.id} subagents={subagents} />
                                                        )}
                                                    </AnimatePresence>
                                                    {/* Stretched, so the pill stands exactly as tall as the working bar. */}
                                                    <div className="flex items-stretch gap-2">
                                                        <AnimatePresence initial={false} mode="popLayout">
                                                            {subagents.length > 0 && (
                                                                <SubagentPill
                                                                    key="pill"
                                                                    count={subagents.length}
                                                                    expanded={subagentsShown}
                                                                    onToggle={() => setSubagentsShown(v => !v)}
                                                                />
                                                            )}
                                                        </AnimatePresence>
                                                        {showsWorking && (
                                                            <div className="min-w-0 flex-1">
                                                                <WorkingBar store={store} pane={pane} activity={activity} turnStart={turnStart} />
                                                            </div>
                                                        )}
                                                    </div>
                                                </>
                                            )}
                                        </motion.div>
                                    </AnimatePresence>
                                </motion.div>
                            )}
                        </AnimatePresence>
                        <Composer
                            ref={composer}
                            store={store}
                            pane={pane}
                            placeholder={t('herdr.composer.placeholder', { name: agent })}
                            suggestion={pane.agentStatus === 'working' || pane.agentStatus === 'blocked' ? null : suggestion}
                            onSent={message => {
                                if (commandShowsOnScreen(pane, message)) onShowScreen();
                                else echoIfUnrecorded(message);
                                setSuggestion(null);
                                setSent(n => n + 1);
                                following.current = true;
                            }}
                        />
                        {/* What Claude Code shows under its prompt box: model, effort, folder… */}
                        <SessionInfo settings={state?.settings ?? null} home={state?.home ?? null} />
                    </div>
                </div>
            </MotionConfig>
        </AnnotateContext.Provider>
    );
}
