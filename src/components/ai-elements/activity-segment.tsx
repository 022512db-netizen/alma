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
 *  - Loud while live: the run is a deck of cards — the live phase on top,
 *    the phases before it peeking out underneath — and no chevron; you
 *    never click to see what it's doing right now. The deck never shrinks
 *    while the turn runs: the thread is bottom-anchored, so swapping a long
 *    thought for a one-line tool row yanked the whole thread to the previous
 *    message (or, held at its old height, showed a blank screen). The
 *    deck's footprint is the tallest card dealt (capped low); each card is
 *    cut to its own content, and one with more than the cap scrolls inside
 *    itself.
 *  - Quiet in history: when the turn ends the whole segment folds into one
 *    32px row ("N tools used"), and the reply becomes the dominant thing.
 *    That fold is the turn's single settle, and it happens under a reply
 *    the reader is already looking at, pinned to the bottom.
 *  - Selection and expansion are one state: clicking an avatar highlights
 *    it and opens its rail in the same gesture; re-selecting collapses.
 *  - The counting rule: a thinking phase counts as ONE unit no matter how
 *    many streamed thought blocks it absorbed.
 *  - Liveness: at every moment the agent is working, exactly one thing on
 *    screen must be visibly alive. Never zero (the orb fills prose/tool
 *    gaps), never two (the orb yields to any active phase).
 */

