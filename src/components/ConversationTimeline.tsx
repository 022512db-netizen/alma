import { useCallback, useState, useMemo, useEffect, useRef } from 'react';
import { Check, Plus, X } from 'lucide-react';
import { useI18n } from '@/hooks';
import { cn } from '@/lib/utils';
import type { ChatMessage } from '@/types/chat';
import type { TextUIPart } from 'ai';
import twemoji from 'twemoji';
import { getFileResourceKind, fileBasename } from '@/components/ChatMessageEndResources/fileResourceKind';
import { FILE_TYPE_ICONS, FileIcon } from '@/components/ChatMessageEndResources/fileTypeIcons';

const TWEMOJI_OPTIONS = {
    className: 'twemoji',
    folder: 'svg' as const,
    ext: '.svg',
};

interface ConversationTimelineProps {
    messages: ChatMessage[];
    currentMessageId?: string;
    onMessageClick: (messageId: string) => void;
    /** Multi-select turns → create a Snippet. Receives the anchor (turn-start) message ids. */
    onCreateSnippet?: (anchorIds: string[]) => void;
    /** Bump to clear the selection from outside (after a successful creation). */
    selectionResetNonce?: number;
    className?: string;
    style?: React.CSSProperties;
}

function isTextPart(part: unknown): part is TextUIPart {
    return typeof part === 'object' && part !== null && (part as { type?: string }).type === 'text';
}

function getMessageText(message: ChatMessage): string {
    const parts = message.message.parts || [];
    return parts
        .filter(isTextPart)
        .map(p => p.text)
        .join(' ')
        .trim();
}

