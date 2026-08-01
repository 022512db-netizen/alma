'use client';

/**
 * ActivitySegment — the agent's inner monologue, collapsed.
 *
 * One segment renders an entire run of agent activity (reasoning + tool
 * calls) as a single unit, following the Magic Patterns chat-thread
 * redesign reference:
 *
 *  - Phases are chronological occurrences, never deduped by type: an
 *    explore → edit → explore run is three phases, and the avatar stack
 *    IS the execution order.
 *  - Loud while live: the rail follows the live phase with no chevron —
 *    you never click to see what it's doing right now.
 *  - Quiet in history: on completion the whole segment folds into one
 *    32px row ("N tools used"), and the reply becomes the dominant thing.
 *  - Selection and expansion are one state: clicking an avatar highlights
 *    it and opens its rail in the same gesture; re-selecting collapses.
 *  - The counting rule: a thinking phase counts as ONE unit no matter how
 *    many streamed thought blocks it absorbed.
 *  - Liveness: at every moment the agent is working, exactly one thing on
 *    screen must be visibly alive. Never zero (the orb fills prose/tool
 *    gaps), never two (the orb yields to any active phase).
 */

import { Fragment, memo, useEffect, useMemo, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import type { DynamicToolUIPart, ReasoningUIPart, ToolUIPart, UIMessage } from 'ai';
import { BrainIcon, SearchIcon, PencilIcon, TerminalSquareIcon, WrenchIcon, ChevronDownIcon, XCircleIcon, ListTreeIcon } from 'lucide-react';
import { cn } from '@/lib/utils';
import { Response } from '@/components/ai-elements/response';
import { useI18n } from '@/hooks/useI18n';
import { useToolGroupSummary, pickToolGroupTitle } from '@/hooks/useToolGroupSummary';
import '@/../public/loading/ripple-loader/ripple-loader.css';

type UIPart = UIMessage['parts'][number];

export interface ActivityItem {
    part: UIPart;
    index: number;
}

export type ActivityPhaseKind = 'thinking' | 'exploring' | 'making' | 'running' | 'generic';

export interface ActivityPhase {
    kind: ActivityPhaseKind;
    items: ActivityItem[];
    startIndex: number;
}

const isReasoning = (part: UIPart): part is ReasoningUIPart => (part as { type?: string }).type === 'reasoning';

const isToolish = (part: UIPart): part is ToolUIPart | DynamicToolUIPart => {
    const t = (part as { type?: string }).type;
    return typeof t === 'string' && (t.startsWith('tool-') || t === 'dynamic-tool');
};

function toolNameOf(part: ToolUIPart | DynamicToolUIPart): string {
    if (part.type === 'dynamic-tool') {
        const raw = part.toolName as unknown;
        if (typeof raw === 'string') return raw || 'tool';
        if (raw && typeof raw === 'object') {
            const obj = raw as Record<string, unknown>;
            if (typeof obj.name === 'string') return obj.name;
            if (typeof obj.id === 'string') return obj.id;
        }
        return 'tool';
    }
    return part.type.replace(/^tool-/, '');
}

const EXPLORING_TOOLS = new Set(['Read', 'Glob', 'Grep', 'LS', 'ToolSearch', 'WebSearch', 'WebFetch', 'SearchThread', 'ReadThread', 'TaskList', 'TaskGet']);
const MAKING_TOOLS = new Set(['Edit', 'Write', 'MultiEdit', 'NotebookEdit']);
const RUNNING_TOOLS = new Set(['Bash', 'BashOutput', 'KillShell', 'run_script']);

function phaseKindOf(part: UIPart): ActivityPhaseKind {
    if (isReasoning(part)) return 'thinking';
    if (isToolish(part)) {
        const name = toolNameOf(part);
        if (EXPLORING_TOOLS.has(name)) return 'exploring';
        if (MAKING_TOOLS.has(name)) return 'making';
        if (RUNNING_TOOLS.has(name)) return 'running';
        return 'generic';
    }
    return 'generic';
}

/** Chronological phase builder — consecutive same-kind activity merges, a kind switch opens a new phase. */
// eslint-disable-next-line react-refresh/only-export-components
export function buildActivityPhases(items: ActivityItem[]): ActivityPhase[] {
    const phases: ActivityPhase[] = [];
    for (const item of items) {
        const kind = phaseKindOf(item.part);
        const last = phases[phases.length - 1];
        if (last && last.kind === kind) {
            last.items.push(item);
        } else {
            phases.push({ kind, items: [item], startIndex: item.index });
        }
    }
    return phases;
}

/** The counting rule: a thinking phase is one unit; every tool call is one unit. */
// eslint-disable-next-line react-refresh/only-export-components
export function countActivityUnits(phases: ActivityPhase[]): number {
    return phases.reduce((sum, p) => sum + (p.kind === 'thinking' ? 1 : p.items.length), 0);
}

const PHASE_ICONS: Record<ActivityPhaseKind, typeof WrenchIcon> = {
    thinking: BrainIcon,
    exploring: SearchIcon,
    making: PencilIcon,
    running: TerminalSquareIcon,
    generic: WrenchIcon,
};

interface ActivityRow {
    verb: string;
    object: string;
    plus?: number;
    minus?: number;
    error?: boolean;
    running?: boolean;
}

const countLines = (s: unknown): number => (typeof s === 'string' && s.length > 0 ? s.split('\n').length : 0);

function shortenPath(p: string): string {
    const parts = p.split('/').filter(Boolean);
    return parts.length <= 3 ? p.replace(/^\//, '') : parts.slice(-3).join('/');
}

const asRecord = (v: unknown): Record<string, unknown> => (v && typeof v === 'object' ? (v as Record<string, unknown>) : {});

/** One terse rail row per tool call: verb + object (+ diffstat). */
function rowForToolPart(part: ToolUIPart | DynamicToolUIPart): ActivityRow {
    const name = toolNameOf(part);
    const input = asRecord('input' in part ? part.input : undefined);
    const error = part.state === 'output-error' || part.state === 'output-denied';
    const running = part.state === 'input-streaming' || part.state === 'input-available';
    const filePath = typeof input.file_path === 'string' ? shortenPath(input.file_path) : '';

    switch (name) {
        case 'Read':
            return { verb: 'Read', object: filePath || '…', error, running };
        case 'Glob':
            return { verb: 'Globbed', object: String(input.pattern ?? ''), error, running };
        case 'Grep':
            return { verb: 'Searched', object: String(input.pattern ?? ''), error, running };
        case 'WebSearch':
            return { verb: 'Searched web', object: String(input.query ?? ''), error, running };
        case 'WebFetch':
            return { verb: 'Fetched', object: String(input.url ?? ''), error, running };
        case 'Edit': {
            const minus = countLines(input.old_string);
            const plus = countLines(input.new_string);
            return { verb: 'Edited', object: filePath || '…', plus, minus, error, running };
        }
        case 'MultiEdit':
            return { verb: 'Edited', object: filePath || '…', error, running };
        case 'Write': {
            const plus = countLines(input.content);
            return { verb: 'Wrote', object: filePath || '…', plus, error, running };
        }
        case 'NotebookEdit':
            return { verb: 'Edited', object: filePath || String(input.notebook_path ?? '…'), error, running };
        case 'Bash': {
            const label = typeof input.description === 'string' && input.description ? input.description : String(input.command ?? '').slice(0, 80);
            return { verb: 'Ran', object: label, error, running };
        }
        case 'BashOutput':
            return { verb: 'Checked', object: 'shell output', error, running };
        case 'TaskOutput':
            return { verb: 'Checked', object: `task ${String(input.task_id ?? '').slice(0, 9)}`.trim(), error, running };
        case 'KillShell':
            return { verb: 'Killed', object: 'shell', error, running };
        case 'run_script': {
            const label = typeof input.description === 'string' && input.description ? input.description : 'code script';
            return { verb: 'Ran', object: label, error, running };
        }
        case 'Skill':
            return { verb: 'Used skill', object: String(input.skill ?? input.name ?? ''), error, running };
        case 'TodoWrite':
            return { verb: 'Updated', object: 'todos', error, running };
        default: {
            // Generic: prettify tool name, show the most identifying input value.
            const firstString = Object.values(input).find(v => typeof v === 'string' && v.length > 0 && v.length < 200) as string | undefined;
            return { verb: name.replace(/[_-]+/g, ' '), object: firstString ?? '', error, running };
        }
    }
}

/** Header label for a phase — present-progressive while live, past tense in history. */
function phaseLabel(phase: ActivityPhase, live: boolean, thinkingSeconds?: number): { verb: string; rest: string } {
    const n = phase.items.length;
    switch (phase.kind) {
        case 'thinking':
            if (live) return { verb: 'Thinking', rest: '' };
            return thinkingSeconds ? { verb: 'Thought', rest: `for ${thinkingSeconds}s` } : { verb: 'Thought', rest: '' };
        case 'exploring': {
            const reads = phase.items.filter(({ part }) => isToolish(part) && toolNameOf(part as ToolUIPart | DynamicToolUIPart) === 'Read').length;
            const rest = reads === n ? `${n} file${n === 1 ? '' : 's'}` : `${n} place${n === 1 ? '' : 's'}`;
            return { verb: live ? 'Exploring' : 'Explored', rest };
        }
        case 'making': {
            let creates = 0;
            let edits = 0;
            for (const { part } of phase.items) {
                if (isToolish(part) && toolNameOf(part as ToolUIPart | DynamicToolUIPart) === 'Write') creates++;
                else edits++;
            }
            const pieces: string[] = [];
            if (creates) pieces.push(`${creates} create${creates === 1 ? '' : 's'}`);
            if (edits) pieces.push(`${edits} edit${edits === 1 ? '' : 's'}`);
            return { verb: live ? 'Making' : 'Made', rest: pieces.join(', ') };
        }
        case 'running':
            return { verb: live ? 'Running' : 'Ran', rest: `${n} command${n === 1 ? '' : 's'}` };
        default: {
            const names = new Set(phase.items.filter(({ part }) => isToolish(part)).map(({ part }) => toolNameOf(part as ToolUIPart | DynamicToolUIPart)));
            if (names.size === 1) {
                const nm = [...names][0].replace(/[_-]+/g, ' ');
                return { verb: live ? 'Using' : 'Used', rest: n === 1 ? nm : `${nm} ×${n}` };
            }
            return { verb: live ? 'Working' : 'Worked', rest: `${n} step${n === 1 ? '' : 's'}` };
        }
    }
}

/** True when every item in the phase has reached a terminal state. */
function phaseSettled(phase: ActivityPhase): boolean {
    return phase.items.every(({ part }) => {
        if (isReasoning(part)) return (part as ReasoningUIPart).state !== 'streaming';
        if (isToolish(part)) {
            const s = (part as ToolUIPart | DynamicToolUIPart).state;
            return s === 'output-available' || s === 'output-error' || s === 'output-denied';
        }
        return true;
    });
}

/** The liveness marker: the ripple-loader (62-frame sprite mask, tinted via currentColor). */
export const ActivityOrb = ({ label }: { label: string }) => (
    <div className="activity-orb-appear flex h-8 items-center gap-2.5 text-muted-foreground">
        {/* Nudge left so the ripple's center sits on the rail line (x=12, avatar center). */}
        <span className="ripple-loader ml-[2px] shrink-0" style={{ '--ripple-loader-size': '20px' } as React.CSSProperties} aria-hidden />
        <span className="shimmer-text shimmer-text-active text-sm font-medium">{label}</span>
    </div>
);

export interface ActivitySegmentProps {
    segmentKey: string;
    /** Message id — keys the persisted model-generated group summary. */
    messageId: string;
    items: ActivityItem[];
    isLive: boolean;
    /** Reasoning duration for the whole message (used when the segment has a single thinking phase). */
    thinkingSeconds?: number;
    /** Suppress the gap orb (e.g. while a sibling subagent card is the live thing — never two). */
    suppressOrb?: boolean;
    /** Renders the full existing tool block (detail expansion + approval cards). */
    renderFullPart: (item: ActivityItem, opts?: { expanded?: boolean }) => ReactNode;
    /** Tool call ids that must always render their full block (pending approvals). */
    forcedOpenToolCallIds?: ReadonlySet<string>;
}

// Selection survives virtualized unmount/remount (same pattern as the old
// tool-group collapsed-state map).
const segmentSelectionState = new Map<string, number | null>();
const segmentOpenRowsState = new Map<string, Set<string>>();
const segmentTimelineState = new Map<string, boolean>();

export const ActivitySegment = memo(function ActivitySegment({
    segmentKey,
    messageId,
    items,
    isLive,
    thinkingSeconds,
    suppressOrb,
    renderFullPart,
    forcedOpenToolCallIds,
}: ActivitySegmentProps) {
    const phases = useMemo(() => buildActivityPhases(items), [items]);
    const [selectedPhase, setSelectedPhaseRaw] = useState<number | null>(() => segmentSelectionState.get(segmentKey) ?? null);
    const [openRowSet, setOpenRowSetRaw] = useState<Set<string>>(() => segmentOpenRowsState.get(segmentKey) ?? new Set());
    const setSelectedPhase = (updater: number | null | ((prev: number | null) => number | null)) => {
        setSelectedPhaseRaw(prev => {
            const next = typeof updater === 'function' ? updater(prev) : updater;
            segmentSelectionState.set(segmentKey, next);
            return next;
        });
    };
    const setOpenRowSet = (updater: (prev: Set<string>) => Set<string>) => {
        setOpenRowSetRaw(prev => {
            const next = updater(prev);
            segmentOpenRowsState.set(segmentKey, next);
            return next;
        });
    };

    // Live → the rail follows the live phase; on completion fold back to the single row.
    const wasLiveRef = useRef(isLive);
    useEffect(() => {
        if (wasLiveRef.current && !isLive) setSelectedPhase(null);
        wasLiveRef.current = isLive;
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [isLive]);

    const lastPhaseIndex = phases.length - 1;
    const livePhaseActive = isLive && phases.length > 0 && !phaseSettled(phases[lastPhaseIndex]);
    const openPhaseIndex = isLive ? lastPhaseIndex : selectedPhase;
    const openPhase = openPhaseIndex !== null && openPhaseIndex >= 0 ? phases[openPhaseIndex] : null;

    const units = countActivityUnits(phases);
    const singleThinkingOnly = phases.length === 1 && phases[0].kind === 'thinking';
    const allThinking = phases.every(p => p.kind === 'thinking');

    // Model-generated one-line summary of the whole group (persisted server-side,
    // stable across reloads) replaces the bare "N tools used" once available.
    const { getCurrentLanguage } = useI18n();
    const toolCallIds = useMemo(
        () =>
            items
                .filter(({ part }) => isToolish(part))
                .map(({ part }) => (part as ToolUIPart | DynamicToolUIPart).toolCallId)
                .filter((id): id is string => typeof id === 'string'),
        [items]
    );
    const groupSummaries = useToolGroupSummary({
        messageId,
        toolCallIds,
        sealed: !isLive,
        enabled: !allThinking && toolCallIds.length >= 1,
    });
    const summaryTitle = pickToolGroupTitle(groupSummaries, getCurrentLanguage());

    const toggleRow = (key: string) => {
        setOpenRowSet(prev => {
            const next = new Set(prev);
            if (next.has(key)) next.delete(key);
            else next.add(key);
            return next;
        });
    };

    // Timeline view: every phase in execution order, instead of one selected group.
    const [timelineMode, setTimelineModeRaw] = useState<boolean>(() => segmentTimelineState.get(segmentKey) ?? false);
    // Hovering a rail entry gently lights up its phase avatar in the stack.
    const [hoverPhase, setHoverPhase] = useState<number | null>(null);
    const setTimelineMode = (v: boolean) => {
        segmentTimelineState.set(segmentKey, v);
        setTimelineModeRaw(v);
    };

    if (phases.length === 0) return null;

    const headerLabel = openPhase
        ? phaseLabel(openPhase, isLive && openPhaseIndex === lastPhaseIndex, singleThinkingOnly || openPhase.kind === 'thinking' ? thinkingSeconds : undefined)
        : null;

    const timelineOpen = timelineMode && !isLive;
    const railOpen = timelineOpen || !!openPhase;

    /** Rows (or thinking text) for one phase — shared by grouped and timeline views. */
    const renderPhaseBody = (phase: ActivityPhase, phaseIndex: number) => {
        const hoverProps = {
            onMouseEnter: () => setHoverPhase(phaseIndex),
            onMouseLeave: () => setHoverPhase(prev => (prev === phaseIndex ? null : prev)),
        };
        if (phase.kind === 'thinking') {
            return (
                <div className="text-muted-foreground [&_p]:my-1 text-sm" {...hoverProps}>
                    <Response>{phase.items.map(({ part }) => (isReasoning(part) ? (part as ReasoningUIPart).text : '')).join('\n\n')}</Response>
                </div>
            );
        }
        return phase.items.map(item => {
            if (!isToolish(item.part)) return null;
            const toolPart = item.part as ToolUIPart | DynamicToolUIPart;
            const row = rowForToolPart(toolPart);
            const rowKey = `${segmentKey}-row-${item.index}`;
            const forced = forcedOpenToolCallIds?.has(toolPart.toolCallId) ?? false;
            const detailOpen = forced || openRowSet.has(rowKey);
            // The terse row is THE tool header — every tool, always. Clicking
            // toggles the headless detail body below it; the row never swaps
            // into a different style.
            return (
                <div key={rowKey} {...hoverProps}>
                    <button
                        type="button"
                        onClick={() => !forced && toggleRow(rowKey)}
                        className={cn('flex w-full items-baseline gap-1.5 rounded px-1.5 -mx-1.5 py-0.5 text-left transition-colors', 'hover:bg-muted/60')}
                    >
                        {row.running && <span className="size-1.5 self-center shrink-0 rounded-full bg-amber-500/80 animate-pulse" />}
                        {row.error && <XCircleIcon className="size-3 self-center shrink-0 text-red-500/80" />}
                        <span className={cn('shrink-0 font-medium', row.error ? 'text-red-600 dark:text-red-400' : 'text-foreground/85')}>{row.verb}</span>
                        <span className="min-w-0 flex-1 truncate text-left text-muted-foreground">{row.object}</span>
                        {(row.plus !== undefined || row.minus !== undefined) && (
                            <span className="shrink-0 font-mono text-xs tabular-nums">
                                {row.plus !== undefined && row.plus > 0 && <span className="text-emerald-600 dark:text-emerald-400">+{row.plus}</span>}
                                {row.minus !== undefined && row.minus > 0 && <span className="ml-1 text-red-600 dark:text-red-400">-{row.minus}</span>}
                            </span>
                        )}
                        <ChevronDownIcon
                            className={cn('size-3.5 shrink-0 self-center text-muted-foreground/50 transition-transform', detailOpen && 'rotate-180')}
                        />
                    </button>
                    {detailOpen && <div className="pt-1">{renderFullPart(item)}</div>}
                </div>
            );
        });
    };

    return (
        <div
            className="min-w-[300px] max-w-xl text-sm"
            data-segment-key={segmentKey}
            data-selected-phase={String(selectedPhase)}
            data-open-rows={openRowSet.size}
        >
            {/* Header: avatar stack + label (+ chevron in history) */}
            <div
                className={cn(
                    'group/ahdr flex h-8 items-center gap-2.5',
                    !isLive && '-mx-2 rounded-md px-2 transition-colors duration-150 hover:bg-[var(--activity-hover-bg)]'
                )}
            >
                <div className="flex items-center">
                    {phases.map((phase, i) => {
                        const Icon = PHASE_ICONS[phase.kind];
                        const isOpen = openPhaseIndex === i;
                        const isAlive = isLive && i === lastPhaseIndex && livePhaseActive;
                        // Poker-stack (per the reference): a light overlap with the
                        // NEWEST avatar on top — like dealt cards landing on the pile —
                        // and a ring of page background separating the circles.
                        const stacked = phases.length > 1;
                        return (
                            <button
                                key={`${segmentKey}-avatar-${i}`}
                                type="button"
                                disabled={isLive}
                                aria-label={`${phase.kind} phase`}
                                onClick={() => {
                                    setTimelineMode(false);
                                    setSelectedPhase(prev => (prev === i ? null : i));
                                }}
                                style={stacked ? { marginLeft: i === 0 ? 0 : -7, zIndex: isOpen || isAlive ? 50 : i + 1 } : { marginLeft: i === 0 ? 0 : 4 }}
                                className={cn(
                                    'relative flex size-6 shrink-0 items-center justify-center rounded-full border transition-all duration-150',
                                    stacked && 'ring-2 ring-background group-hover/ahdr:ring-[var(--activity-hover-bg)]',
                                    isOpen ? 'border-foreground/35 bg-muted text-foreground' : 'border-border bg-background text-muted-foreground',
                                    !isOpen && hoverPhase === i && 'border-muted-foreground/60 text-foreground',
                                    !isLive && 'hover:z-50 hover:border-muted-foreground/60 hover:text-foreground',
                                    isAlive && 'activity-avatar-alive'
                                )}
                            >
                                <Icon className="size-3" />
                            </button>
                        );
                    })}
                </div>
                {isLive && headerLabel ? (
                    <span className={cn('truncate', livePhaseActive && 'shimmer-text shimmer-text-active')}>
                        <span className="font-medium text-foreground">{headerLabel.verb}</span>
                        {headerLabel.rest && <span className="text-muted-foreground"> {headerLabel.rest}</span>}
                    </span>
                ) : (
                    <>
                        {/* History: the label area toggles — expand when closed, collapse when open.
                            The model-generated summary stays put in both states; the
                            phase-specific label lives at the top of the rail instead. */}
                        <button
                            type="button"
                            className="group flex min-w-0 flex-1 items-center gap-2 text-left"
                            onClick={() => {
                                if (railOpen) {
                                    setTimelineMode(false);
                                    setSelectedPhase(null);
                                } else {
                                    // Default expansion is the timeline — the whole run in
                                    // execution order; avatars drill into a single phase.
                                    setTimelineMode(true);
                                    setSelectedPhase(null);
                                }
                            }}
                        >
                            {allThinking ? (
                                // A pure-thinking segment is a pause, not tool use.
                                <span>
                                    <span className="font-medium text-foreground">Thought</span>
                                    {thinkingSeconds ? <span className="text-muted-foreground"> for {thinkingSeconds}s</span> : null}
                                </span>
                            ) : (
                                <span className="truncate font-medium text-foreground">{summaryTitle ?? `${units} tool${units === 1 ? '' : 's'} used`}</span>
                            )}
                        </button>
                        {!allThinking && phases.length > 1 && (
                            <button
                                type="button"
                                aria-label="Timeline view"
                                title="Timeline view"
                                onClick={() => {
                                    const next = !timelineMode;
                                    setTimelineMode(next);
                                    // Entering timeline clears phase selection; leaving it
                                    // returns to the grouped view still expanded.
                                    setSelectedPhase(next ? null : lastPhaseIndex);
                                }}
                                className={cn(
                                    'flex size-6 shrink-0 items-center justify-center rounded transition-colors',
                                    timelineMode ? 'bg-muted text-foreground' : 'text-muted-foreground/70 hover:text-foreground'
                                )}
                            >
                                <ListTreeIcon className="size-3.5" />
                            </button>
                        )}
                        <button
                            type="button"
                            aria-label={railOpen ? 'Collapse activity' : 'Expand activity'}
                            onClick={() => {
                                if (railOpen) {
                                    setTimelineMode(false);
                                    setSelectedPhase(null);
                                } else {
                                    setTimelineMode(true);
                                    setSelectedPhase(null);
                                }
                            }}
                            className="flex size-6 shrink-0 items-center justify-center text-muted-foreground/70 transition-colors hover:text-foreground"
                        >
                            <ChevronDownIcon className={cn('size-4 transition-transform', railOpen && 'rotate-180')} />
                        </button>
                    </>
                )}
            </div>

            {/* Rail — grouped: the selected phase; timeline: every phase in execution
                order, one flat uniform rhythm, no per-phase captions (the steps
                speak for themselves; only thinking text keeps its label). */}
            {timelineOpen ? (
                <div className="ml-3 space-y-2 border-l border-border/70 pl-4 pt-2 pb-1">
                    {phases.map((phase, i) => {
                        if (phase.kind === 'thinking') {
                            const label = phaseLabel(phase, false, thinkingSeconds);
                            return (
                                <div key={`${segmentKey}-tl-${i}`} className="space-y-1">
                                    <div>
                                        <span className="font-medium text-foreground/85">{label.verb}</span>
                                        {label.rest && <span className="text-muted-foreground"> {label.rest}</span>}
                                    </div>
                                    {renderPhaseBody(phase, i)}
                                </div>
                            );
                        }
                        return <Fragment key={`${segmentKey}-tl-${i}`}>{renderPhaseBody(phase, i)}</Fragment>;
                    })}
                </div>
            ) : (
                openPhase && (
                    <div className="ml-3 space-y-1.5 border-l border-border/70 pl-4 pt-1.5 pb-1">
                        {/* Tool rows speak for themselves — only thinking text gets a caption. */}
                        {!isLive && headerLabel && !allThinking && openPhase.kind === 'thinking' && (
                            <div>
                                <span className="font-medium text-foreground/85">{headerLabel.verb}</span>
                                {headerLabel.rest && <span className="text-muted-foreground"> {headerLabel.rest}</span>}
                            </div>
                        )}
                        {openPhaseIndex !== null && renderPhaseBody(openPhase, openPhaseIndex)}
                    </div>
                )
            )}

            {/* Liveness gap: everything settled but the turn is still going — the orb keeps one thing alive. */}
            {isLive && !livePhaseActive && !suppressOrb && <ActivityOrb label="Following the thread" />}
        </div>
    );
});