import { Fragment, memo, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import type { DynamicToolUIPart, ReasoningUIPart, ToolUIPart, UIMessage } from 'ai';
import { ChevronDownIcon, XCircleIcon, ListTreeIcon } from 'lucide-react';
import type { IconNode } from 'lucide-react';
import { __iconNode as brainIconNode } from 'lucide-react/dist/esm/icons/brain.js';
import { __iconNode as searchIconNode } from 'lucide-react/dist/esm/icons/search.js';
import { __iconNode as pencilIconNode } from 'lucide-react/dist/esm/icons/pencil.js';
import { __iconNode as terminalSquareIconNode } from 'lucide-react/dist/esm/icons/square-terminal.js';
import { __iconNode as wrenchIconNode } from 'lucide-react/dist/esm/icons/wrench.js';
import { cn } from '@/lib/utils';
import { Response } from '@/components/ai-elements/response';
import { useI18n } from '@/hooks/useI18n';
// Module-level label builders (rowForToolPart / phaseLabel) run outside any
// component, so they use the i18n instance directly; the components that call
// them subscribe via useI18n and re-render on language change.
import i18n from '@/lib/i18n';
import { useToolGroupSummary, pickToolGroupTitle } from '@/hooks/useToolGroupSummary';
import { CollapseRegion } from './collapse-region';
import { joinReasoningParts } from '@/lib/joinReasoningParts';
import { LoadingOrb } from '@/components/ui/loading-orb';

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

/** Seconds spent inside THIS thinking phase, from the per-part
 *  `reasoningDurationMs` the server stamps. undefined for parts that predate
 *  the annotation — callers then fall back to the message-level figure, which
 *  is only safe when there is a single thinking phase to attribute it to. */
function phaseThinkingSeconds(phase: ActivityPhase): number | undefined {
    let ms = 0;
    let found = false;
    for (const { part } of phase.items) {
        const d = (part as { reasoningDurationMs?: unknown }).reasoningDurationMs;
        if (typeof d === 'number' && Number.isFinite(d) && d >= 0) {
            ms += d;
            found = true;
        }
    }
    return found ? Math.max(1, Math.round(ms / 1000)) : undefined;
}

// Phase avatars (brain / search / pencil / square-terminal / wrench glyphs from
// lucide). The stacks draw the same five glyphs hundreds of times per thread
// (eight avatars per segment, dozens of segments per subagent card). A full
// lucide component is an <svg> plus one <path> per stroke — nine DOM nodes for
// the brain — which made avatar icons ~40% of a big thread's DOM. Each glyph
// is instead defined once as a <symbol> in a body-level sprite and every
// avatar is a two-node <svg><use/></svg>; stroke styling stays on the outer
// svg so `currentColor` and the size classes behave exactly like before.
const PHASE_ICON_SPRITE_ID = 'alma-phase-icon-sprite';
const PHASE_ICON_NODES: Record<ActivityPhaseKind, IconNode> = {
    thinking: brainIconNode,
    exploring: searchIconNode,
    making: pencilIconNode,
    running: terminalSquareIconNode,
    generic: wrenchIconNode,
};
const phaseSymbolId = (kind: ActivityPhaseKind) => `alma-phase-icon-${kind}`;

function ensurePhaseIconSprite(): void {
    if (typeof document === 'undefined' || document.getElementById(PHASE_ICON_SPRITE_ID)) return;
    const NS = 'http://www.w3.org/2000/svg';
    const sprite = document.createElementNS(NS, 'svg');
    sprite.id = PHASE_ICON_SPRITE_ID;
    sprite.setAttribute('aria-hidden', 'true');
    sprite.style.cssText = 'position:absolute;width:0;height:0;overflow:hidden';
    for (const kind of Object.keys(PHASE_ICON_NODES) as ActivityPhaseKind[]) {
        const symbol = document.createElementNS(NS, 'symbol');
        symbol.id = phaseSymbolId(kind);
        symbol.setAttribute('viewBox', '0 0 24 24');
        for (const [tag, attrs] of PHASE_ICON_NODES[kind]) {
            const el = document.createElementNS(NS, tag);
            for (const [name, value] of Object.entries(attrs)) {
                if (name !== 'key') el.setAttribute(name, String(value));
            }
            symbol.appendChild(el);
        }
        sprite.appendChild(symbol);
    }
    document.body.appendChild(sprite);
}

function PhaseAvatarIcon({ kind, className }: { kind: ActivityPhaseKind; className?: string }) {
    return (
        <svg
            className={cn('lucide', className)}
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            strokeWidth={2}
            strokeLinecap="round"
            strokeLinejoin="round"
            aria-hidden="true"
        >
            <use href={`#${phaseSymbolId(kind)}`} />
        </svg>
    );
}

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
    const rawInput = asRecord('input' in part ? part.input : undefined);
    // ACP providers may wrap tool input as {toolCallId, toolName, args} — unwrap.
    const input = 'args' in rawInput && rawInput.args && typeof rawInput.args === 'object' ? asRecord(rawInput.args) : rawInput;
    const error = part.state === 'output-error' || part.state === 'output-denied';
    const running = part.state === 'input-streaming' || part.state === 'input-available';
    const filePath = typeof input.file_path === 'string' ? shortenPath(input.file_path) : '';

    switch (name) {
        case 'Read':
            return { verb: i18n.t('activity.verb.read'), object: filePath || '…', error, running };
        case 'Glob':
            return { verb: i18n.t('activity.verb.globbed'), object: String(input.pattern ?? ''), error, running };
        case 'Grep':
            return { verb: i18n.t('activity.verb.searched'), object: String(input.pattern ?? ''), error, running };
        case 'WebSearch':
            return { verb: i18n.t('activity.verb.searchedWeb'), object: String(input.query ?? ''), error, running };
        case 'WebFetch':
            return { verb: i18n.t('activity.verb.fetched'), object: String(input.url ?? ''), error, running };
        case 'Edit': {
            const minus = countLines(input.old_string);
            const plus = countLines(input.new_string);
            return { verb: i18n.t('activity.verb.edited'), object: filePath || '…', plus, minus, error, running };
        }
        case 'MultiEdit':
            return { verb: i18n.t('activity.verb.edited'), object: filePath || '…', error, running };
        case 'Write': {
            const plus = countLines(input.content);
            return { verb: i18n.t('activity.verb.wrote'), object: filePath || '…', plus, error, running };
        }
        case 'NotebookEdit':
            return { verb: i18n.t('activity.verb.edited'), object: filePath || String(input.notebook_path ?? '…'), error, running };
        case 'Bash': {
            const label = typeof input.description === 'string' && input.description ? input.description : String(input.command ?? '').slice(0, 80);
            return { verb: i18n.t('activity.verb.ran'), object: label, error, running };
        }
        case 'BashOutput':
            return { verb: i18n.t('activity.verb.checked'), object: i18n.t('activity.object.shellOutput'), error, running };
        case 'TaskOutput':
            return {
                verb: i18n.t('activity.verb.checked'),
                object: i18n.t('activity.object.task', { id: String(input.task_id ?? '').slice(0, 9) }).trim(),
                error,
                running,
            };
        case 'KillShell':
            return { verb: i18n.t('activity.verb.killed'), object: i18n.t('activity.object.shell'), error, running };
        case 'run_script': {
            const label = typeof input.description === 'string' && input.description ? input.description : i18n.t('activity.object.codeScript');
            return { verb: i18n.t('activity.verb.ran'), object: label, error, running };
        }
        case 'Skill':
            return { verb: i18n.t('activity.verb.usedSkill'), object: String(input.skill ?? input.name ?? ''), error, running };
        case 'TodoWrite':
            return { verb: i18n.t('activity.verb.updated'), object: i18n.t('activity.object.todos'), error, running };
        default: {
            // Generic: prettify tool name, show the most identifying input value.
            const firstString = Object.values(input).find(v => typeof v === 'string' && v.length > 0 && v.length < 200) as string | undefined;
            return { verb: name.replace(/[_-]+/g, ' '), object: firstString ?? '', error, running };
        }
    }
}

/**
 * The terse tool row — THE tool header wherever agent activity renders (the
 * main-agent rail/timeline AND subagent task cards, which reuse this whole
 * segment). Clicking toggles the headless detail below it.
 */
const ActivityToolRow = ({
    row,
    detailOpen,
    onClick,
    showChevron = true,
}: {
    row: ActivityRow;
    detailOpen: boolean;
    onClick?: () => void;
    showChevron?: boolean;
}) => (
    <button
        type="button"
        onClick={onClick}
        disabled={!onClick}
        className={cn(
            'group/arow flex w-full items-baseline gap-1.5 rounded px-1.5 -mx-1.5 py-0.5 text-left text-sm transition-colors',
            onClick && 'hover:bg-muted/60'
        )}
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
        {/* Same rule as the segment header: no column of chevrons down the right
            edge at rest. The hover tint says the row opens; the mark appears with
            it and stays put, rotated, while the detail is open. */}
        {showChevron && (
            <ChevronDownIcon
                className={cn(
                    'size-3.5 shrink-0 self-center text-muted-foreground/50 transition-[opacity,transform] duration-150',
                    detailOpen ? 'rotate-180 opacity-100' : 'opacity-0 group-hover/arow:opacity-100'
                )}
            />
        )}
    </button>
);