/** Flatten a chunk of message text into a clean single-flow preview (drops markdown scaffolding). */
function toPreview(text: string): string {
    return text
        .replace(/```[\s\S]*?```/g, ' ') // fenced code blocks
        .replace(/`([^`]+)`/g, '$1') // inline code
        .replace(/!?\[([^\]]*)\]\([^)]*\)/g, '$1') // links / images → their label
        .replace(/^#{1,6}\s+/gm, '') // headings
        .replace(/^\s*>\s?/gm, '') // blockquotes
        .replace(/^\s*[-*+]\s+/gm, '') // bullet lists
        .replace(/^\s*\d+\.\s+/gm, '') // numbered lists
        .replace(/[*_~]{1,3}/g, '') // emphasis markers
        .replace(/\s+/g, ' ')
        .trim();
}

/** Files this assistant message wrote/edited — mirrors deriveEndResourcesFromMessage, but keeps the raw path for display. */
function getMessageFiles(message: ChatMessage): string[] {
    const parts = message.message.parts || [];
    const files: string[] = [];
    for (const part of parts) {
        if (part.type !== 'tool-Write' && part.type !== 'tool-Edit') continue;
        const tp = part as { state?: string; input?: { file_path?: unknown }; output?: { file_path?: unknown } };
        // Both 'done' (built-in tools) and 'output-available' (ACP providers) signal completion.
        if (tp.state !== 'done' && tp.state !== 'output-available') continue;
        const outputPath = typeof tp.output?.file_path === 'string' ? tp.output.file_path : null;
        const inputPath = typeof tp.input?.file_path === 'string' ? tp.input.file_path : null;
        const p = outputPath ?? inputPath;
        if (p) files.push(p);
    }
    return files;
}

/** One conversation turn: a user prompt plus the assistant work it triggered. */
interface Turn {
    id: string; // anchor message to scroll to (turn start)
    title: string; // the user prompt
    body: string; // the assistant's response
    files: string[]; // files the turn wrote/edited
    contentLength: number; // drives marker width
    messageIds: Set<string>; // every message that belongs to this turn
}

const MIN_MARKER_WIDTH = 10;
const MAX_MARKER_WIDTH = 22;
const MAX_TIMELINE_HEIGHT = 320; // Maximum track height in pixels
const MIN_MARKER_SPACING = 7; // Minimum vertical spacing between markers
const MAX_CHIPS = 6; // File chips shown before collapsing into "+N"
const CLOSE_DELAY = 140; // ms grace period so crossing the gap to the card doesn't close it

export function ConversationTimeline({
    messages,
    currentMessageId,
    onMessageClick,
    onCreateSnippet,
    selectionResetNonce,
    className,
    style,
}: ConversationTimelineProps) {
    const { t } = useI18n();
    const [hoveredIndex, setHoveredIndex] = useState<number | null>(null);
    const [isHovered, setIsHovered] = useState(false);
    // Turn selection (hover-card checkbox → non-contiguous multi-select →
    // floating "create snippet" bar). Click on the track still ONLY locates.
    const [selectedIds, setSelectedIds] = useState<Set<string>>(new Set());
    useEffect(() => {
        setSelectedIds(new Set());
    }, [selectionResetNonce]);
    const toggleSelected = useCallback((id: string) => {
        setSelectedIds(prev => {
            const next = new Set(prev);
            if (next.has(id)) next.delete(id);
            else next.add(id);
            return next;
        });
    }, []);

    const cardRef = useRef<HTMLDivElement>(null);
    // See handleTrackMove: retargeting is paused briefly during leftward travel.
    const retargetLockUntilRef = useRef(0);
    const lockVerticalBudgetRef = useRef(0);
    const closeTimer = useRef<ReturnType<typeof setTimeout> | null>(null);

    // Group the flat message list into prompt → response turns (Codex-style entries).
    const turns = useMemo<Turn[]>(() => {
        const result: Turn[] = [];
        let current: Turn | null = null;

        for (const m of messages) {
            const role = m.message.role;
            if (role !== 'user' && role !== 'assistant') continue;

            const text = getMessageText(m);

            if (role === 'user') {
                current = {
                    id: m.id,
                    title: text,
                    body: '',
                    files: [],
                    contentLength: text.length,
                    messageIds: new Set([m.id]),
                };
                result.push(current);
                continue;
            }

            // assistant
            const files = getMessageFiles(m);
            if (!current) {
                // A response with no preceding user prompt (rare) becomes its own turn.
                current = { id: m.id, title: '', body: text, files, contentLength: text.length, messageIds: new Set([m.id]) };
                result.push(current);
                continue;
            }
            current.body = current.body ? `${current.body} ${text}`.trim() : text;
            current.files.push(...files);
            current.contentLength += text.length;
            current.messageIds.add(m.id);
        }

        for (const t of result) {
            if (t.files.length > 1) t.files = Array.from(new Set(t.files));
        }
        return result;
    }, [messages]);

    // Marker widths scale with each turn's total content length.
    const markerWidths = useMemo(() => {
        if (turns.length === 0) return [];
        const lengths = turns.map(t => t.contentLength);
        const maxLen = Math.max(...lengths, 1);
        const minLen = Math.min(...lengths);
        return lengths.map(len => {
            if (maxLen === minLen) return (MIN_MARKER_WIDTH + MAX_MARKER_WIDTH) / 2;
            const ratio = (len - minLen) / (maxLen - minLen);
            return MIN_MARKER_WIDTH + ratio * (MAX_MARKER_WIDTH - MIN_MARKER_WIDTH);
        });
    }, [turns]);

    const currentIndex = useMemo(() => {
        if (!currentMessageId) return 0;
        const idx = turns.findIndex(t => t.messageIds.has(currentMessageId));
        return idx >= 0 ? idx : 0;
    }, [currentMessageId, turns]);

    // The card follows whichever marker is hovered, falling back to the current turn.
    const activeIndex = hoveredIndex ?? currentIndex;
    const activeTurn = turns[activeIndex];

    // Distribute markers within the max track height, tightening spacing only when needed.
    const { totalMarkersHeight, markerSpacing } = useMemo(() => {
        if (turns.length <= 1) {
            return { totalMarkersHeight: 0, markerSpacing: MIN_MARKER_SPACING };
        }
        const naturalHeight = (turns.length - 1) * MIN_MARKER_SPACING;
        if (naturalHeight <= MAX_TIMELINE_HEIGHT) {
            return { totalMarkersHeight: naturalHeight, markerSpacing: MIN_MARKER_SPACING };
        }
        const spacing = MAX_TIMELINE_HEIGHT / (turns.length - 1);
        return { totalMarkersHeight: MAX_TIMELINE_HEIGHT, markerSpacing: Math.max(spacing, 1) };
    }, [turns.length]);

    const open = useCallback(() => {
        if (closeTimer.current) {
            clearTimeout(closeTimer.current);
            closeTimer.current = null;
        }
        setIsHovered(true);
    }, []);

    const close = useCallback(() => {
        if (closeTimer.current) clearTimeout(closeTimer.current);
        closeTimer.current = setTimeout(() => {
            setIsHovered(false);
            setHoveredIndex(null);
        }, CLOSE_DELAY);
    }, []);

    // The whole track is one hover surface: map the cursor's Y to the nearest marker.
    // This avoids the overlapping per-marker hit targets that made hovering imprecise.
    const nearestIndexAt = useCallback(
        (clientY: number, top: number) => {
            const rel = clientY - top - 4;
            return Math.max(0, Math.min(turns.length - 1, Math.round(rel / markerSpacing)));
        },
        [turns.length, markerSpacing]
    );

    const handleTrackMove = useCallback(
        (e: React.MouseEvent<HTMLDivElement>) => {
            // Travel-intent lock: while the card is open and the pointer is
            // heading LEFT (toward the card / its select button), vertical
            // drift on the narrow track must not retarget the hovered turn —
            // otherwise the card switches to another turn mid-reach (reported
            // by Been, twice: the first guard required movementX ≤ -2 per
            // event, but a SLOW deliberate reach — exactly how people aim at a
            // button — emits movementX of -1/0 and slipped through).
            //
            // v2, menu-style: any dominantly-leftward step (|mx| ≥ |my|, mx<0)
            // grants a short retarget lock, renewed while the leftward travel
            // continues. Pure vertical scanning (my dominant) never locks and
            // stays instant; a stray sideways jitter costs one ~300ms pause at
            // most.
            // Moving on the track is part of the hover surface: cancel any close
            // scheduled by a card→track transition (the wrapper's mouseleave fires
            // on that hop because leave is DOM-based, and nothing else cancelled
            // it — so brushing back onto the track silently closed the card).
            open();
            const rect = e.currentTarget.getBoundingClientRect();
            const top = rect.top;
            const idx = nearestIndexAt(e.clientY, top);
            if (isHovered && hoveredIndex !== null && idx !== hoveredIndex) {
                // Departure lane (v5): the card's right edge touches the track's
                // left edge, and the select button sits at the card's top-right —
                // so travelling up the card's right side spills back onto the
                // track with a 1-2px rightward drift. Those spill events move
                // up-and-slightly-RIGHT, which no leftward-intent lock can catch
                // (reported: "鼠标已经在 card 上,往上去加号还是换卡"). While the
                // card is open, the track's left strip never retargets: spills
                // land there; deliberate scanning happens over the right-aligned
                // markers.
                if (e.clientX - rect.left < 14) return;
                const mx = e.nativeEvent.movementX;
                const my = e.nativeEvent.movementY;
                // Travel-intent lock v4. The select button sits at the card's
                // TOP-RIGHT while the card is centred on the marker — reaching
                // it means moving up-and-left at a steep angle, so the vertical
                // component dominates and both the v2 dominance test and the v3
                // dead zone let the first in-track steps retarget one marker up
                // ("the card moves up a slot whenever I go for the +").
                //
                // v4: ANY step with a leftward component renews the lock and
                // refills a vertical budget; while locked, vertical movement
                // consumes the budget. A diagonal reach keeps refilling (every
                // step trends left) and stays locked all the way off the track;
                // a genuine scan with a stray -1px sideways jitter burns the
                // 16px budget within one or two 7px marker steps and resumes
                // retargeting almost immediately.
                if (mx < 0) {
                    retargetLockUntilRef.current = performance.now() + 350;
                    lockVerticalBudgetRef.current = 16;
                }
                if (performance.now() < retargetLockUntilRef.current) {
                    lockVerticalBudgetRef.current -= Math.abs(my);
                    if (lockVerticalBudgetRef.current > 0) return;
                }
                // Dead zone (v3) for pure-vertical wobble with no leftward
                // component at all: switching turns requires travelling
                // decisively past the current marker.
                const currentY = hoveredIndex * markerSpacing + 4;
                if (Math.abs(e.clientY - top - 4 - currentY) < markerSpacing * 1.25 + 4) return;
            }
            setHoveredIndex(idx);
        },
        [nearestIndexAt, isHovered, hoveredIndex, markerSpacing, open]
    );

    const handleTrackClick = useCallback(
        (e: React.MouseEvent<HTMLDivElement>) => {
            const idx = nearestIndexAt(e.clientY, e.currentTarget.getBoundingClientRect().top);
            const turn = turns[idx];
            if (turn) onMessageClick(turn.id);
        },
        [nearestIndexAt, turns, onMessageClick]
    );

    // Clean up any pending close timer on unmount
    useEffect(
        () => () => {
            if (closeTimer.current) clearTimeout(closeTimer.current);
        },
        []
    );

    // Render twemoji inside the card whenever it opens or its content changes.
    useEffect(() => {
        if (isHovered && cardRef.current) {
            twemoji.parse(cardRef.current, TWEMOJI_OPTIONS);
        }
    }, [isHovered, activeIndex, activeTurn]);

    if (turns.length === 0 || !activeTurn) {
        return null;
    }

    // The preview card only renders on hover (see `isHovered &&` below), but
    // `activeTurn` follows the scroll position (activeIndex = hoveredIndex ??
    // currentIndex) — so running these regex-heavy previews on every scroll tick
    // was wasted work (it was the top scroll cost once Chat stopped re-rendering).
    // Only compute them when the card is actually shown.
    const previewBody = isHovered ? toPreview(activeTurn.body) : '';
    const rawTitle = activeTurn.title.trim() || previewBody;
    const cardTitle = isHovered ? toPreview(rawTitle) || 'Message' : '';
    const cardBody = activeTurn.title.trim() ? previewBody : '';
    const cardFiles = activeTurn.files;

    // Vertically anchor the card to the active marker, like Codex.
    const activeY = activeIndex * markerSpacing + 4;

    return (
        <div className={cn('flex flex-col items-end', className)} style={style} onMouseEnter={open} onMouseLeave={close}>
            {/* Track — one continuous hover/click surface; markers are purely visual so the
                nearest marker to the cursor is always selected (no overlapping hit targets). */}
            <div
                className="relative w-8 cursor-pointer"
                style={{ height: `${totalMarkersHeight + 8}px` }}
                onMouseMove={handleTrackMove}
                onClick={handleTrackClick}
            >
                {turns.map((turn, index) => {
                    const isActive = index === activeIndex;
                    const isCurrent = index === currentIndex;
                    const y = index * markerSpacing + 4;
                    const baseWidth = markerWidths[index] || MIN_MARKER_WIDTH;
                    const width = isActive || isCurrent ? baseWidth : baseWidth * 0.55;

                    return (
                        <div
                            key={turn.id}
                            className="pointer-events-none absolute inset-x-0 flex items-center justify-end"
                            style={{ top: `${y}px`, transform: 'translateY(-50%)' }}
                        >
                            <div
                                className={cn(
                                    'rounded-full transition-all duration-200 ease-out',
                                    selectedIds.has(turn.id)
                                        ? 'h-[2.5px] bg-primary'
                                        : isActive
                                          ? 'h-[2px] bg-foreground'
                                          : isCurrent
                                            ? 'h-[2px] bg-foreground/70'
                                            : 'h-[1.5px] bg-muted-foreground/30'
                                )}
                                style={{ width: `${width}px` }}
                            />
                        </div>
                    );
                })}

                {/* Codex-style preview card — a single turn, anchored to the active marker. */}
                {isHovered && (
                    <div
                        onMouseEnter={open}
                        onMouseLeave={() => {
                            // Spill grace: leaving the card most often means the
                            // pointer brushed back onto the track en route to the
                            // select button — hold the current turn briefly (and
                            // for a vertical budget) so the card doesn't switch
                            // under the returning cursor. A real departure to
                            // scanning burns this in a step or two.
                            retargetLockUntilRef.current = performance.now() + 600;
                            lockVerticalBudgetRef.current = 40;
                            close();
                        }}
                        className="absolute right-full pr-2"
                        style={{ top: `${activeY}px`, transform: 'translateY(-50%)' }}
                    >
                        <div
                            ref={cardRef}
                            onClick={() => onMessageClick(activeTurn.id)}
                            className="w-80 cursor-pointer overflow-hidden rounded-2xl border border-border/70 bg-popover/95 p-3.5 text-left shadow-xl backdrop-blur-md"
                        >
                            {onCreateSnippet && (
                                <button
                                    type="button"
                                    aria-label={selectedIds.has(activeTurn.id) ? t('references.timeline.deselect') : t('references.timeline.select')}
                                    onClick={e => {
                                        // The card's own click locates; the select button must not.
                                        e.stopPropagation();
                                        toggleSelected(activeTurn.id);
                                    }}
                                    className={cn(
                                        'absolute right-2 top-2 z-10 flex size-6 items-center justify-center rounded-full border transition-colors',
                                        selectedIds.has(activeTurn.id)
                                            ? 'border-primary bg-primary text-primary-foreground'
                                            : 'border-border bg-background/80 text-muted-foreground hover:border-primary hover:text-primary'
                                    )}
                                >
                                    {selectedIds.has(activeTurn.id) ? <Check size={13} strokeWidth={2.5} /> : <Plus size={13} strokeWidth={2.2} />}
                                </button>
                            )}
                            <div className={cn('line-clamp-2 text-[13px] font-semibold leading-snug text-foreground', onCreateSnippet && 'pr-6')}>
                                {cardTitle}
                            </div>
                            {cardBody && <div className="mt-1.5 line-clamp-3 text-xs leading-relaxed text-muted-foreground">{cardBody}</div>}
                            {cardFiles.length > 0 && (
                                <div className="mt-2.5 flex flex-wrap items-center gap-1.5">
                                    {cardFiles.slice(0, MAX_CHIPS).map(path => {
                                        const Icon = FILE_TYPE_ICONS[getFileResourceKind(path)] ?? FileIcon;
                                        return (
                                            <span
                                                key={path}
                                                className="inline-flex max-w-[9rem] items-center gap-1 rounded-md border border-border/60 bg-foreground/[0.04] px-1.5 py-0.5 text-[11px] font-medium leading-none text-muted-foreground"
                                            >
                                                <Icon className="size-3.5 shrink-0" />
                                                <span className="truncate">{fileBasename(path)}</span>
                                            </span>
                                        );
                                    })}
                                    {cardFiles.length > MAX_CHIPS && (
                                        <span className="text-[11px] font-medium leading-none text-muted-foreground/70">+{cardFiles.length - MAX_CHIPS}</span>
                                    )}
                                </div>
                            )}
                        </div>
                    </div>
                )}
            </div>

            {/* Selection bar: appears once at least one turn is picked. */}
            {onCreateSnippet && selectedIds.size > 0 && !isHovered && (
                <div className="mt-2 flex items-center gap-1 rounded-full border border-border/70 bg-popover/95 py-1 pl-2.5 pr-1 shadow-lg backdrop-blur-md">
                    <button
                        type="button"
                        onClick={() => onCreateSnippet(turns.filter(tn => selectedIds.has(tn.id)).map(tn => tn.id))}
                        className="whitespace-nowrap text-xs font-medium text-foreground transition-colors hover:text-primary"
                    >
                        {t('references.timeline.createSnippet', { count: selectedIds.size })}
                    </button>
                    <button
                        type="button"
                        aria-label={t('references.timeline.clear')}
                        onClick={() => setSelectedIds(new Set())}
                        className="flex size-5 items-center justify-center rounded-full text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
                    >
                        <X size={12} />
                    </button>
                </div>
            )}
        </div>
    );
}
