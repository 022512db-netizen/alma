import { useCallback, useState, useMemo, useEffect, useRef } from 'react';
import { Check, Plus, X } from 'lucide-react';
import { useI18n, useSettings } from '@/hooks';
import { cn } from '@/lib/utils';
import { composeHapticSequence, composeEdcCrossing, fireHaptic, HAPTIC_DEFAULTS } from '@/lib/haptics';
import type { ChatMessage } from '@/types/chat';
import type { TextUIPart } from 'ai';
import { getFileResourceKind, fileBasename } from '@/components/ChatMessageEndResources/fileResourceKind';
import { useArtifactWorkspaceContext } from '@/contexts/useArtifactWorkspaceContext';
import { FILE_TYPE_ICONS, FileIcon } from '@/components/ChatMessageEndResources/fileTypeIcons';

interface ConversationTimelineProps {
    messages: ChatMessage[];
    currentMessageId?: string;
    onMessageClick: (messageId: string) => void;
    /** Multi-select turns → create a Snippet. Receives the anchor (turn-start) message ids. */
    onCreateSnippet?: (anchorIds: string[]) => void;
    /** Multi-select turns → 记录束 (pointer-only bundle, optionally founding a 晶种). */
    onCreateBundle?: (anchorIds: string[]) => void;
    /** Bump to clear the selection from outside (after a successful creation). */
    selectionResetNonce?: number;
    /**
     * The vertical band (px from the pane's top) the rail may occupy: below
     * the artifact bar, above the composer. The track is centered in it and
     * never exceeds MAX_TIMELINE_HEIGHT; a shorter pane (stacked split) hands
     * over a shorter band and the markers tighten to fit. When even 1px
     * spacing cannot fit, the rail vanishes rather than cross the composer.
     */
    zone?: { start: number; end: number };
    className?: string;
    style?: React.CSSProperties;
}

function isTextPart(part: unknown): part is TextUIPart {
    return typeof part === 'object' && part !== null && (part as { type?: string }).type === 'text';
}

// Per-message memo. The `turns` grouping below re-runs on every streaming
// delta flush (~25×/s, `messages` changes identity); without this it rebuilt
// the full text of EVERY message in the thread each time — megabytes of string
// concatenation per second on long threads. Message objects are replaced, never
// mutated, so caching by identity is exact: only the streaming message is redone.
const messageTextCache = new WeakMap<ChatMessage, string>();
const messageFilesCache = new WeakMap<ChatMessage, string[]>();

function getMessageText(message: ChatMessage): string {
    const cached = messageTextCache.get(message);
    if (cached !== undefined) return cached;
    const parts = message.message.parts || [];
    const text = parts
        .filter(isTextPart)
        .map(p => p.text)
        .join(' ')
        .trim();
    messageTextCache.set(message, text);
    return text;
}

/**
 * The card shows at most ~3 clamped lines, but a turn's body is the FULL text
 * of every assistant message in it (hundreds of KB on long agent runs) — cap
 * the input before the regex passes or the first hover pays for all of it
 * synchronously, which read as a visible stutter before the card appeared.
 */
const PREVIEW_INPUT_CAP = 2000;

/** Flatten a chunk of message text into a clean single-flow preview (drops markdown scaffolding). */
function toPreview(text: string): string {
    return (text.length > PREVIEW_INPUT_CAP ? text.slice(0, PREVIEW_INPUT_CAP) : text)
        .replace(/```[\s\S]*?```/g, ' ') // fenced code blocks
        .replace(/`([^`]+)`/g, '$1') // inline code
        .replace(/!?\[([^\]]*)\]\([^)]*\)/g, '$1') // links / images → their label
        .replace(/^#{1,6}\s+/gm, '') // headings
        .replace(/^\s*>\s?/gm, '') // blockquotes
        .replace(/^\s*[-*+]\s+/gm, '') // bullet lists
        .replace(/^\s*\d+\.\s+/gm, '') // numbered lists
        .replace(/[*_~]{1,3}/g, '') // emphasis markers
        .replace(/```+\w*/g, ' ') // fence left open by the input cap
        .replace(/\s+/g, ' ')
        .trim();
}