/** Header label for a phase — present-progressive while live, past tense in history. */
function phaseLabel(phase: ActivityPhase, live: boolean, thinkingSeconds?: number): { verb: string; rest: string } {
    const n = phase.items.length;
    switch (phase.kind) {
        case 'thinking':
            if (live) return { verb: i18n.t('activity.phase.thinking'), rest: '' };
            return {
                verb: i18n.t('activity.phase.thought'),
                rest: thinkingSeconds ? i18n.t('activity.phase.thoughtFor', { seconds: thinkingSeconds }) : '',
            };
        case 'exploring': {
            const reads = phase.items.filter(({ part }) => isToolish(part) && toolNameOf(part as ToolUIPart | DynamicToolUIPart) === 'Read').length;
            const rest = reads === n ? i18n.t('activity.phase.files', { count: n }) : i18n.t('activity.phase.places', { count: n });
            return { verb: live ? i18n.t('activity.phase.exploring') : i18n.t('activity.phase.explored'), rest };
        }
        case 'making': {
            let creates = 0;
            let edits = 0;
            for (const { part } of phase.items) {
                if (isToolish(part) && toolNameOf(part as ToolUIPart | DynamicToolUIPart) === 'Write') creates++;
                else edits++;
            }
            const pieces: string[] = [];
            if (creates) pieces.push(i18n.t('activity.phase.creates', { count: creates }));
            if (edits) pieces.push(i18n.t('activity.phase.edits', { count: edits }));
            return { verb: live ? i18n.t('activity.phase.making') : i18n.t('activity.phase.made'), rest: pieces.join(', ') };
        }
        case 'running':
            return {
                verb: live ? i18n.t('activity.phase.running') : i18n.t('activity.phase.ran'),
                rest: i18n.t('activity.phase.commands', { count: n }),
            };
        default: {
            const names = new Set(phase.items.filter(({ part }) => isToolish(part)).map(({ part }) => toolNameOf(part as ToolUIPart | DynamicToolUIPart)));
            if (names.size === 1) {
                const nm = [...names][0].replace(/[_-]+/g, ' ');
                return { verb: live ? i18n.t('activity.phase.using') : i18n.t('activity.phase.used'), rest: n === 1 ? nm : `${nm} ×${n}` };
            }
            return {
                verb: live ? i18n.t('activity.phase.working') : i18n.t('activity.phase.worked'),
                rest: i18n.t('activity.phase.steps', { count: n }),
            };
        }
    }
}

/**
 * The terse phase lines, for surfaces that show what a live turn is doing but
 * cannot render the segment itself (the focus-mode composer floating over a
 * preview). It reads through the SAME phase grouping and the SAME labels as
 * the timeline, so a second surface can never drift into a second vocabulary.
 */
// eslint-disable-next-line react-refresh/only-export-components
export function activityPulse(parts: readonly UIPart[], isLive: boolean): { current: string; recent: string[] } {
    const items: ActivityItem[] = [];
    parts.forEach((part, index) => {
        if (isReasoning(part) || isToolish(part)) items.push({ part, index });
    });
    const phases = buildActivityPhases(items);
    if (!phases.length) return { current: '', recent: [] };
    const line = (phase: ActivityPhase, live: boolean) => {
        const { verb, rest } = phaseLabel(phase, live, phaseThinkingSeconds(phase));
        return rest ? `${verb} ${rest}` : verb;
    };
    const lastIndex = phases.length - 1;
    return {
        // Only the newest phase can still be running; earlier ones are history
        // even mid-turn, and labelling them "live" would claim two live things.
        current: line(phases[lastIndex], isLive && !phaseSettled(phases[lastIndex])),
        recent: phases.slice(0, lastIndex).map(p => line(p, false)),
    };
}

/** True when every item in the phase has reached a terminal state. */
// Long runs collapse their tail: only the newest few avatars stack, everything
// older folds into a "+N" capsule.
const MAX_VISIBLE_PHASES = 8;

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

/**
 * The liveness marker between phases. Which animation this is lives in
 * `loading-orb.tsx` with every other loading state, so the gap orb and the
 * pre-generation status line never drift apart.
 */
export const ActivityOrb = ({ label }: { label: string }) => (
    <div className="activity-orb-appear flex h-8 items-center gap-2.5 text-muted-foreground">
        {/* 20px keeps the orb's center on the rail line (x=12, avatar center). */}
        <LoadingOrb kind="followingThread" label={label} />
        <span className="shimmer-text shimmer-text-active text-sm font-medium">{label}</span>
    </div>
);

