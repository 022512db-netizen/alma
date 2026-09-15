import { useCallback, useEffect, useMemo, useRef, useState, type KeyboardEvent as ReactKeyboardEvent, type MouseEvent as ReactMouseEvent } from 'react';
import i18n from '@/lib/i18n';
import useSWR from 'swr';
import { useNavigate } from 'react-router-dom';
import { useSetAtom } from 'jotai';
import { crewJumpAtom } from '@/atoms/crewJump';
import { ArrowRight, ArrowUpRight, CheckCircle2, Clock3, GitBranch, Loader2, Users, XCircle } from 'lucide-react';
import { chatApiClient } from '@/services';
import { newChatThreadManager as chatThreadManager } from '@/lib/newChatThreads';
import type { AgentCrewTimeline, AgentHandoffRecord, AgentMissionWithTimeline, AgentRunRecord } from '@/types';
import { useI18n } from '@/hooks';
import { cn } from '@/lib/utils';
import { Button } from '@/components/ui/button';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { Response } from '@/components/ai-elements/response';
import { HarnessTimelineView } from '@/components/HarnessTimelineView';

interface AgentCrewPanelProps {
    threadId: string;
    className?: string;
}

type TimelineItem = { type: 'handoff'; createdAt: string; payload: AgentHandoffRecord } | { type: 'run'; createdAt: string; payload: AgentRunRecord };

const fetchCrewTimeline = async (threadId: string): Promise<AgentCrewTimeline> => {
    return chatApiClient.getThreadAgentCrew(threadId);
};

function formatTimeLabel(timestamp: string): string {
    const date = new Date(timestamp);
    if (Number.isNaN(date.getTime())) {
        return '';
    }

    return new Intl.DateTimeFormat(undefined, {
        hour: '2-digit',
        minute: '2-digit',
        month: 'short',
        day: 'numeric',
    }).format(date);
}

function missionStatusTone(status: AgentMissionWithTimeline['status']): string {
    switch (status) {
        case 'completed':
            return 'border-border/60 text-emerald-600 dark:text-emerald-400';
        case 'failed':
            return 'border-border/60 text-red-600 dark:text-red-400';
        default:
            return 'border-border/60 text-muted-foreground';
    }
}

function runStatusTone(status: AgentRunRecord['status']): string {
    switch (status) {
        case 'completed':
            return 'text-emerald-600 dark:text-emerald-400';
        case 'failed':
        case 'cancelled':
            return 'text-red-600 dark:text-red-400';
        default:
            return 'text-muted-foreground';
    }
}

function buildTimelineItems(mission: AgentMissionWithTimeline): TimelineItem[] {
    return [
        ...mission.handoffs.map(handoff => ({
            type: 'handoff' as const,
            createdAt: handoff.createdAt,
            payload: handoff,
        })),
        ...mission.runs.map(run => ({
            type: 'run' as const,
            createdAt: run.createdAt,
            payload: run,
        })),
    ].sort((left, right) => new Date(left.createdAt).getTime() - new Date(right.createdAt).getTime());
}

function RunStatusIcon({ status }: { status: AgentRunRecord['status'] }) {
    if (status === 'completed') {
        return <CheckCircle2 className="size-3.5" />;
    }
    if (status === 'failed' || status === 'cancelled') {
        return <XCircle className="size-3.5" />;
    }
    if (status === 'running') {
        return <Loader2 className="size-3.5 animate-spin" />;
    }

    return <Clock3 className="size-3.5" />;
}

/**
 * Summary text inside the panel, optionally cropped to `clampLines`.
 *
 * The panel is an index, not a second copy of the transcript: a run's summary
 * is frequently the entire research note, and rendering all of it pushed the
 * next run a full screen away — the same note appearing twice, once on the
 * handoff and once on the run it spawned. Clicking any card now jumps to the
 * real thing in the thread, so a few lines here is enough to recognise it by.
 *
 * A clamped preview is rendered as PLAIN TEXT, not markdown. Cropping the
 * rendered markdown to a height cuts through the middle of a line — glyphs
 * sliced in half, because headings and blockquotes each bring their own line
 * height and nothing lands on a clean boundary. Flattened to text it is one
 * inline formatting context, so `line-clamp` ends it on a whole line with an
 * ellipsis, and a two-line preview stops rendering a document heading inside
 * itself. Full markdown is still what you get when nothing is clamped.
 */
