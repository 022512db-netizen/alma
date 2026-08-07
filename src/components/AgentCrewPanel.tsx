import { useCallback, useEffect, useMemo, useRef, useState, type KeyboardEvent as ReactKeyboardEvent, type MouseEvent as ReactMouseEvent } from 'react';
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
import { Badge } from '@/components/ui/badge';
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

function CrewRichText({ children, className }: { children?: string | null; className?: string }) {
    if (!children) return null;

    return (
        <Response
            className={cn(
                '[&_h1]:text-base [&_h1]:font-semibold [&_h1]:text-foreground [&_h2]:text-sm [&_h2]:font-semibold [&_h2]:text-foreground [&_h3]:text-sm [&_h3]:font-medium [&_h3]:text-foreground [&_ol]:pl-5 [&_ul]:pl-5 [&_li]:marker:text-muted-foreground [&_p]:my-0 [&_p+*]:mt-2 [&_pre]:max-h-56 [&_pre]:overflow-auto [&_pre]:rounded-lg [&_pre]:border [&_pre]:border-border/60 [&_pre]:bg-background/50 [&_pre]:p-3 [&_code]:break-words',
                className
            )}
        >
            {children}
        </Response>
    );
}

/**
 * Timeline card shell. These are clickable now, so they carry the flat hover
 * and a focus ring — no lift, no shadow change, nothing that turns a list of
 * cards into a bumpy surface.
 */
const CARD_CLASS =
    'cursor-pointer rounded-2xl border border-border/50 bg-background/70 px-3 py-3 shadow-sm transition-colors hover:border-border hover:bg-muted/40 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/40 dark:bg-background/40';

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
        <section className="rounded-[22px] border border-border/60 bg-card p-4 shadow-sm">
            <div className="flex items-start justify-between gap-3">
                <div className="min-w-0">
                    <p className="text-[11px] font-medium text-muted-foreground/70">{t('chat.crew.mission', 'Mission')}</p>
                    <h4 className="mt-1 text-sm font-semibold text-foreground">{mission.title}</h4>
                    <CrewRichText className="mt-1 text-xs leading-5 text-muted-foreground">{mission.objective}</CrewRichText>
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
                    <Badge variant="outline" className={cn('border px-2 py-1 text-[11px] font-medium capitalize', missionStatusTone(mission.status))}>
                        {mission.status}
                    </Badge>
                </div>
            </div>

            <div className="mt-3 grid grid-cols-3 gap-2 text-left">
                <div className="rounded-2xl bg-black/[0.03] px-3 py-2 dark:bg-white/[0.04]">
                    <div className="text-[10px] uppercase tracking-[0.18em] text-muted-foreground/70">{t('chat.crew.running', 'Running')}</div>
                    <div className="mt-1 text-lg font-semibold text-foreground">{mission.summary.activeRuns}</div>
                </div>
                <div className="rounded-2xl bg-black/[0.03] px-3 py-2 dark:bg-white/[0.04]">
                    <div className="text-[10px] uppercase tracking-[0.18em] text-muted-foreground/70">{t('chat.crew.completed', 'Done')}</div>
                    <div className="mt-1 text-lg font-semibold text-foreground">{mission.summary.completedRuns}</div>
                </div>
                <div className="rounded-2xl bg-black/[0.03] px-3 py-2 dark:bg-white/[0.04]">
                    <div className="text-[10px] uppercase tracking-[0.18em] text-muted-foreground/70">{t('chat.crew.handoffs', 'Handoffs')}</div>
                    <div className="mt-1 text-lg font-semibold text-foreground">{mission.handoffs.length}</div>
                </div>
            </div>

            <div className="mt-4 space-y-3">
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
                                <div className="mt-2 flex items-center gap-2 text-sm font-medium text-foreground">
                                    <span>{item.payload.fromRunId ? t('chat.crew.delegated', 'Delegated') : t('chat.crew.spawned', 'Spawned')}</span>
                                    <ArrowRight className="size-3.5 text-muted-foreground" />
                                    <span>{item.payload.toAgentName}</span>
                                </div>
                                <CrewRichText className="mt-2 text-xs leading-5 text-muted-foreground">{item.payload.packet.goal}</CrewRichText>
                                <div className="mt-2 flex flex-wrap gap-2">
                                    <Badge variant="secondary" className="rounded-full bg-secondary/70 px-2 py-0.5 text-[11px] font-medium">
                                        {item.payload.packet.writeBack}
                                    </Badge>
                                    <Badge variant="outline" className="rounded-full px-2 py-0.5 text-[11px] font-medium capitalize">
                                        {item.payload.status}
                                    </Badge>
                                </div>
                                {item.payload.packet.deliverable && (
                                    <div className="mt-2">
                                        <p className="text-[11px] font-medium leading-5 text-muted-foreground">{t('chat.crew.deliverable', 'Deliverable')}</p>
                                        <CrewRichText className="mt-1 text-[11px] leading-5 text-muted-foreground">
                                            {item.payload.packet.deliverable}
                                        </CrewRichText>
                                    </div>
                                )}
                                <CrewRichText className="mt-2 text-[11px] leading-5 text-foreground/80">{item.payload.resultSummary}</CrewRichText>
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
                                <div className="mt-2 flex items-center justify-between gap-3">
                                    <div className="min-w-0">
                                        <p className="truncate text-sm font-medium text-foreground">{item.payload.agentName}</p>
                                        <p className="text-[11px] uppercase tracking-[0.18em] text-muted-foreground/70">{item.payload.executionMode}</p>
                                    </div>
                                    <span className={cn('shrink-0 text-xs font-medium capitalize', runStatusTone(item.payload.status))}>
                                        {item.payload.status}
                                    </span>
                                </div>
                                <CrewRichText className="mt-2 text-xs leading-5 text-muted-foreground">{item.payload.inputSummary}</CrewRichText>
                                <CrewRichText className="mt-2 text-[11px] leading-5 text-foreground/80">{item.payload.outputSummary}</CrewRichText>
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
    const jumpToWork = useCallback(
        (mission: AgentMissionWithTimeline, run?: AgentRunRecord | null) => {
            setCrewJump({ token: Date.now(), threadId: mission.threadId, taskId: run?.taskId, messageId: mission.rootMessageId });
            navigate(`/chat/${mission.threadId}`);
            setOpen(false);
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
                        <span className="inline-flex h-[18px] min-w-[18px] items-center justify-center rounded-full bg-muted px-1 text-[10px] font-semibold tabular-nums text-muted-foreground">
                            {totals.runs}
                        </span>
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
                        title="Drag to resize"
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
                        <div className="space-y-4">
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