export interface ActivitySegmentProps {
    segmentKey: string;
    /** Message id — keys the persisted model-generated group summary. */
    messageId: string;
    items: ActivityItem[];
    isLive: boolean;
    /**
     * The message that owns this segment is still streaming. A segment that has
     * stopped being live (the reply text started under it) stays laid out until
     * the turn ends, so the fold — the one shrink of the turn — lands after
     * the reader's eye is on the reply, not while they are still reading it.
     */
    holdOpen?: boolean;
    /** Reasoning duration for the whole message (used when the segment has a single thinking phase). */
    thinkingSeconds?: number;
    /** Suppress the gap orb (e.g. while a sibling subagent card is the live thing — never two). */
    suppressOrb?: boolean;
    /** Model-generated group summaries are keyed to main-thread messages — subagent cards disable them. */
    summariesEnabled?: boolean;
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
// The live deck's card height (high-water) survives virtualized remounts too.
const segmentDeckHeight = new Map<string, number>();

/** Space reserved above the deck for the edges of the cards dealt before. */
const DECK_PEEK = 12;
const DECK_DEPTH = 3;

/**
 * The live run as a deck of cards: the phase running now is the card on top,
 * the phases before it are the cards underneath, showing only their edges.
 *
 * Why the deck doesn't jump: the thread is bottom-anchored, and phases have
 * wildly different heights (a long thought, then one Bash row). Snapping the
 * deck down under a reader pinned to the bottom jittered — it blanked the
 * screen or threw the reader back a message. So while the turn streams, the
 * deck keeps a FOOTPRINT, the tallest card dealt (capped low): a card swap
 * lands inside it, then it eases down to the new card a moment later. The
 * cards themselves are cut to their own content — a one-line card after a
 * long thought is a one-line card, never a tall empty box (users read that
 * box as a rendering bug). A card with more than the cap scrolls inside
 * itself, pinned to its newest line. Once the run is no longer live the
 * footprint is the card, so the reply never starts below a gap.
 */
function LiveDeck({
    segmentKey,
    phases,
    renderCard,
    uncapped,
    live,
}: {
    segmentKey: string;
    phases: ActivityPhase[];
    renderCard: (phase: ActivityPhase, index: number) => ReactNode;

    /** A pending approval is in the top card — never hide its buttons behind a scroll. */
    uncapped: boolean;

    /** Streaming right now: the footprint holds its high-water so nothing below the deck moves. */
    live: boolean;
}) {
    const top = phases.length - 1;
    // The front card's own height, and the footprint's high-water.
    const [cardHeight, setCardHeight] = useState(0);
    const [footprint, setFootprintRaw] = useState(() => segmentDeckHeight.get(segmentKey) ?? 0);
    const footprintRef = useRef(footprint);
    const contentRef = useRef<HTMLDivElement | null>(null);
    const scrollerRef = useRef<HTMLDivElement | null>(null);
    // Follow the newest line unless the reader scrolled up inside the card.
    const stickRef = useRef(true);
    const [scrolled, setScrolled] = useState(false);

    useLayoutEffect(() => {
        const content = contentRef.current;
        const scroller = scrollerRef.current;
        if (!content || !scroller) return;
        const measure = () => {
            const cap = uncapped ? Infinity : Math.min(220, Math.max(150, Math.round(window.innerHeight * 0.28)));
            // Card chrome: py-2.5 + 1px borders.
            const card = Math.min(cap, Math.ceil(content.offsetHeight) + 22);
            setCardHeight(card);
            if (card > footprintRef.current) {
                footprintRef.current = card;
                segmentDeckHeight.set(segmentKey, card);
                setFootprintRaw(card);
            }
            if (stickRef.current) scroller.scrollTop = scroller.scrollHeight;
        };
        measure();
        const ro = new ResizeObserver(measure);
        ro.observe(content);
        return () => ro.disconnect();
    }, [segmentKey, top, uncapped]);

    // The footprint is a shock absorber, not a reservation: a card swap lands
    // inside it without moving the thread, then it eases down to the card so
    // whatever renders below (an inline image, the next segment) never sits
    // under a gap for the rest of the turn.
    useEffect(() => {
        if (!live || cardHeight >= footprint) return;
        const timer = setTimeout(() => {
            footprintRef.current = cardHeight;
            segmentDeckHeight.set(segmentKey, cardHeight);
            setFootprintRaw(cardHeight);
        }, 1200);
        return () => clearTimeout(timer);
    }, [live, cardHeight, footprint, segmentKey]);

    // A newly dealt card starts at its top line... and then follows its tail.
    useLayoutEffect(() => {
        stickRef.current = true;
        setScrolled(false);
    }, [top]);

    const cards: ReactNode[] = [];
    for (let depth = Math.min(DECK_DEPTH - 1, top); depth >= 0; depth--) {
        const i = top - depth;
        const front = depth === 0;
        cards.push(
            <div
                key={`${segmentKey}-card-${i}`}
                className={cn(
                    'absolute rounded-lg border duration-300 ease-out',
                    front
                        ? 'activity-deck-deal border-border/80 bg-background transition-[top,left,right,border-color,background-color]'
                        : cn(
                              'transition-[top,left,right,border-color,background-color]',
                              depth === 1 ? 'border-foreground/15 bg-muted/70' : 'border-foreground/10 bg-muted/40'
                          )
                )}
                style={{ top: DECK_PEEK - depth * 6, left: depth * 12, right: depth * 12, height: cardHeight, zIndex: DECK_DEPTH - depth }}
                aria-hidden={!front}
            >
                {front ? (
                    <div
                        ref={scrollerRef}
                        className={cn('activity-deck-scroller h-full overflow-y-auto px-3 py-2.5', scrolled && 'activity-deck-faded')}
                        onScroll={e => {
                            const el = e.currentTarget;
                            stickRef.current = el.scrollHeight - el.scrollTop - el.clientHeight < 24;
                            setScrolled(el.scrollTop > 2);
                        }}
                    >
                        <div ref={contentRef} className="space-y-1.5">
                            {renderCard(phases[i], i)}
                        </div>
                    </div>
                ) : null}
            </div>
        );
    }
    return (
        <div
            className="relative mt-1.5 mb-1 transition-[height] duration-300 ease-out"
            style={{ height: (live ? Math.max(footprint, cardHeight) : cardHeight) + DECK_PEEK }}
            data-activity-deck
        >
            {cards}
        </div>
    );
}

export const ActivitySegment = memo(function ActivitySegment({
    segmentKey,
    messageId,
    items,
    isLive,
    holdOpen = false,
    thinkingSeconds,
    suppressOrb,
    summariesEnabled = true,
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

    // The reader may still fold a held segment by hand; the hold re-arms for
    // the next turn.
    const [holdDismissed, setHoldDismissed] = useState(false);
    useEffect(() => {
        if (!holdOpen) setHoldDismissed(false);
    }, [holdOpen]);
    // Held = laid out and growing: live, or waiting for the owning turn to end.
    const held = isLive || (holdOpen && !holdDismissed);

    // Turn over → fold back to the single row. A hold the reader ended by hand
    // keeps whatever they picked instead.
    const wasHeldRef = useRef(held);
    useEffect(() => {
        if (wasHeldRef.current && !held && !holdDismissed) setSelectedPhase(null);
        if (!held) segmentDeckHeight.delete(segmentKey);
        wasHeldRef.current = held;
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [held]);
    // Any manual view change on a held (finished, turn still running) segment
    // ends the hold: from then on it behaves like history.
    const leaveHold = () => {
        if (held && !isLive) setHoldDismissed(true);
    };

    const lastPhaseIndex = phases.length - 1;
    const livePhaseActive = isLive && phases.length > 0 && !phaseSettled(phases[lastPhaseIndex]);
    const openPhaseIndex = isLive ? lastPhaseIndex : selectedPhase;
    const openPhase = openPhaseIndex !== null && openPhaseIndex >= 0 ? phases[openPhaseIndex] : null;

    const units = countActivityUnits(phases);
    const allThinking = phases.every(p => p.kind === 'thinking');
    // The message-level `thinkingSeconds` is a whole-message total; showing it
    // on more than one phase would repeat the same figure on every "Thought"
    // row. Prefer the per-phase annotation, fall back to the total only when
    // this segment has exactly one thinking phase to pin it on.
    const thinkingPhaseCount = phases.reduce((n, p) => n + (p.kind === 'thinking' ? 1 : 0), 0);
    const secondsForThinkingPhase = (phase: ActivityPhase): number | undefined =>
        phaseThinkingSeconds(phase) ?? (thinkingPhaseCount === 1 ? thinkingSeconds : undefined);

    // The segment's root element: the scroll-anchor for expand/collapse below,
    // and the visibility anchor for the group summary just after.
    const rootRef = useRef<HTMLDivElement | null>(null);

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
        enabled: summariesEnabled && !allThinking && toolCallIds.length >= 1,
        // Only groups the reader actually scrolls to are worth a model call.
        anchorRef: rootRef,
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
    // The "+N" capsule splits into its droplets on hover (and merges back).
    const [overflowExpanded, setOverflowExpanded] = useState(false);
    // The droplets stay unmounted until the capsule is first hovered: a long
    // run hides dozens of phases, and each droplet is a button + svg. Mounting
    // them all in every history segment was ~a quarter of a big thread's DOM
    // and the main reason rows were expensive to bring on screen while
    // scrolling. First hover mounts them merged, the next frame splits them
    // so the drop animation still plays; after that they stay mounted.
    const [dropletsMounted, setDropletsMounted] = useState(false);
    useLayoutEffect(ensurePhaseIconSprite, []);
    const overflowHoverRef = useRef(false);
    // A selection inside the hidden range (from the timeline) opens the split
    // without a hover; keep the droplets mounted afterwards so they merge
    // back instead of vanishing.
    const selectionInHidden = selectedPhase !== null && selectedPhase < Math.max(0, phases.length - MAX_VISIBLE_PHASES);
    useEffect(() => {
        if (selectionInHidden) setDropletsMounted(true);
    }, [selectionInHidden]);
    useEffect(() => {
        if (!dropletsMounted || !overflowHoverRef.current) return;
        const id = requestAnimationFrame(() => {
            if (overflowHoverRef.current) setOverflowExpanded(true);
        });
        return () => cancelAnimationFrame(id);
    }, [dropletsMounted]);

    // Scroll anchoring: expanding/collapsing inserts big blocks into the
    // thread — without compensation the scroller (or its follow-bottom
    // logic) yanks the clicked header away. Capture the header's viewport
    // position before a toggle and restore it in the same frame after.
    const pendingAnchorRef = useRef<number | null>(null);
    const anchorBeforeToggle = () => {
        pendingAnchorRef.current = rootRef.current?.getBoundingClientRect().top ?? null;
        // Expanding is a reading gesture: disengage the chat's follow-bottom so
        // the growing rail below can't yank the view to the thread's end.
        window.dispatchEvent(new CustomEvent('alma-activity-toggle'));
    };
    // Header toggle: expand into the timeline (the whole run in execution
    // order; avatars drill into a single phase), collapse from anywhere.
    const toggleRail = () => {
        anchorBeforeToggle();
        leaveHold();
        setTimelineMode(held ? false : !railOpen);
        setSelectedPhase(null);
    };
    useLayoutEffect(() => {
        if (pendingAnchorRef.current === null) return;
        const target = pendingAnchorRef.current;
        pendingAnchorRef.current = null;
        const el = rootRef.current;
        if (!el) return;
        let scroller: HTMLElement | null = el.parentElement;
        while (scroller) {
            const style = getComputedStyle(scroller);
            if ((style.overflowY === 'auto' || style.overflowY === 'scroll') && scroller.scrollHeight > scroller.clientHeight) break;
            scroller = scroller.parentElement;
        }
        if (!scroller) return;
        const fixed = scroller;
        // Correcting AFTER the virtualizer's compensation paints one wrong
        // frame per fight round — visible bouncing. Instead, for a short
        // settle window, SWALLOW programmatic scroll writes on the scroller
        // (own-property shadow over the prototype accessors, applied before
        // paint) so the virtualizer's re-anchoring never lands, and keep a
        // per-frame delta corrector (via the native setter) for passive
        // layout shifts. Real user scrolling (wheel/touch) aborts instantly.
        const desc = Object.getOwnPropertyDescriptor(Element.prototype, 'scrollTop');
        const nativeGet = desc?.get;
        const nativeSet = desc?.set;
        const origScrollTo = fixed.scrollTo.bind(fixed);
        if (nativeGet && nativeSet) {
            Object.defineProperty(fixed, 'scrollTop', {
                configurable: true,
                get: () => nativeGet.call(fixed) as number,
                set: () => {
                    /* swallowed during settle */
                },
            });
            fixed.scrollTo = (() => {
                /* swallowed during settle */
            }) as typeof fixed.scrollTo;
        }
        let raf = 0;
        let cancelled = false;
        const stop = () => {
            if (cancelled) return;
            cancelled = true;
            cancelAnimationFrame(raf);
            if (nativeGet && nativeSet) {
                delete (fixed as { scrollTop?: unknown }).scrollTop;
                fixed.scrollTo = origScrollTo;
            }
            window.removeEventListener('wheel', stop, true);
            window.removeEventListener('touchmove', stop, true);
        };
        window.addEventListener('wheel', stop, true);
        window.addEventListener('touchmove', stop, true);
        const deadline = performance.now() + 600;
        const tick = () => {
            if (cancelled) return;
            // Re-query by key every frame: the virtualized list can remount the
            // segment's DOM node mid-settle, which would strand a stale ref.
            const live = document.querySelector(`[data-segment-key="${segmentKey}"]`) ?? el;
            const delta = live.getBoundingClientRect().top - target;
            if (Math.abs(delta) > 1 && nativeGet && nativeSet) {
                nativeSet.call(fixed, (nativeGet.call(fixed) as number) + delta);
            }
            if (performance.now() < deadline) raf = requestAnimationFrame(tick);
            else stop();
        };
        tick();
        return stop;
    }, [selectedPhase, timelineMode, segmentKey]);
    const setTimelineMode = (v: boolean) => {
        segmentTimelineState.set(segmentKey, v);
        setTimelineModeRaw(v);
    };

    if (phases.length === 0) return null;

    const headerLabel = openPhase
        ? phaseLabel(openPhase, isLive && openPhaseIndex === lastPhaseIndex, openPhase.kind === 'thinking' ? secondsForThinkingPhase(openPhase) : undefined)
        : null;

    const timelineOpen = held || timelineMode;
    const railOpen = timelineOpen || !!openPhase;
    // Liveness gap row: mounted for the WHOLE live turn so its appearance
    // never changes the thread height (bottom-anchored threads bounced on
    // every tool-gap otherwise). Only opacity flips: visible in gaps, faded
    // while a phase is actively running (the breathing avatar is the alive
    // cue then).
    const orbRow =
        isLive && !suppressOrb ? (
            <div className={cn('transition-opacity duration-300', livePhaseActive ? 'opacity-0' : 'opacity-100')} aria-hidden={livePhaseActive}>
                <ActivityOrb label="Following the thread" />
            </div>
        ) : null;

    /** Rows (or thinking text) for one phase — shared by grouped and timeline views. */
    const renderPhaseBody = (phase: ActivityPhase, phaseIndex: number) => {
        const hoverProps = {
            onMouseEnter: () => setHoverPhase(phaseIndex),
            onMouseLeave: () => setHoverPhase(prev => (prev === phaseIndex ? null : prev)),
        };
        if (phase.kind === 'thinking') {
            return (
                <div className="text-muted-foreground [&_p]:my-1 text-sm" {...hoverProps}>
                    <Response>{joinReasoningParts(phase.items.map(({ part }) => (isReasoning(part) ? (part as ReasoningUIPart).text : '')))}</Response>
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
                    <ActivityToolRow row={row} detailOpen={detailOpen} onClick={() => !forced && toggleRow(rowKey)} />
                    <CollapseRegion open={detailOpen} className="pt-1">
                        {renderFullPart(item)}
                    </CollapseRegion>
                </div>
            );
        });
    };

    return (
        <div
            ref={rootRef}
            className="min-w-[300px] text-sm"
            data-segment-key={segmentKey}
            data-selected-phase={String(selectedPhase)}
            data-open-rows={openRowSet.size}
        >
            {/* Header: avatar stack + label (+ inline disclosure mark in history) */}
            <div
                className={cn(
                    'group/ahdr flex h-8 items-center gap-2.5',
                    !isLive && '-mx-2 rounded-md px-2 transition-colors duration-150 hover:bg-[var(--activity-hover-bg)]'
                )}
            >
                <div className="flex items-center">
                    {/* Long runs collapse their tail: only the newest few avatars
                        stack; everything older folds into a "+N" chip (click →
                        timeline shows the whole run). Keeps the header one line
                        no matter how many tools the turn burned. */}
                    {(() => {
                        const hiddenCount = Math.max(0, phases.length - MAX_VISIBLE_PHASES);
                        const stacked = phases.length > 1;
                        const nodes: ReactNode[] = [];
                        if (hiddenCount > 0) {
                            const overflowHovered = hoverPhase !== null && hoverPhase < hiddenCount;
                            // Tighter droplet overlap for very long runs so the split stays on screen.
                            const dropletOverlap = hiddenCount > 12 ? -16 : -7;
                            // A selected droplet pins the split open — it only merges
                            // back once the selection leaves the hidden range.
                            const expanded = overflowExpanded || (selectedPhase !== null && selectedPhase < hiddenCount);
                            nodes.push(
                                <span
                                    key={`${segmentKey}-avatar-overflow`}
                                    className="relative z-0 flex items-center"
                                    onMouseEnter={() => {
                                        if (isLive) return;
                                        overflowHoverRef.current = true;
                                        if (dropletsMounted) setOverflowExpanded(true);
                                        else setDropletsMounted(true);
                                    }}
                                    onMouseLeave={() => {
                                        overflowHoverRef.current = false;
                                        setOverflowExpanded(false);
                                    }}
                                >
                                    {/* The capsule: holds the count; melts away as its droplets split out. */}
                                    <button
                                        type="button"
                                        disabled={isLive}
                                        aria-label={`${hiddenCount} earlier phases`}
                                        title={`${hiddenCount} earlier phases`}
                                        onClick={() => {
                                            anchorBeforeToggle();
                                            setTimelineMode(true);
                                            setSelectedPhase(null);
                                        }}
                                        style={{ zIndex: hiddenCount + 2 }}
                                        className={cn(
                                            'relative flex h-6 shrink-0 items-center justify-center overflow-hidden rounded-full border text-[10px] font-semibold tabular-nums',
                                            'transition-all duration-300 ease-out',
                                            'ring-2 ring-background group-hover/ahdr:ring-[var(--activity-hover-bg)]',
                                            expanded ? 'pointer-events-none max-w-0 border-transparent px-0 opacity-0 ring-0' : 'max-w-14 px-2 opacity-100',
                                            overflowHovered && !expanded
                                                ? 'border-muted-foreground/60 bg-background text-foreground'
                                                : 'border-border bg-background text-muted-foreground'
                                        )}
                                    >
                                        +{hiddenCount}
                                    </button>
                                    {/* The droplets: tucked fully beneath their neighbour when merged,
                                        sliding apart on hover — a drop splitting, then re-merging. */}
                                    {(dropletsMounted || expanded ? phases.slice(0, hiddenCount) : []).map((phase, hi) => {
                                        const isOpen = openPhaseIndex === hi;
                                        return (
                                            <button
                                                key={`${segmentKey}-avatar-h-${hi}`}
                                                type="button"
                                                disabled={isLive}
                                                aria-label={`${phase.kind} phase`}
                                                onClick={() => {
                                                    anchorBeforeToggle();
                                                    leaveHold();
                                                    setTimelineMode(false);
                                                    setSelectedPhase(prev => (prev === hi ? null : hi));
                                                }}
                                                style={{
                                                    marginLeft: expanded ? (hi === 0 ? 2 : dropletOverlap) : 0,
                                                    zIndex: isOpen ? 50 : hi + 1,
                                                    transitionDelay: expanded ? `${hi * 18}ms` : `${(hiddenCount - hi) * 12}ms`,
                                                }}
                                                className={cn(
                                                    'relative flex h-6 shrink-0 items-center justify-center overflow-hidden rounded-full',
                                                    // Class-based width: inline px would dodge the app's UI
                                                    // zoom and render ellipses next to the h-6 circles.
                                                    expanded ? 'w-6' : 'w-0',
                                                    'transition-[width,margin,opacity,border-color,transform] duration-300 ease-out',
                                                    expanded
                                                        ? 'border ring-2 ring-background group-hover/ahdr:ring-[var(--activity-hover-bg)]'
                                                        : 'pointer-events-none border-transparent opacity-0 ring-0',
                                                    isOpen
                                                        ? 'border-foreground/35 bg-muted text-foreground'
                                                        : 'border-border bg-background text-muted-foreground',
                                                    !isOpen && hoverPhase === hi && 'border-muted-foreground/60 text-foreground',
                                                    !isLive &&
                                                        (dropletOverlap === -16 ? 'activity-avatar-flip hover:z-50!' : 'hover:z-50') +
                                                            ' hover:border-muted-foreground/60 hover:text-foreground'
                                                )}
                                            >
                                                <PhaseAvatarIcon kind={phase.kind} className="size-3" />
                                            </button>
                                        );
                                    })}
                                </span>
                            );
                        }
                        phases.slice(hiddenCount).forEach((phase, vi) => {
                            const i = hiddenCount + vi;
                            const isOpen = openPhaseIndex === i;
                            const isAlive = isLive && i === lastPhaseIndex && livePhaseActive;
                            // Poker-stack (per the reference): a light overlap with the
                            // NEWEST avatar on top — like dealt cards landing on the pile —
                            // and a ring of page background separating the circles.
                            nodes.push(
                                <button
                                    key={`${segmentKey}-avatar-${i}`}
                                    type="button"
                                    disabled={isLive}
                                    aria-label={`${phase.kind} phase`}
                                    onClick={() => {
                                        leaveHold();
                                        setTimelineMode(false);
                                        setSelectedPhase(prev => (prev === i ? null : i));
                                    }}
                                    style={
                                        stacked
                                            ? { marginLeft: vi === 0 && hiddenCount === 0 ? 0 : -7, zIndex: isOpen || isAlive ? 50 : vi + 1 }
                                            : { marginLeft: vi === 0 ? 0 : 4 }
                                    }
                                    className={cn(
                                        'relative flex size-6 shrink-0 items-center justify-center rounded-full border transition-all duration-150',
                                        stacked && 'ring-2 ring-background group-hover/ahdr:ring-[var(--activity-hover-bg)]',
                                        isOpen ? 'border-foreground/35 bg-muted text-foreground' : 'border-border bg-background text-muted-foreground',
                                        !isOpen && hoverPhase === i && 'border-muted-foreground/60 text-foreground',
                                        !isLive && 'hover:z-50 hover:border-muted-foreground/60 hover:text-foreground',
                                        isAlive && 'activity-avatar-alive'
                                    )}
                                >
                                    <PhaseAvatarIcon kind={phase.kind} className="size-3" />
                                </button>
                            );
                        });
                        return nodes;
                    })()}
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
                            aria-expanded={railOpen}
                            aria-label={railOpen ? i18n.t('activity.collapse') : i18n.t('activity.expand')}
                            className="group flex min-w-0 items-center gap-1.5 text-left"
                            onClick={toggleRail}
                        >
                            {allThinking ? (
                                // A pure-thinking segment is a pause, not tool use.
                                <span>
                                    <span className="font-medium text-foreground">{i18n.t('activity.phase.thought')}</span>
                                    {(() => {
                                        const s = secondsForThinkingPhase(phases[0]);
                                        return s ? <span className="text-muted-foreground"> {i18n.t('activity.phase.thoughtFor', { seconds: s })}</span> : null;
                                    })()}
                                </span>
                            ) : (
                                <span className="truncate font-medium text-foreground">{summaryTitle ?? i18n.t('activity.toolsUsed', { count: units })}</span>
                            )}
                            {/* The disclosure mark sits with the words, not at the far
                                edge of the row: a lone chevron over there reads as its
                                own control. Hidden at rest — the hover tint already
                                says the row is a button — and it stays put while open
                                so the way back is visible. */}
                            <ChevronDownIcon
                                aria-hidden
                                className={cn(
                                    'size-3.5 shrink-0 text-muted-foreground/60 transition-[opacity,transform] duration-150',
                                    railOpen ? 'rotate-180 opacity-100' : 'opacity-0 group-hover/ahdr:opacity-100'
                                )}
                            />
                        </button>
                        {/* The timeline/grouped switch only means something once the
                            rail is open (a closed segment always opens as the timeline).
                            It sits right after the words like the disclosure mark —
                            nothing lives at the row's far edge; the stretch of row past
                            it still toggles, so the hover tint keeps its promise. */}
                        {!allThinking && phases.length > 1 && railOpen && !held && (
                            <button
                                type="button"
                                aria-label={i18n.t('activity.timelineView')}
                                title={i18n.t('activity.timelineView')}
                                onClick={() => {
                                    anchorBeforeToggle();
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
                        <button type="button" tabIndex={-1} aria-hidden className="h-full min-w-0 flex-1 cursor-pointer" onClick={toggleRail} />
                    </>
                )}
            </div>

            {/* Rail — grouped: the selected phase; timeline: every phase in execution
                order, one flat uniform rhythm, no per-phase captions (the steps
                speak for themselves; only thinking text keeps its label). */}
            <CollapseRegion open={railOpen}>
                {held ? (
                    <LiveDeck
                        segmentKey={segmentKey}
                        phases={phases}
                        renderCard={renderPhaseBody}
                        live={isLive}
                        uncapped={phases[lastPhaseIndex].items.some(
                            ({ part }) => isToolish(part) && (forcedOpenToolCallIds?.has((part as ToolUIPart | DynamicToolUIPart).toolCallId) ?? false)
                        )}
                    />
                ) : timelineOpen ? (
                    <div className="ml-3 space-y-2 border-l border-border/70 pl-4 pt-2 pb-1">
                        {phases.map((phase, i) => {
                            // A pure-thinking segment's header already reads "Thought for Ns";
                            // captioning the text again right under it is the same line twice.
                            // Likewise the live phase: the header is its (shimmering) label.
                            if (phase.kind === 'thinking' && !allThinking && !(isLive && i === lastPhaseIndex)) {
                                const label = phaseLabel(phase, false, secondsForThinkingPhase(phase));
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
            </CollapseRegion>

            {orbRow}
        </div>
    );
});