const CLAMP_CLASS: Record<number, string> = { 1: 'line-clamp-1', 2: 'line-clamp-2', 3: 'line-clamp-3', 4: 'line-clamp-4' };

/** Markdown → one line of readable text, for previews only. */
function toPreviewText(markdown: string): string {
    return markdown
        .replace(/```[\s\S]*?```/g, ' ')
        .replace(/`([^`]*)`/g, '$1')
        .replace(/!\[[^\]]*\]\([^)]*\)/g, ' ')
        .replace(/\[([^\]]*)\]\([^)]*\)/g, '$1')
        .replace(/^\s{0,3}#{1,6}\s+/gm, '')
        .replace(/^\s{0,3}>\s?/gm, '')
        .replace(/^\s{0,3}[-*+]\s+/gm, '')
        .replace(/^\s{0,3}\d+\.\s+/gm, '')
        .replace(/\*\*|__|~~|\*|_/g, '')
        .replace(/\s+/g, ' ')
        .trim();
}
function CrewRichText({ children, className, clampLines }: { children?: string | null; className?: string; clampLines?: number }) {
    if (!children) return null;

    if (clampLines) {
        const preview = toPreviewText(children);
        if (!preview) return null;
        return <p className={cn(CLAMP_CLASS[clampLines] ?? 'line-clamp-2', className)}>{preview}</p>;
    }

    const body = (
        <Response
            className={cn(
                '[&_h1]:text-base [&_h1]:font-semibold [&_h1]:text-foreground [&_h2]:text-sm [&_h2]:font-semibold [&_h2]:text-foreground [&_h3]:text-sm [&_h3]:font-medium [&_h3]:text-foreground [&_ol]:pl-5 [&_ul]:pl-5 [&_li]:marker:text-muted-foreground [&_p]:my-0 [&_p+*]:mt-2 [&_pre]:max-h-56 [&_pre]:overflow-auto [&_pre]:rounded-lg [&_pre]:border [&_pre]:border-border/60 [&_pre]:bg-background/50 [&_pre]:p-3 [&_code]:break-words',
                className
            )}
        >
            {children}
        </Response>
    );

    return body;
}

/**
 * Timeline entry shell — deliberately NOT a box.
 *
 * The panel is already a box; a bordered mission section inside it, holding
 * bordered entries, made three nested frames before any content, and the
 * badges added a fourth. Boxes inside boxes read as visual noise, not as
 * structure. What actually separates these entries is the timeline rail beside
 * them and the space between them, so the frames were doing nothing the rail
 * wasn't already doing.
 *
 * Hover is the only fill, and it exists to say "clickable" — a flat background
 * change, no border appearing, no lift, no shadow.
 */
const CARD_CLASS =
    '-mx-2 cursor-pointer rounded-lg px-2 py-1.5 transition-colors hover:bg-muted/50 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/40';

/**
 * Turn a whole timeline card into "take me to this work".
 *
 * The corner arrow alone is a 20px target on a card the size of a paragraph,
 * and it is the one thing a reader watching a subagent wants to hit. The card
 * body carries it now; the arrow stays purely as the visible affordance.
 *
 * Deliberately a div with role=button rather than a real <button>: these cards
 * render markdown — links, code, lists — and nesting that inside a button is
 * invalid HTML and eats its own interactions.
 *
 * Two things the naive version gets wrong, both immediately visible when
 * reading a long card:
 *  - Dragging to select text ends in a click. Without the selection check,
 *    highlighting a result summary throws the reader out of the panel.
 *  - Nested links and the arrow button must keep their own behaviour, so
 *    clicks originating inside one are left alone.
 *
 * The selection check is scoped to THIS card on purpose. `getSelection()` is
 * document-wide, so testing it alone means any stale highlight left anywhere
 * in the app — a sentence in the transcript behind the panel — silently eats
 * every click here, and the card just looks broken. Measured exactly that
 * while testing: the click landed, nothing happened.
 */
function cardJumpProps(onJump: () => void, label: string) {
    return {
        role: 'button' as const,
        tabIndex: 0,
        title: label,
        onClick: (event: ReactMouseEvent<HTMLDivElement>) => {
            if ((event.target as HTMLElement).closest('a,button')) return;
            const selection = window.getSelection();
            const selectingThisCard =
                selection !== null && selection.toString().length > 0 && selection.anchorNode !== null && event.currentTarget.contains(selection.anchorNode);
            if (selectingThisCard) return;
            onJump();
        },
        onKeyDown: (event: ReactKeyboardEvent<HTMLDivElement>) => {
            if (event.key !== 'Enter' && event.key !== ' ') return;
            event.preventDefault();
            onJump();
        },
    };
}

/** The run a handoff spawned — what "jump to this handoff" actually means. */
function runForHandoff(mission: AgentMissionWithTimeline, handoff: AgentHandoffRecord): AgentRunRecord | null {
    return mission.runs.find(run => run.id === handoff.toRunId) ?? mission.runs.find(run => run.spawnedByHandoffId === handoff.id) ?? null;
}

function CrewMissionCard({
    mission,
    onJump,
}: {
    mission: AgentMissionWithTimeline;
    /** Jump to the thread location of this mission (run-precise when a run is given). */
    onJump: (mission: AgentMissionWithTimeline, run?: AgentRunRecord | null) => void;
}) {
    const { t } = useI18n();
    const timelineItems = useMemo(() => buildTimelineItems(mission), [mission]);
    const jumpLabel = t('chat.crew.jumpToWork', 'View in thread');

    // Delegate to HarnessTimelineView for harness missions
    if (mission.harnessMode === 'sprint-harness') {
        return <HarnessTimelineView mission={mission} onJumpToRun={run => onJump(mission, run)} />;
    }

    return (
        <section className="border-border/50 py-4 first:pt-0 last:pb-0 [&:not(:first-child)]:border-t">
            <div className="flex items-start justify-between gap-3">
                <div className="min-w-0">
                    {/* No "Mission" kicker: the panel is titled Crew and every
                        section here is a mission — the label only cost a line. */}
                    <h4 className="text-sm font-semibold text-foreground">{mission.title}</h4>
                    <CrewRichText clampLines={2} className="mt-1 text-xs leading-5 text-muted-foreground">
                        {mission.objective}
                    </CrewRichText>
                </div>
                <div className="flex shrink-0 items-center gap-1">
                    <Button
                        type="button"
                        variant="ghost"
                        size="icon"
                        title={jumpLabel}
                        aria-label={jumpLabel}
                        className="size-6 text-muted-foreground/60 hover:text-foreground"
                        onClick={() => onJump(mission)}
                    >
                        <ArrowUpRight className="size-3.5" />
                    </Button>
                    {/* Plain toned text, matching how a RUN already shows its status.
                        A framed badge here was the last box in a header that no
                        longer has any. */}
                    <span className={cn('text-xs font-medium capitalize', missionStatusTone(mission.status))}>{mission.status}</span>
                </div>
            </div>

            {/* Three numbers do not need three boxes. As a single line they read
                in one pass and give the timeline back most of a screen. */}
            <div className="mt-2 flex flex-wrap items-baseline gap-x-4 gap-y-1 text-xs text-muted-foreground">
                <span>
                    <span className="font-semibold text-foreground tabular-nums">{mission.summary.activeRuns}</span> {t('chat.crew.running', 'Running')}
                </span>
                <span>
                    <span className="font-semibold text-foreground tabular-nums">{mission.summary.completedRuns}</span> {t('chat.crew.completed', 'Done')}
                </span>
                <span>
                    <span className="font-semibold text-foreground tabular-nums">{mission.handoffs.length}</span> {t('chat.crew.handoffs', 'Handoffs')}
                </span>
            </div>

            <div className="mt-3 space-y-2">
                {timelineItems.map((item, index) => (
                    <div key={`${item.type}-${item.payload.id}`} className="grid grid-cols-[14px_1fr] gap-3">
                        <div className="relative flex justify-center">
                            <span className="mt-1.5 size-2.5 rounded-full bg-foreground/70" />
                            {index < timelineItems.length - 1 && <span className="absolute top-4 bottom-[-14px] w-px bg-border/80" />}
                        </div>

                        {item.type === 'handoff' ? (
                            <div className={CARD_CLASS} {...cardJumpProps(() => onJump(mission, runForHandoff(mission, item.payload)), jumpLabel)}>
                                <div className="flex items-center gap-2 text-[11px] font-medium uppercase tracking-[0.18em] text-muted-foreground/70">
                                    <GitBranch className="size-3.5" />
                                    {t('chat.crew.handoff', 'Handoff')}
                                    <span className="ml-auto normal-case tracking-normal">{formatTimeLabel(item.createdAt)}</span>
                                    <Button
                                        type="button"
                                        variant="ghost"
                                        size="icon"
                                        title={jumpLabel}
                                        aria-label={jumpLabel}
                                        className="size-5 text-muted-foreground/50 hover:text-foreground"
                                        onClick={() => onJump(mission, runForHandoff(mission, item.payload))}
                                    >
                                        <ArrowUpRight className="size-3" />
                                    </Button>
                                </div>
                                <div className="mt-1.5 flex items-center gap-2 text-sm font-medium text-foreground">
                                    <span>{item.payload.fromRunId ? t('chat.crew.delegated', 'Delegated') : t('chat.crew.spawned', 'Spawned')}</span>
                                    <ArrowRight className="size-3.5 text-muted-foreground" />
                                    <span>{item.payload.toAgentName}</span>
                                </div>
                                <CrewRichText clampLines={2} className="mt-1.5 text-xs leading-5 text-muted-foreground">
                                    {item.payload.packet.goal}
                                </CrewRichText>
                                {/* Two words do not need two frames. As muted text they sit in
                                    the entry instead of floating on top of it — and it sidesteps
                                    the retro themes resolving badge fills to white. */}
                                <div className="mt-1 flex flex-wrap items-center gap-x-1.5 text-[11px] text-muted-foreground">
                                    <span>{item.payload.packet.writeBack}</span>
                                    <span aria-hidden>·</span>
                                    <span className="capitalize">{item.payload.status}</span>
                                </div>
                                {item.payload.packet.deliverable && (
                                    <CrewRichText clampLines={2} className="mt-1.5 text-[11px] leading-5 text-muted-foreground">
                                        {item.payload.packet.deliverable}
                                    </CrewRichText>
                                )}
                                {/* A handoff's result summary is the run's output verbatim; the
                                    run card right below shows the same text. Two lines is enough
                                    to tell them apart, and the thread has the whole thing. */}
                                <CrewRichText clampLines={2} className="mt-1.5 text-[11px] leading-5 text-foreground/80">
                                    {item.payload.resultSummary}
                                </CrewRichText>
                            </div>
                        ) : (
                            <div className={CARD_CLASS} {...cardJumpProps(() => onJump(mission, item.payload), jumpLabel)}>
                                <div className="flex items-center gap-2 text-[11px] font-medium uppercase tracking-[0.18em] text-muted-foreground/70">
                                    <RunStatusIcon status={item.payload.status} />
                                    {t('chat.crew.run', 'Run')}
                                    <span className="ml-auto normal-case tracking-normal">{formatTimeLabel(item.createdAt)}</span>
                                    <Button
                                        type="button"
                                        variant="ghost"
                                        size="icon"
                                        title={jumpLabel}
                                        aria-label={jumpLabel}
                                        className="size-5 text-muted-foreground/50 hover:text-foreground"
                                        onClick={() => onJump(mission, item.payload)}
                                    >
                                        <ArrowUpRight className="size-3" />
                                    </Button>
                                </div>
                                <div className="mt-1.5 flex items-center justify-between gap-3">
                                    <div className="min-w-0">
                                        <p className="truncate text-sm font-medium text-foreground">{item.payload.agentName}</p>
                                        <p className="text-[11px] uppercase tracking-[0.18em] text-muted-foreground/70">{item.payload.executionMode}</p>
                                    </div>
                                    <span className={cn('shrink-0 text-xs font-medium capitalize', runStatusTone(item.payload.status))}>
                                        {item.payload.status}
                                    </span>
                                </div>
                                <CrewRichText clampLines={2} className="mt-1.5 text-xs leading-5 text-muted-foreground">
                                    {item.payload.inputSummary}
                                </CrewRichText>
                                <CrewRichText clampLines={3} className="mt-1.5 text-[11px] leading-5 text-foreground/80">
                                    {item.payload.outputSummary}
                                </CrewRichText>
                            </div>
                        )}
                    </div>
                ))}
            </div>
        </section>
    );
}

const CREW_PANEL_MIN_WIDTH = 360;
const CREW_PANEL_WIDTH_KEY = 'agent-crew-panel-width';

export function AgentCrewPanel({ threadId, className }: AgentCrewPanelProps) {
    const { t } = useI18n();

    // Resizable width (drag the left edge — the panel is anchored to the right of its trigger).
    const navigate = useNavigate();
    const setCrewJump = useSetAtom(crewJumpAtom);
    const [open, setOpen] = useState(false);
    // Click a card → land in the thread where that work is happening. The atom
    // carries the anchor; Chat.tsx scrolls once the thread's messages are in.
    //
    // The panel deliberately stays OPEN. Jumping is how you follow a crew — you
    // check one run, then the next — and closing the panel on every click means
    // reopening and re-finding your place each time. The popover is non-modal,
    // so the thread behind it stays live and scrolls into position underneath.
    const jumpToWork = useCallback(
        (mission: AgentMissionWithTimeline, run?: AgentRunRecord | null) => {
            setCrewJump({ token: Date.now(), threadId: mission.threadId, taskId: run?.taskId, messageId: mission.rootMessageId });
            navigate(`/chat/${mission.threadId}`);
        },
        [navigate, setCrewJump]
    );
    const [panelWidth, setPanelWidth] = useState<number>(() => {
        if (typeof window === 'undefined') return 420;
        const saved = Number(localStorage.getItem(CREW_PANEL_WIDTH_KEY));
        return Number.isFinite(saved) && saved >= CREW_PANEL_MIN_WIDTH ? saved : 420;
    });
    const dragRef = useRef<{ startX: number; startWidth: number } | null>(null);

    useEffect(() => {
        try {
            localStorage.setItem(CREW_PANEL_WIDTH_KEY, String(panelWidth));
        } catch {
            /* ignore */
        }
    }, [panelWidth]);

    useEffect(() => {
        const onMove = (e: MouseEvent) => {
            if (!dragRef.current) return;
            const { startX, startWidth } = dragRef.current;
            const maxWidth = Math.max(CREW_PANEL_MIN_WIDTH, window.innerWidth - 32);
            // Anchored right → dragging the left handle left (smaller clientX) widens it.
            const next = Math.min(maxWidth, Math.max(CREW_PANEL_MIN_WIDTH, startWidth + (startX - e.clientX)));
            setPanelWidth(next);
        };
        const onUp = () => {
            if (!dragRef.current) return;
            dragRef.current = null;
            document.body.style.userSelect = '';
            document.body.style.cursor = '';
        };
        window.addEventListener('mousemove', onMove);
        window.addEventListener('mouseup', onUp);
        return () => {
            window.removeEventListener('mousemove', onMove);
            window.removeEventListener('mouseup', onUp);
        };
    }, []);

    const startResize = useCallback(
        (e: React.MouseEvent) => {
            e.preventDefault();
            e.stopPropagation();
            dragRef.current = { startX: e.clientX, startWidth: panelWidth };
            document.body.style.userSelect = 'none';
            document.body.style.cursor = 'ew-resize';
        },
        [panelWidth]
    );

    const { data, isLoading, mutate } = useSWR(threadId ? `agent-crew-${threadId}` : null, () => fetchCrewTimeline(threadId), {
        revalidateOnFocus: false,
        revalidateOnReconnect: false,
        dedupingInterval: 1000,
        // No refreshInterval — the listener below already triggers mutate() on every
        // event that can change crew state (subagent add/complete, generation
        // completed/error). Polling every 2s while idle was a steady source of
        // background renders + DB queries, contributing to "Alma not responding".
    });

    useEffect(() => {
        if (!threadId) {
            return;
        }

        // Coalesce the high-frequency streaming events (subagent_message_*) so the timeline
        // refetches + re-renders at most ~every 700ms instead of on every event. The burst of
        // full re-renders during generation was starving the compositor and making the status
        // spinners stutter. Terminal events flush immediately so the final state isn't delayed.
        const THROTTLE_MS = 700;
        let lastRun = 0;
        let trailing: ReturnType<typeof setTimeout> | null = null;
        const runMutate = () => {
            lastRun = Date.now();
            void mutate();
        };
        const throttledMutate = () => {
            const elapsed = Date.now() - lastRun;
            if (elapsed >= THROTTLE_MS) {
                if (trailing) {
                    clearTimeout(trailing);
                    trailing = null;
                }
                runMutate();
            } else if (!trailing) {
                trailing = setTimeout(() => {
                    trailing = null;
                    runMutate();
                }, THROTTLE_MS - elapsed);
            }
        };

        const unsubscribe = chatThreadManager.addListener(message => {
            const payload = message.data as { threadId?: string; context?: { threadId?: string } };
            const sameThread = payload?.threadId === threadId || payload?.context?.threadId === threadId;

            if (!sameThread) {
                return;
            }

            if (message.type === 'generation_completed' || message.type === 'generation_error' || message.type === 'error') {
                if (trailing) {
                    clearTimeout(trailing);
                    trailing = null;
                }
                runMutate();
            } else if (message.type === 'subagent_message_added' || message.type === 'subagent_message_completed') {
                throttledMutate();
            }
        });

        return () => {
            if (trailing) {
                clearTimeout(trailing);
            }
            unsubscribe();
        };
    }, [mutate, threadId]);

    const missions = useMemo(() => data?.missions || [], [data?.missions]);
    const totals = useMemo(() => {
        return missions.reduce(
            (acc, mission) => {
                acc.missions += 1;
                acc.runs += mission.summary.totalRuns;
                acc.active += mission.summary.activeRuns;
                return acc;
            },
            { missions: 0, runs: 0, active: 0 }
        );
    }, [missions]);

    if (missions.length === 0) {
        return null;
    }

    return (
        <div className={cn('pointer-events-auto', className)}>
            <Popover open={open} onOpenChange={setOpen}>
                <PopoverTrigger asChild>
                    <Button
                        variant="outline"
                        size="sm"
                        className="h-7 gap-1.5 rounded-full border-border/60 bg-background/60 px-2.5 text-xs font-medium text-foreground/90 shadow-sm backdrop-blur transition-colors hover:bg-muted/60 supports-[backdrop-filter]:bg-background/45"
                    >
                        <Users className="size-3.5 text-muted-foreground" />
                        <span>{t('chat.crew.title', 'Crew')}</span>
                        {/*
                         * Plain number, inheriting the pill's own colour.
                         *
                         * It used to be a filled `bg-muted`/`text-muted-foreground` chip, which
                         * is a pairing that only holds where those two tokens contrast. Under
                         * the retro themes the pill sits in the navy title bar and both resolve
                         * to white — measured rgb(255,255,255) on rgb(255,255,255), an invisible
                         * digit inside a blank white block. Inheriting cannot fail that way, and
                         * one less filled shape is one less thing in the title bar.
                         */}
                        <span className="text-[11px] font-semibold tabular-nums opacity-70">{totals.runs}</span>
                    </Button>
                </PopoverTrigger>

                <PopoverContent
                    side="bottom"
                    align="end"
                    sideOffset={8}
                    style={{ width: `${panelWidth}px` }}
                    className="relative max-w-[calc(100vw-2rem)] overflow-hidden rounded-[28px] border p-0 shadow-md"
                >
                    {/* Left-edge resize handle (panel is anchored right; drag left to widen). */}
                    <div
                        onMouseDown={startResize}
                        onClick={e => e.stopPropagation()}
                        title={i18n.t('common.dragToResize')}
                        className="group absolute inset-y-0 left-0 z-20 flex w-2 cursor-ew-resize items-center justify-center"
                    >
                        <span className="h-10 w-1 rounded-full bg-border/70 transition-colors group-hover:bg-primary/60" />
                    </div>

                    <div className="border-b border-border/60 px-5 py-4">
                        <div className="flex items-start justify-between gap-3">
                            <div>
                                <h3 className="text-base font-semibold text-foreground">{t('chat.crew.title', 'Crew')}</h3>
                                <p className="mt-1 text-xs leading-5 text-muted-foreground">
                                    {t('chat.crew.summary', {
                                        defaultValue: '{{missions}} missions, {{runs}} runs, {{active}} active',
                                        ...totals,
                                    })}
                                </p>
                            </div>
                            {isLoading && (
                                <span className="mt-1 inline-flex animate-spin [will-change:transform]">
                                    <Loader2 className="size-4 text-muted-foreground" />
                                </span>
                            )}
                        </div>
                    </div>

                    <div className="max-h-[70vh] overflow-y-auto px-4 py-4">
                        <div>
                            {missions.map(mission => (
                                <CrewMissionCard key={mission.id} mission={mission} onJump={jumpToWork} />
                            ))}
                        </div>
                    </div>
                </PopoverContent>
            </Popover>
        </div>
    );
}