/** Files this assistant message wrote/edited — mirrors deriveEndResourcesFromMessage, but keeps the raw path for display. */
function getMessageFiles(message: ChatMessage): string[] {
    const cached = messageFilesCache.get(message);
    if (cached) return cached;
    const files = computeMessageFiles(message);
    messageFilesCache.set(message, files);
    return files;
}

function computeMessageFiles(message: ChatMessage): string[] {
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
// Densest the rail ever gets. Past this the track stops squeezing and becomes
// a window over the markers that the wheel scrolls (Hileb: a long thread
// turned the rail into a solid smear that was impossible to aim at).
const DENSE_MARKER_SPACING = 4;
const ZONE_MARGIN = 8; // Breathing room between the track and either edge of its band
const MAX_CHIPS = 6; // File chips shown before collapsing into "+N"
const CLOSE_DELAY = 140; // ms grace period so crossing the gap to the card doesn't close it

export function ConversationTimeline({
    messages,
    currentMessageId,
    onMessageClick,
    onCreateSnippet,
    onCreateBundle,
    selectionResetNonce,
    zone,
    className,
    style,
}: ConversationTimelineProps) {
    const { t } = useI18n();
    const { settings } = useSettings();
    // Focus mode covers the whole chat column with the preview (which brings
    // its own floating composer) — a timeline left floating there lands on top
    // of the main SIDEBAR instead (user screenshot). Hide it for the duration.
    const { isOpen: dockOpen, isFocusMode: dockFocusMode } = useArtifactWorkspaceContext();
    // Rail haptics. Static styles precompose one sequence; the 'edc' style is
    // velocity-adaptive and composes per crossing (see composeEdcCrossing).
    const hapticPrefs = settings?.ui?.haptics;
    const hapticsEnabled = hapticPrefs?.enabled !== false;
    const hapticStyle = hapticPrefs?.style ?? HAPTIC_DEFAULTS.style;
    const hapticStrength = hapticPrefs?.strength ?? HAPTIC_DEFAULTS.strength;
    const hapticSequence = useMemo(() => {
        if (!hapticsEnabled || hapticStyle === 'edc') return null;
        return composeHapticSequence(hapticStyle, hapticStrength);
    }, [hapticsEnabled, hapticStyle, hapticStrength]);
    // Timestamp of the previous marker crossing — the EDC style's speed input.
    const lastCrossAtRef = useRef(0);
    const [hoveredIndex, setHoveredIndex] = useState<number | null>(null);
    // Instant, purely-visual marker emphasis that follows the pointer on every
    // move. The CARD retarget stays dwell-gated (see pendingRetargetRef) so it
    // can't switch under a traveling cursor, but the rail itself must feel
    // live — gating the highlight on the same dwell made scanning feel dead.
    const [pointerIndex, setPointerIndex] = useState<number | null>(null);
    // Ratchet haptics: one trackpad tick per marker the pointer crosses, like
    // turning a detented knob. Keyed off the pointer highlight (instant), not
    // the dwell-gated card. The ref dedupes ticks while moving inside one
    // marker's zone; clearing it on close re-arms the first tick on re-entry.
    const lastHapticIndexRef = useRef<number | null>(null);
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
    const closeTimer = useRef<ReturnType<typeof setTimeout> | null>(null);
    // Measured card height, used to clamp the card's BOTTOM edge to the track
    // bottom. Without the clamp, a card anchored to a low marker dangles below
    // the track — exactly where the selection bar lives — and covers it; the
    // travel path to the bar then ends inside the card, which keeps itself
    // open, and the bar can never be clicked (the chase-the-pill recording).
    const [cardHeight, setCardHeight] = useState(0);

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
            // Quantize to 1/4 px. While a reply streams, its contentLength (and
            // often maxLen) grows on every flush; unquantized widths gave every
            // marker a fresh inline `width` 25×/s, and with `transition-all` each
            // write restarted 45 CSS transitions — ~600 style mutations/s that kept
            // the style engine busy for the whole turn (profiled: ~28% of streaming
            // wall time went to style recalc). Sub-quarter-pixel changes are
            // invisible on a 1.5–2.5 px tall marker.
            return Math.round((MIN_MARKER_WIDTH + ratio * (MAX_MARKER_WIDTH - MIN_MARKER_WIDTH)) * 4) / 4;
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
    const zoneRoom = zone ? zone.end - zone.start : Infinity;
    // The track is the markers plus 8px of its own padding; the cap leaves
    // that and a margin at both ends inside the band.
    const trackCap = Math.max(0, Math.min(MAX_TIMELINE_HEIGHT, zoneRoom - 2 * ZONE_MARGIN - 8));
    // `totalMarkersHeight` is the visible track; `contentHeight` is the full
    // marker column, taller than the track only once the rail scrolls.
    const { totalMarkersHeight, contentHeight, markerSpacing } = useMemo(() => {
        if (turns.length <= 1) {
            return { totalMarkersHeight: 0, contentHeight: 0, markerSpacing: MIN_MARKER_SPACING };
        }
        const naturalHeight = (turns.length - 1) * MIN_MARKER_SPACING;
        if (naturalHeight <= trackCap) {
            return { totalMarkersHeight: naturalHeight, contentHeight: naturalHeight, markerSpacing: MIN_MARKER_SPACING };
        }
        const spacing = trackCap / (turns.length - 1);
        if (spacing >= DENSE_MARKER_SPACING) {
            return { totalMarkersHeight: trackCap, contentHeight: trackCap, markerSpacing: spacing };
        }
        return { totalMarkersHeight: trackCap, contentHeight: (turns.length - 1) * DENSE_MARKER_SPACING, markerSpacing: DENSE_MARKER_SPACING };
    }, [turns.length, trackCap]);
    const maxScroll = Math.max(0, contentHeight - totalMarkersHeight);

    // Scroll position of the marker column (0 when everything fits). Mirrored
    // in a ref so a wheel event can hit-test against the offset it just set.
    const [scrollTop, setScrollTop] = useState(0);
    const scrollTopRef = useRef(0);
    const applyScroll = useCallback(
        (next: number) => {
            const clamped = Math.max(0, Math.min(maxScroll, next));
            scrollTopRef.current = clamped;
            setScrollTop(clamped);
        },
        [maxScroll]
    );

    // Retargeting is dwell-based (v6). The v2–v5 stack of motion heuristics
    // (leftward-intent locks, dead zones, vertical budgets, spill grace) made
    // retargeting unpredictable — half the track felt dead and follows lagged.
    // One rule replaces them all: switching turns requires the pointer to REST
    // on a marker for ~90ms. Scanning naturally dwells, so the card follows
    // with an imperceptible delay; every path toward the card (diagonal
    // reaches, spills along its edge) is transit and never dwells, so the card
    // never switches under a traveling cursor. The first hover is instant.
    const pendingRetargetRef = useRef<{ idx: number; timer: ReturnType<typeof setTimeout> } | null>(null);
    const cancelPendingRetarget = useCallback(() => {
        if (pendingRetargetRef.current) {
            clearTimeout(pendingRetargetRef.current.timer);
            pendingRetargetRef.current = null;
        }
    }, []);

    const open = useCallback(() => {
        if (closeTimer.current) {
            clearTimeout(closeTimer.current);
            closeTimer.current = null;
        }
        setIsHovered(true);
    }, []);

    const close = useCallback(() => {
        cancelPendingRetarget();
        if (closeTimer.current) clearTimeout(closeTimer.current);
        closeTimer.current = setTimeout(() => {
            setIsHovered(false);
            setHoveredIndex(null);
            setPointerIndex(null);
            lastHapticIndexRef.current = null;
        }, CLOSE_DELAY);
    }, [cancelPendingRetarget]);

    // The whole track is one hover surface: map the cursor's Y to the nearest marker.
    // This avoids the overlapping per-marker hit targets that made hovering imprecise.
    const nearestIndexAt = useCallback(
        (clientY: number, top: number) => {
            const rel = clientY - top - 4 + scrollTopRef.current;
            return Math.max(0, Math.min(turns.length - 1, Math.round(rel / markerSpacing)));
        },
        [turns.length, markerSpacing]
    );

    const handleTrackMove = useCallback(
        (e: React.MouseEvent<HTMLDivElement>) => {
            // The track is part of the hover surface: cancel any close scheduled
            // by a card→track hop (mouseleave is DOM-based; nothing else cancels
            // it, and the card would silently close under the pointer).
            open();
            const rect = e.currentTarget.getBoundingClientRect();
            const idx = nearestIndexAt(e.clientY, rect.top);
            // Left strip = departure lane along the card's edge: spills from the
            // card land here; never a deliberate scan position (markers are
            // right-aligned), so it neither retargets nor dwells — and the
            // highlight must not chase the cursor away from the card's turn.
            const inDepartureLane = isHovered && hoveredIndex !== null && e.clientX - rect.left < 14;
            if (!inDepartureLane) {
                setPointerIndex(idx);
                if (lastHapticIndexRef.current !== idx) {
                    lastHapticIndexRef.current = idx;
                    if (hapticsEnabled && hapticStyle === 'edc') {
                        const now = performance.now();
                        const dtMs = lastCrossAtRef.current > 0 ? now - lastCrossAtRef.current : Infinity;
                        lastCrossAtRef.current = now;
                        const seq = composeEdcCrossing(hapticStrength, { dtMs, isEndStop: idx === 0 || idx === turns.length - 1 });
                        if (seq) fireHaptic(seq);
                    } else if (hapticSequence) {
                        fireHaptic(hapticSequence);
                    }
                }
            }
            if (!isHovered || hoveredIndex === null) {
                cancelPendingRetarget();
                setHoveredIndex(idx);
                return;
            }
            if (idx === hoveredIndex || inDepartureLane) {
                cancelPendingRetarget();
                return;
            }
            // Directional retarget. Scanning the rail is vertical (or drifting
            // right); the ONLY gesture that must not switch the card is the
            // reach TOWARD it — which always travels left. So: moving left
            // decisively (≤ -2px this event) arms the rest-dwell (~90ms of
            // stillness switches), anything else retargets INSTANTLY so the
            // card follows the pointer like the highlight does. The former
            // always-dwell version protected the reach but made plain scanning
            // feel laggy — the card only ever caught up when the hand paused.
            cancelPendingRetarget();
            if (e.movementX <= -2) {
                pendingRetargetRef.current = {
                    idx,
                    timer: setTimeout(() => {
                        pendingRetargetRef.current = null;
                        setHoveredIndex(idx);
                    }, 90),
                };
            } else {
                setHoveredIndex(idx);
            }
        },
        [nearestIndexAt, isHovered, hoveredIndex, open, cancelPendingRetarget, hapticSequence, hapticsEnabled, hapticStyle, hapticStrength, turns.length]
    );

    // Keep the scroll in range as turns arrive or the band shrinks, and keep
    // the turn being read in view while the pointer is elsewhere.
    useEffect(() => {
        if (maxScroll === 0) {
            if (scrollTopRef.current !== 0) applyScroll(0);
            return;
        }
        if (isHovered) {
            applyScroll(scrollTopRef.current);
            return;
        }
        const y = currentIndex * markerSpacing;
        const edge = markerSpacing * 3;
        if (y < scrollTopRef.current + edge || y > scrollTopRef.current + totalMarkersHeight - edge) {
            applyScroll(y - totalMarkersHeight / 2);
        }
    }, [maxScroll, isHovered, currentIndex, markerSpacing, totalMarkersHeight, applyScroll]);

    const handleTrackWheel = useCallback(
        (e: React.WheelEvent<HTMLDivElement>) => {
            if (maxScroll === 0) return;
            const step = e.deltaMode === 1 ? e.deltaY * 16 : e.deltaY;
            applyScroll(scrollTopRef.current + step * 0.5);
            // Retarget to whatever marker now sits under the resting pointer.
            const idx = nearestIndexAt(e.clientY, e.currentTarget.getBoundingClientRect().top);
            cancelPendingRetarget();
            setPointerIndex(idx);
            setHoveredIndex(idx);
        },
        [maxScroll, applyScroll, nearestIndexAt, cancelPendingRetarget]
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

    // Measure the card for the bottom-edge clamp below. (The card renders
    // NATIVE emoji on purpose: twemoji.parse here swapped text for <img> tags
    // loading from a remote CDN after every open — the async image loads and
    // the second layout made the freshly-opened card visibly churn.)
    useEffect(() => {
        if (isHovered && cardRef.current) {
            const h = cardRef.current.getBoundingClientRect().height;
            if (h > 0) setCardHeight(h);
        }
    }, [isHovered, activeIndex, activeTurn]);

    // Card text, computed only while the card shows and only when the ACTIVE
    // turn changes. Without the memo every render while hovered re-ran the
    // regex passes — and the instant pointer highlight renders on every marker
    // crossing, so scanning a rail of long turns stuttered visibly.
    const preview = useMemo(() => {
        if (!isHovered || !activeTurn) return { title: '', body: '' };
        const previewBody = toPreview(activeTurn.body);
        const hasTitle = !!activeTurn.title.trim();
        return {
            title: (hasTitle ? toPreview(activeTurn.title) : previewBody) || 'Message',
            body: hasTitle ? previewBody : '',
        };
    }, [isHovered, activeTurn]);

    // Where the wrapper's center goes (the host applies translateY(-50%)):
    // the band's middle. The host's own `top` wins when no band is known.
    const trackHeight = totalMarkersHeight + 8;
    const fitsBand = !zone || trackHeight + 2 * ZONE_MARGIN <= zoneRoom;
    const placement: React.CSSProperties | undefined = zone ? { top: `${Math.round((zone.start + zone.end) / 2)}px` } : undefined;

    if (turns.length === 0 || !activeTurn || (dockOpen && dockFocusMode) || !fitsBand) {
        return null;
    }

    const cardTitle = preview.title;
    const cardBody = preview.body;
    const cardFiles = activeTurn.files;

    // Vertically anchor the card to the active marker, like Codex — but clamp
    // its bottom edge to the track bottom so it can never cover the selection
    // bar that lives just below the track (see cardHeight above). The card is
    // translateY(-50%) centered, so bottom = top + height/2.
    const rawActiveY = Math.max(4, Math.min(trackHeight - 4, activeIndex * markerSpacing + 4 - scrollTop));
    // Before the first measurement (cardHeight 0), clamp with a conservative
    // estimate instead of letting the card dangle and then JUMP up a frame
    // later when the real height lands — that jump read as a laggy open.
    const clampHeight = cardHeight > 0 ? cardHeight : 96;
    const activeY = Math.min(rawActiveY, trackHeight - clampHeight / 2);

    return (
        <div className={cn('relative flex flex-col items-end', className)} style={{ ...style, ...placement }}>
            {/* Track — one continuous hover/click surface; markers are purely visual so the
                nearest marker to the cursor is always selected (no overlapping hit targets).
                The hover surface is the TRACK (and the card inside it), NOT the whole
                column: the selection bar below used to sit inside the hover wrapper
                while being hidden on isHovered — entering its own area unmounted it,
                so it was unclickable by construction (the chase-the-vanishing-pill
                recording). Approaching the bar now leaves the track, the close grace
                fires, and the bar is stable under the pointer. */}
            <div
                className="relative w-8 cursor-pointer"
                style={{ height: `${totalMarkersHeight + 8}px` }}
                onMouseEnter={handleTrackMove}
                onMouseLeave={close}
                onMouseMove={handleTrackMove}
                onWheel={handleTrackWheel}
                onClick={handleTrackClick}
            >
                {/* Markers clip to the track; once it scrolls, the ends fade
                    to say there is more above or below. */}
                <div
                    className="pointer-events-none absolute inset-0 overflow-hidden"
                    style={
                        maxScroll > 0
                            ? {
                                  maskImage: `linear-gradient(to bottom, ${scrollTop > 0 ? 'transparent' : 'black'} 0, black 16px, black calc(100% - 16px), ${scrollTop < maxScroll ? 'transparent' : 'black'} 100%)`,
                              }
                            : undefined
                    }
                >
                    {turns.map((turn, index) => {
                        const isActive = index === activeIndex;
                        // The pointer highlight is instant (no dwell) so scanning the
                        // rail feels live even while the card lags behind on purpose.
                        const isUnderPointer = index === pointerIndex;
                        const isCurrent = index === currentIndex;
                        const y = index * markerSpacing + 4 - scrollTop;
                        if (y < -4 || y > trackHeight + 4) return null;
                        const baseWidth = markerWidths[index] || MIN_MARKER_WIDTH;
                        const width = isActive || isUnderPointer || isCurrent ? baseWidth : baseWidth * 0.55;

                        return (
                            <div
                                key={turn.id}
                                className="pointer-events-none absolute inset-x-0 flex items-center justify-end"
                                style={{ top: `${y}px`, transform: 'translateY(-50%)' }}
                            >
                                <div
                                    className={cn(
                                        'rounded-full transition-all duration-150 ease-out',
                                        selectedIds.has(turn.id)
                                            ? 'h-[2.5px] bg-primary'
                                            : isActive || isUnderPointer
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
                </div>

                {/* Codex-style preview card — a single turn, anchored to the active marker. */}
                {isHovered && (
                    <div
                        onMouseEnter={() => {
                            // Entering the card locks the current turn: kill any
                            // dwell that was still pending from the track, and snap
                            // the pointer highlight back to the card's own marker.
                            cancelPendingRetarget();
                            setPointerIndex(activeIndex);
                            open();
                        }}
                        onMouseLeave={close}
                        className="absolute right-full z-20 pr-2"
                        style={{ top: `${activeY}px`, transform: 'translateY(-50%)' }}
                    >
                        <div
                            ref={cardRef}
                            onClick={() => onMessageClick(activeTurn.id)}
                            className="relative w-80 cursor-pointer overflow-hidden rounded-2xl border border-border/70 bg-popover p-3.5 text-left shadow-xl"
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

            {/* Selection bar: appears once at least one turn is picked. Always
                mounted (never gated on hover — that's what made it unclickable);
                an open card stacks ABOVE it (z-20), honoring the earlier ruling
                that the bar must not cover the card. Absolutely positioned so
                mounting it never changes the column's height — the column is
                translate-y centered, so in-flow mounting shifted the track AND
                the bar itself mid-approach (a moving click target). */}
            {onCreateSnippet && selectedIds.size > 0 && (
                <div className="absolute right-0 top-full mt-2 flex items-center gap-1 whitespace-nowrap rounded-full border border-border/70 bg-popover/95 py-1 pl-2.5 pr-1 shadow-lg backdrop-blur-md">
                    <button
                        type="button"
                        onClick={() => onCreateSnippet(turns.filter(tn => selectedIds.has(tn.id)).map(tn => tn.id))}
                        className="whitespace-nowrap text-xs font-medium text-foreground transition-colors hover:text-primary"
                    >
                        {t('references.timeline.createSnippet', { count: selectedIds.size })}
                    </button>
                    {onCreateBundle && (
                        <>
                            <span className="h-3 w-px bg-border" aria-hidden />
                            <button
                                type="button"
                                onClick={() => onCreateBundle(turns.filter(tn => selectedIds.has(tn.id)).map(tn => tn.id))}
                                className="whitespace-nowrap text-xs font-medium text-foreground transition-colors hover:text-primary"
                            >
                                {t('references.timeline.createBundle')}
                            </button>
                        </>
                    )}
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
