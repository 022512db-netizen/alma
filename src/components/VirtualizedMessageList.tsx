import {
    memo,
    forwardRef,
    useRef,
    useImperativeHandle,
    useCallback,
    useEffect,
    useState,
    ReactNode,
    useLayoutEffect,
    useMemo,
    type PointerEvent as ReactPointerEvent,
    type WheelEvent as ReactWheelEvent,
} from 'react';
import { VList, type VListHandle } from 'virtua';
import { cn } from '@/lib/utils';
import { FileUIPart } from 'ai';
import { ChatMessageCard } from './ChatMessageCard';
import type { ChatMessage, RetrievedMemory, SkillExtractionStage, ExtractedSkillInfo } from '@/types/chat';
import type { SubagentMessage } from '@/types/streaming';
import type { ExtendedToolSelectionMode } from '@/constants/tools';
import type { ReasoningEffort } from '@/components/ReasoningEffortAction';
import { logScrollEvent, updateScrollMetrics } from '@/lib/scrollDebugLog';
import { useStreamPhase } from '@/lib/streamDebugStore';

export interface VirtualizedMessageListProps {
    messages: ChatMessage[];
    threadId: string;
    threadModel?: string;
    enableArtifacts?: boolean;
    isLoading: boolean;
    selectedModel?: string;
    selectedTools?: ExtendedToolSelectionMode;
    selectedMCPServers?: string[];
    reasoningEffort?: ReasoningEffort;
    toolAnalysisSelectedTools: string[];
    skillAnalysisSelectedSkills: string[];
    retrievedMemories: RetrievedMemory[];
    skillExtractionByMessageId?: Map<string, { stage: SkillExtractionStage; message: string; extractedSkill?: ExtractedSkillInfo }>;
    onViewExtractedSkill?: (skillId: string) => void;
    subagentMessages?: Map<string, SubagentMessage>;
    deletingMessageIds?: Set<string>;
    onEditRequest?: (payload: { text: string; messageId: string; fileParts: FileUIPart[] }) => void;
    onBranchRequest?: (messageId: string) => Promise<void> | void;
    onRetryStart?: (messageId: string) => void;
    onRollbackRequest?: (messageId: string, mode: 'files-only' | 'files-and-messages') => Promise<void> | void;
    onScroll?: (isNearBottom: boolean, scrollTop: number) => void;
    onVisibleMessageChange?: (messageId: string) => void;
    /** Footer content to render after the message list (e.g., standalone permission requests) */
    footerContent?: ReactNode;
    className?: string;
    /** Unique key to trigger initial scroll (e.g., threadId) */
    scrollKey?: string;
    /** Callback when initial scroll is complete */
    onInitialScrollComplete?: () => void;
}

export interface VirtualizedMessageListHandle {
    scrollToBottom: (immediate?: boolean) => void;
    scrollToMessage: (messageId: string) => void;
    scrollToOffset: (offset: number) => void;
    /** Get whether the list is currently scrolled near the bottom */
    isAtBottom: () => boolean;
}

// Hysteresis thresholds for "at bottom" detection.
// Virtual rendering causes scrollSize to fluctuate as items are mounted/unmounted
// with different estimated vs actual heights. A single threshold causes isAtBottom
// to oscillate rapidly, triggering auto-scroll jitter. Using separate enter/leave
// thresholds creates a dead zone that absorbs these fluctuations.
const AT_BOTTOM_ENTER_THRESHOLD = 100; // Distance to enter "at bottom" state
const AT_BOTTOM_LEAVE_THRESHOLD = 200; // Distance to leave "at bottom" state
const AUTO_FOLLOW_SCROLL_GUARD_MS = 250;
const USER_SCROLL_INPUT_GUARD_MS = 500;
const USER_SCROLL_PAUSE_MS = 1200;
const INITIAL_BOTTOM_SETTLE_TIMEOUT_MS = 2500;
const INITIAL_LAYOUT_FOLLOW_AFTER_REVEAL_MS = 1200;
const INITIAL_BOTTOM_DISTANCE_TOLERANCE_PX = 4;
const INITIAL_BOTTOM_STABLE_FRAMES = 5;
const INITIAL_BOTTOM_MIN_MEASURE_MS = 500;
const INITIAL_BOTTOM_QUIET_MS = 120;
const INITIAL_KEEP_MOUNTED_TAIL_COUNT = 24;
const LONG_THREAD_MESSAGE_COUNT = 120;
const LONG_THREAD_BUFFER_SIZE_PX = 480;
const DEFAULT_BUFFER_SIZE_PX = 720;
const VISIBLE_MESSAGE_NOTIFY_INTERVAL_MS = 96;

// Spring-damper physics for follow-bottom auto-scroll, copied from
// `use-stick-to-bottom` (StackBlitz, MIT) — verified by reverse-engineering
// Haye.app's bundle. Per RAF tick:
//
//   velocity     = (damping * velocity + stiffness * distance) / mass
//   scrollTop   += velocity * dt
//
// vs. the naive `step = distance * 0.22` (ease-out only): the spring carries
// momentum across frames so it eases IN as well as OUT. Multiple successive
// content jumps blend into one continuous glide instead of restarting every
// time. Defaults match the library's "smooth" preset.
const STREAM_FOLLOW_DAMPING = 0.7;
const STREAM_FOLLOW_STIFFNESS = 0.05;
const STREAM_FOLLOW_MASS = 1.25;

/**
 * AutoScroll component — handles auto-scrolling logic during AI generation.
 * Rendered as a VList child near the bottom of the list, so VList's virtualization
 * controls when it mounts/unmounts. It only mounts when the bottom region is
 * within the buffer zone, matching LobeHub's pattern of placing AutoScroll
 * inside the last VList item.
 *
 * This component has no visual output — it only contains the auto-scroll logic.
 *
 * Key difference from LobeHub: shouldAutoScroll is used as a guard (via ref),
 * NOT as an effect dependency. In LobeHub this works as a dep because Zustand's
 * synchronous store updates batch differently than React useState. With useState,
 * isScrolling oscillates (true→false) across render cycles after each scrollTo,
 * which makes shouldAutoScroll oscillate (false→true), re-triggering the effect
 * in an infinite loop. Using a ref breaks this cycle: the effect only fires on
 * actual content changes, and checks the latest scroll state at execution time.
 */
const AutoScroll = memo(
    ({
        atBottom,
        isAtBottomRef,
        isScrolling,
        isGenerating,
        scrollToBottom,
        messagesLength,
        lastMessageContentLength,
    }: {
        atBottom: boolean;
        /** Ref mirror of atBottom. Read at effect execution time to dodge the race between
         *  useSyncExternalStore-triggered renders and batched setIsAtBottom commits. */
        isAtBottomRef: React.MutableRefObject<boolean>;
        isScrolling: boolean;
        isGenerating: boolean;
        scrollToBottom: () => void;
        messagesLength: number;
        lastMessageContentLength: number;
    }) => {
        // Fire on content changes. We re-check isAtBottomRef.current at effect-time rather
        // than a shouldAutoScrollRef computed during render: input-intent handlers (wheel,
        // touch, key) flip the ref synchronously, so render-time snapshots can lag one
        // frame behind truth. Reading the ref here always sees the current value.
        useEffect(() => {
            if (isAtBottomRef.current && isGenerating && !isScrolling) {
                logScrollEvent(`Content changed (msgs=${messagesLength}, contentLen=${lastMessageContentLength})`, 'auto-content');
                scrollToBottom();
            }
        }, [scrollToBottom, messagesLength, lastMessageContentLength, isGenerating, isScrolling, isAtBottomRef]);

        // When user scrolls back to bottom during generation, resume immediately
        // without waiting for the next content change. Only react to atBottom
        // becoming true — do NOT include isScrolling (that causes the oscillation).
        const prevAtBottomRef = useRef(atBottom);
        useEffect(() => {
            const wasAtBottom = prevAtBottomRef.current;
            prevAtBottomRef.current = atBottom;

            if (atBottom && !wasAtBottom && isGenerating) {
                logScrollEvent('User scrolled back to bottom during generation — resuming auto-scroll', 'auto-resume');
                scrollToBottom();
            }
        }, [atBottom, isGenerating, scrollToBottom]);

        // No visual output — this component only handles auto-scroll logic
        return null;
    }
);
AutoScroll.displayName = 'AutoScroll';

export const VirtualizedMessageList = memo(
    forwardRef<VirtualizedMessageListHandle, VirtualizedMessageListProps>(
        (
            {
                messages,
                threadId,
                threadModel,
                enableArtifacts,
                isLoading,
                selectedModel,
                selectedTools,
                selectedMCPServers,
                reasoningEffort,
                toolAnalysisSelectedTools,
                skillAnalysisSelectedSkills,
                retrievedMemories,
                skillExtractionByMessageId,
                onViewExtractedSkill,
                subagentMessages,
                deletingMessageIds,
                onEditRequest,
                onBranchRequest,
                onRetryStart,
                onRollbackRequest,
                onScroll,
                onVisibleMessageChange,
                footerContent,
                className,
                scrollKey,
                onInitialScrollComplete,
            },
            ref
        ) => {
            const virtuaRef = useRef<VListHandle>(null);
            const outerRef = useRef<HTMLDivElement>(null);
            // Scroll anchor preserved across width reflows (e.g. the Artifact Sidebar opening/closing):
            // the top-visible item index + how far we've scrolled into it. Frozen while resizing.
            const scrollAnchorRef = useRef<{ index: number; delta: number; atBottom: boolean } | null>(null);
            const isResizingRef = useRef(false);
            const [isAtBottom, setIsAtBottom] = useState(true);
            const [initialKeepMounted, setInitialKeepMounted] = useState(false);
            const messageIndexMap = useRef<Map<string, number>>(new Map());
            const messageIdsRef = useRef<string[]>([]);
            const isAtBottomRef = useRef(true);
            const lastScrollKeyRef = useRef<string | undefined>(undefined);
            const hasInitialScrolledRef = useRef(false);
            const [isScrolling, setIsScrolling] = useState(false);
            const scrollEndTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
            // Drives the overlay scrollbar's reveal. Separate from isScrolling:
            // that one clears 150ms after the last scroll event (AutoScroll semantics),
            // while the scrollbar should linger a moment like the native macOS overlay.
            const [scrollbarVisible, setScrollbarVisible] = useState(false);
            const scrollbarHideTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
            const scrollbarTrackRef = useRef<HTMLDivElement | null>(null);
            const scrollbarThumbRef = useRef<HTMLDivElement | null>(null);
            // Cached track height. Reading track.clientHeight forces a synchronous
            // layout reflow, and updateScrollbarGeometry runs on every scroll event
            // AND after every render — reading it each time was the single hottest
            // function during scroll (layout thrash). The track only changes height
            // on container resize, so we cache it and re-read lazily after the
            // ResizeObserver invalidates it (0 = needs re-read).
            const scrollbarTrackHeightRef = useRef(0);
            const scrollbarDragRef = useRef<{ grabOffsetY: number; scrollPerPx: number; trackTop: number } | null>(null);
            const visibleMessageNotifyTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
            const lastVisibleMessageIdRef = useRef<string | null>(null);
            const pendingVisibleMessageIdRef = useRef<string | null>(null);
            const lastVisibleMessageNotifyAtRef = useRef(0);
            const isPointerDownRef = useRef(false);
            const isWheelScrollingRef = useRef(false);
            const wheelScrollTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
            // Touch-drag tracking: initial clientY on touchstart; disengage on touchmove
            // only when finger has moved down (= content scrolls up) past a threshold,
            // so plain taps on buttons/links don't kill follow-bottom.
            const touchStartYRef = useRef<number | null>(null);
            // Track prev offset + scrollSize to detect user up-scroll reliably:
            // a decrease in offset while scrollSize didn't shrink = user intent to scroll up.
            const prevOffsetRef = useRef(0);
            const prevScrollSizeRef = useRef(0);
            const initialScrollRafRef = useRef<number | null>(null);
            const initialScrollRunRef = useRef(0);
            const initialScrollSettleUntilRef = useRef(0);
            const initialLayoutFollowUntilRef = useRef(0);
            const autoFollowScrollUntilRef = useRef(0);
            const recentUserScrollInputUntilRef = useRef(0);
            const userAutoFollowPauseUntilRef = useRef(0);
            const streamPhase = useStreamPhase();
            const isFollowingGeneratedContent = isLoading || streamPhase === 'flushing';
            const getBottomTargetIndex = useCallback(() => Math.max(0, messages.length - 1), [messages.length]);

            // Capture the current scroll anchor — the top-visible item + how far we've scrolled into
            // it (+ whether we're at the bottom). Used to preserve the EXACT position across width
            // reflows, not just "snap to bottom".
            const captureAnchor = useCallback((): { index: number; delta: number; atBottom: boolean } | null => {
                const v = virtuaRef.current;
                if (!v || messages.length === 0) return null;
                const offset = v.scrollOffset;
                // binary search for the last item whose top offset is <= scrollOffset
                let lo = 0;
                let hi = messages.length - 1;
                let idx = 0;
                while (lo <= hi) {
                    const mid = (lo + hi) >> 1;
                    if (v.getItemOffset(mid) <= offset) {
                        idx = mid;
                        lo = mid + 1;
                    } else {
                        hi = mid - 1;
                    }
                }
                return { index: idx, delta: offset - v.getItemOffset(idx), atBottom: isAtBottomRef.current };
            }, [messages.length]);

            const restoreAnchor = useCallback(
                (anchor: { index: number; delta: number; atBottom: boolean } | null) => {
                    const v = virtuaRef.current;
                    if (!v || !anchor) return;
                    if (anchor.atBottom) {
                        v.scrollToIndex(getBottomTargetIndex(), { align: 'end' });
                        return;
                    }
                    v.scrollToIndex(anchor.index, { align: 'start' });
                    if (anchor.delta) v.scrollBy(anchor.delta);
                },
                [getBottomTargetIndex]
            );

            // Preserve the exact scroll position across WIDTH reflows (Artifact Sidebar open/close).
            // The streaming RAF follow-loop only runs while generating/settling, so an at-rest width
            // change would otherwise drop the scroll. While resizing we FREEZE the last anchor
            // (scrollAnchorRef stops updating in handleScroll) and re-apply it through the transition.
            useEffect(() => {
                const el = outerRef.current;
                if (!el || typeof ResizeObserver === 'undefined') return;
                let lastWidth = el.clientWidth;
                let endTimer: number | null = null;
                const ro = new ResizeObserver(() => {
                    // Any resize (width or height) may change the scrollbar track
                    // height — invalidate the cache so it's re-read once, lazily.
                    scrollbarTrackHeightRef.current = 0;
                    const w = el.clientWidth;
                    if (w === lastWidth) return;
                    lastWidth = w;
                    isResizingRef.current = true; // freeze the anchor from here
                    const anchor = scrollAnchorRef.current;
                    requestAnimationFrame(() => requestAnimationFrame(() => restoreAnchor(anchor)));
                    if (endTimer) clearTimeout(endTimer);
                    endTimer = window.setTimeout(() => {
                        restoreAnchor(scrollAnchorRef.current);
                        isResizingRef.current = false;
                        endTimer = null;
                    }, 180);
                });
                ro.observe(el);
                return () => {
                    ro.disconnect();
                    if (endTimer) clearTimeout(endTimer);
                };
            }, [restoreAnchor]);
            const initialKeepMountedIndexes = useMemo(() => {
                if (!initialKeepMounted || messages.length === 0) return undefined;
                const bottomIndex = getBottomTargetIndex();
                const startIndex = Math.max(0, bottomIndex - INITIAL_KEEP_MOUNTED_TAIL_COUNT + 1);
                // Keep only the bottom window mounted for initial bottom restore.
                // Mounting the full history blocks long threads before first paint.
                return Array.from({ length: bottomIndex - startIndex + 1 }, (_, offset) => startIndex + offset);
            }, [getBottomTargetIndex, initialKeepMounted, messages.length]);

            const listBufferSize = useMemo(() => {
                const viewportHeight = typeof window !== 'undefined' ? window.innerHeight || DEFAULT_BUFFER_SIZE_PX : DEFAULT_BUFFER_SIZE_PX;
                if (messages.length >= LONG_THREAD_MESSAGE_COUNT) {
                    return Math.min(LONG_THREAD_BUFFER_SIZE_PX, Math.max(360, Math.round(viewportHeight * 0.45)));
                }
                return Math.min(DEFAULT_BUFFER_SIZE_PX, Math.max(480, Math.round(viewportHeight * 0.65)));
            }, [messages.length]);

            // Keep ref in sync with state
            useEffect(() => {
                isAtBottomRef.current = isAtBottom;
            }, [isAtBottom]);

            const clearInitialScrollWork = useCallback(() => {
                if (initialScrollRafRef.current !== null) {
                    cancelAnimationFrame(initialScrollRafRef.current);
                    initialScrollRafRef.current = null;
                }
            }, []);

            // Handle initial scroll to bottom when thread loads
            // Note: We check scrollKey change inside the effect to ensure proper timing
            useLayoutEffect(() => {
                clearInitialScrollWork();
                const runId = ++initialScrollRunRef.current;

                // Reset hasInitialScrolledRef when scrollKey changes
                if (scrollKey !== lastScrollKeyRef.current) {
                    lastScrollKeyRef.current = scrollKey;
                    hasInitialScrolledRef.current = false;
                    setInitialKeepMounted(messages.length > 0);
                    initialScrollSettleUntilRef.current = performance.now() + INITIAL_BOTTOM_SETTLE_TIMEOUT_MS;
                    initialLayoutFollowUntilRef.current = 0;
                    isAtBottomRef.current = true;
                    setIsAtBottom(true);
                    prevOffsetRef.current = 0;
                    prevScrollSizeRef.current = 0;
                }

                if (!hasInitialScrolledRef.current && messages.length > 0 && !initialKeepMounted) {
                    setInitialKeepMounted(true);
                }

                if (hasInitialScrolledRef.current || messages.length === 0) {
                    return;
                }

                let attempts = 0;
                const maxAttempts = 8;
                const schedule = (fn: () => void) => {
                    initialScrollRafRef.current = requestAnimationFrame(fn);
                };

                const isCurrentRun = () => initialScrollRunRef.current === runId;
                const startedAt = performance.now();

                const revealOnce = () => {
                    if (hasInitialScrolledRef.current) return;
                    hasInitialScrolledRef.current = true;
                    initialLayoutFollowUntilRef.current = performance.now() + INITIAL_LAYOUT_FOLLOW_AFTER_REVEAL_MS;
                    setInitialKeepMounted(false);
                    onInitialScrollComplete?.();
                };

                const scrollLastItemIntoView = () => {
                    const vlist = virtuaRef.current;
                    if (!vlist) {
                        return false;
                    }
                    autoFollowScrollUntilRef.current = performance.now() + AUTO_FOLLOW_SCROLL_GUARD_MS;
                    // Use virtua's own index-based restore path so it can
                    // converge through estimated -> measured item heights.
                    // Directly chasing scrollSize during initial mount fights
                    // that convergence and can park long threads in the middle.
                    vlist.scrollToIndex(getBottomTargetIndex(), { align: 'end' });
                    prevOffsetRef.current = Math.max(0, vlist.scrollSize - vlist.viewportSize);
                    prevScrollSizeRef.current = vlist.scrollSize;
                    return true;
                };

                const waitForMeasuredBottom = (settleUntil: number, lastSize: number, lastOffset: number, stableFrames: number, lastChangedAt: number) => {
                    if (!isCurrentRun()) return;
                    if (performance.now() >= settleUntil) {
                        revealOnce();
                        return;
                    }
                    schedule(() => {
                        if (!isCurrentRun()) return;
                        const vlist = virtuaRef.current;
                        if (!vlist) {
                            return;
                        }
                        if (!isAtBottomRef.current || isPointerDownRef.current || isWheelScrollingRef.current) {
                            revealOnce();
                            return;
                        }

                        scrollLastItemIntoView();

                        const nextSize = vlist.scrollSize;
                        const nextOffset = vlist.scrollOffset;
                        const distanceFromBottom = nextSize - vlist.scrollOffset - vlist.viewportSize;
                        const sizeStable = Math.abs(nextSize - lastSize) <= 1;
                        const offsetStable = Math.abs(nextOffset - lastOffset) <= 1;
                        const atBottom = distanceFromBottom <= INITIAL_BOTTOM_DISTANCE_TOLERANCE_PX;
                        const changedAt = sizeStable && offsetStable ? lastChangedAt : performance.now();
                        const nextStableFrames = sizeStable && offsetStable && atBottom ? stableFrames + 1 : 0;
                        const minMeasured = performance.now() - startedAt >= INITIAL_BOTTOM_MIN_MEASURE_MS;
                        const quietMeasured = performance.now() - changedAt >= INITIAL_BOTTOM_QUIET_MS;
                        if (nextStableFrames >= INITIAL_BOTTOM_STABLE_FRAMES && minMeasured && quietMeasured) {
                            revealOnce();
                            return;
                        }

                        if (performance.now() >= settleUntil) {
                            revealOnce();
                            return;
                        }

                        waitForMeasuredBottom(settleUntil, nextSize, nextOffset, nextStableFrames, changedAt);
                    });
                };

                const attemptScroll = () => {
                    if (!isCurrentRun()) return;
                    attempts++;
                    const vlist = virtuaRef.current;
                    const scrollSize = vlist?.scrollSize ?? 0;
                    const viewportSize = vlist?.viewportSize ?? 0;

                    if (vlist && (scrollSize > 0 || viewportSize > 0)) {
                        logScrollEvent(`Initial scroll to bottom (attempts=${attempts}, scrollSize=${scrollSize})`, 'initial', {
                            offset: scrollSize,
                            size: scrollSize,
                            viewport: viewportSize,
                            bottom: 0,
                            atBottom: true,
                        });
                        initialScrollSettleUntilRef.current = Math.max(
                            initialScrollSettleUntilRef.current,
                            performance.now() + INITIAL_BOTTOM_SETTLE_TIMEOUT_MS
                        );
                        scrollLastItemIntoView();
                        waitForMeasuredBottom(initialScrollSettleUntilRef.current, scrollSize, vlist.scrollOffset, 0, performance.now());
                    } else if (attempts < maxAttempts) {
                        schedule(attemptScroll);
                    } else {
                        scrollLastItemIntoView();
                        revealOnce();
                    }
                };

                schedule(attemptScroll);
                return clearInitialScrollWork;
            }, [scrollKey, messages.length, onInitialScrollComplete, clearInitialScrollWork, getBottomTargetIndex, initialKeepMounted]);

            // Build message index map for quick lookup
            useEffect(() => {
                const map = new Map<string, number>();
                const ids: string[] = [];
                messages.forEach((msg, index) => {
                    map.set(msg.id, index);
                    ids.push(msg.id);
                });
                messageIndexMap.current = map;
                messageIdsRef.current = ids;
            }, [messages]);

            const nextAssistantByUserId = useMemo(() => {
                const map = new Map<string, ChatMessage>();
                let pendingUserId: string | null = null;
                for (const message of messages) {
                    if (message.message.role === 'user') {
                        pendingUserId = message.id;
                    } else if (message.message.role === 'assistant' && pendingUserId) {
                        map.set(pendingUserId, message);
                        pendingUserId = null;
                    }
                }
                return map;
            }, [messages]);

            const flushVisibleMessageChange = useCallback(() => {
                visibleMessageNotifyTimerRef.current = null;
                const messageId = pendingVisibleMessageIdRef.current;
                pendingVisibleMessageIdRef.current = null;
                if (!messageId || messageId === lastVisibleMessageIdRef.current) return;
                lastVisibleMessageIdRef.current = messageId;
                lastVisibleMessageNotifyAtRef.current = performance.now();
                onVisibleMessageChange?.(messageId);
            }, [onVisibleMessageChange]);

            const scheduleVisibleMessageChange = useCallback(
                (messageId: string) => {
                    if (!onVisibleMessageChange || messageId === lastVisibleMessageIdRef.current) return;
                    pendingVisibleMessageIdRef.current = messageId;
                    if (visibleMessageNotifyTimerRef.current) return;
                    const elapsed = performance.now() - lastVisibleMessageNotifyAtRef.current;
                    const delay = Math.max(0, VISIBLE_MESSAGE_NOTIFY_INTERVAL_MS - elapsed);
                    visibleMessageNotifyTimerRef.current = setTimeout(flushVisibleMessageChange, delay);
                },
                [flushVisibleMessageChange, onVisibleMessageChange]
            );

            useEffect(() => {
                lastVisibleMessageIdRef.current = null;
                pendingVisibleMessageIdRef.current = null;
                lastVisibleMessageNotifyAtRef.current = 0;
                if (visibleMessageNotifyTimerRef.current) {
                    clearTimeout(visibleMessageNotifyTimerRef.current);
                    visibleMessageNotifyTimerRef.current = null;
                }
            }, [scrollKey]);

            useEffect(() => {
                return () => {
                    if (visibleMessageNotifyTimerRef.current) {
                        clearTimeout(visibleMessageNotifyTimerRef.current);
                    }
                };
            }, []);

            // Content-length signal for the last message (matches LobeHub's lastMessageContentLength).
            // In LobeHub: typeof lastMessage?.content === 'string' ? lastMessage.content.length : 0
            // In Alma: UIMessage uses parts instead of a top-level content string, so we sum text part lengths.
            const lastMessageContentLength = (() => {
                const lastMsg = messages.length > 0 ? messages[messages.length - 1] : undefined;
                if (!lastMsg?.message?.parts) return 0;
                let len = 0;
                for (const part of lastMsg.message.parts) {
                    if (part.type === 'text' && 'text' in part) {
                        len += (part as { text: string }).text.length;
                    }
                }
                return len;
            })();

            // Persistent spring state across RAF frames. Velocity decays via
            // damping; resetting it (when user takes over, or we're at rest)
            // clears momentum so the next engagement starts fresh.
            const followVelocityRef = useRef(0);
            const followLastTickRef = useRef(0);

            const stepTowardBottom = useCallback(() => {
                const vlist = virtuaRef.current;
                if (!vlist) return false;
                const now = performance.now();
                if (now < userAutoFollowPauseUntilRef.current) {
                    followVelocityRef.current = 0;
                    followLastTickRef.current = 0;
                    return false;
                }
                const targetOffset = Math.max(0, vlist.scrollSize - vlist.viewportSize);
                const currentOffset = vlist.scrollOffset;
                const distance = targetOffset - currentOffset;
                if (distance <= 0.5) {
                    followVelocityRef.current = 0;
                    followLastTickRef.current = 0;
                    return false;
                }
                // dt normalized to 60Hz frames. Clamp to avoid catastrophic
                // jumps if the tab was backgrounded or a frame stalled.
                const lastTick = followLastTickRef.current;
                followLastTickRef.current = now;
                const dt = lastTick === 0 ? 1 : Math.min(2.5, (now - lastTick) / 16.667);

                // Spring integration (use-stick-to-bottom physics).
                followVelocityRef.current = (STREAM_FOLLOW_DAMPING * followVelocityRef.current + STREAM_FOLLOW_STIFFNESS * distance) / STREAM_FOLLOW_MASS;
                const step = followVelocityRef.current * dt;
                const next = Math.min(currentOffset + step, targetOffset);

                autoFollowScrollUntilRef.current = now + AUTO_FOLLOW_SCROLL_GUARD_MS;
                vlist.scrollTo(next);
                return true;
            }, []);

            // Kept name `autoScrollToBottom` for backwards compat with the
            // AutoScroll child component's prop wiring.
            const autoScrollToBottom = stepTowardBottom;

            // Follow scrollSize during streaming and for a short settling period after.
            // During streaming we catch CSS height transitions on tool/subagent cards
            // (260ms ease) that don't change message content — so AutoScroll's
            // content-driven deps miss them. Uses isAtBottomRef (not state) to avoid
            // oscillation issues.
            //
            // Pin on BOTH growth and shrink while at bottom: at end-of-stream the
            // streaming cursor pseudo-element (`with-streaming-cursor::after`) is
            // removed when isLoading flips false, shrinking the last message height
            // by ~24px. Without re-pinning, virtua clamps offset down → user sees
            // the viewport jump UP. The settling period keeps the loop alive briefly
            // after streaming ends so the cursor-removal layout commit is caught
            // even if it lands a frame after isFollowingGeneratedContent flipped.
            // Keep following after isLoading flips false long enough for the
            // streaming text smoother's short tail flush and word fade to finish.
            // User input still disengages immediately via the guards below.
            const SETTLE_AFTER_FOLLOW_MS = 4500;
            useEffect(() => {
                let lastScrollSize = virtuaRef.current?.scrollSize ?? 0;
                let rafId: number | null = null;
                const settleEndAt = isFollowingGeneratedContent ? Number.POSITIVE_INFINITY : performance.now() + SETTLE_AFTER_FOLLOW_MS;

                const tick = () => {
                    const vlist = virtuaRef.current;
                    const now = performance.now();
                    if (now >= settleEndAt) {
                        rafId = null;
                        return;
                    }
                    const autoFollowPaused = now < userAutoFollowPauseUntilRef.current;
                    if (vlist && isAtBottomRef.current && !autoFollowPaused && !isPointerDownRef.current && !isWheelScrollingRef.current) {
                        const currentScrollSize = vlist.scrollSize;
                        if (currentScrollSize !== lastScrollSize) {
                            const delta = currentScrollSize - lastScrollSize;
                            logScrollEvent(
                                `RAF: scrollSize ${delta > 0 ? 'grew' : 'shrank'} ${lastScrollSize}→${currentScrollSize} (${delta > 0 ? '+' : ''}${delta}px)`,
                                'raf-follow',
                                {
                                    offset: vlist.scrollOffset,
                                    size: currentScrollSize,
                                    viewport: vlist.viewportSize,
                                    bottom: currentScrollSize - vlist.scrollOffset - vlist.viewportSize,
                                    atBottom: true,
                                    generating: isFollowingGeneratedContent,
                                }
                            );
                        }
                        lastScrollSize = currentScrollSize;
                        // Always step toward bottom — eased, not jumped. Even on
                        // frames where scrollSize didn't change, we may still be
                        // catching up from a previous larger jump.
                        stepTowardBottom();
                    } else if (vlist) {
                        // Not at bottom — just track the size so we don't
                        // trigger a stale jump when user scrolls back down.
                        // Reset spring state so re-engagement starts fresh.
                        lastScrollSize = vlist.scrollSize;
                        followVelocityRef.current = 0;
                        followLastTickRef.current = 0;
                    }
                    rafId = requestAnimationFrame(tick);
                };

                rafId = requestAnimationFrame(tick);
                return () => {
                    if (rafId !== null) cancelAnimationFrame(rafId);
                };
            }, [isFollowingGeneratedContent, stepTowardBottom]);

            // Cleanup timers on unmount
            useEffect(() => {
                return () => {
                    if (scrollEndTimerRef.current) {
                        clearTimeout(scrollEndTimerRef.current);
                    }
                    if (scrollbarHideTimerRef.current) {
                        clearTimeout(scrollbarHideTimerRef.current);
                    }
                    if (wheelScrollTimerRef.current) {
                        clearTimeout(wheelScrollTimerRef.current);
                    }
                    clearInitialScrollWork();
                    initialLayoutFollowUntilRef.current = 0;
                };
            }, [clearInitialScrollWork]);

            // Expose imperative methods
            useImperativeHandle(
                ref,
                () => ({
                    scrollToBottom: (immediate = false) => {
                        const vlist = virtuaRef.current;
                        if (messages.length === 0 || !vlist) return;
                        logScrollEvent(`Imperative scrollToBottom(immediate=${immediate})`, 'imperative', {
                            offset: vlist.scrollOffset,
                            size: vlist.scrollSize,
                            viewport: vlist.viewportSize,
                            bottom: vlist.scrollSize - vlist.scrollOffset - vlist.viewportSize,
                        });
                        if (immediate) {
                            vlist.scrollToIndex(getBottomTargetIndex(), { align: 'end' });
                        } else {
                            vlist.scrollToIndex(getBottomTargetIndex(), {
                                align: 'end',
                                smooth: true,
                            });
                        }
                        isAtBottomRef.current = true;
                        setIsAtBottom(true);
                    },
                    scrollToMessage: (messageId: string) => {
                        const index = messageIndexMap.current.get(messageId);
                        if (index !== undefined) {
                            virtuaRef.current?.scrollToIndex(index, {
                                align: 'start',
                                smooth: true,
                            });
                            isAtBottomRef.current = false;
                            setIsAtBottom(false);
                            onVisibleMessageChange?.(messageId);
                        }
                    },
                    scrollToOffset: (offset: number) => {
                        virtuaRef.current?.scrollTo(offset);
                    },
                    isAtBottom: () => isAtBottomRef.current,
                }),
                [getBottomTargetIndex, messages.length, onVisibleMessageChange]
            );

            // Overlay scrollbar: sync the thumb's height/position with the virtua
            // scroller. Written straight to the DOM (no state) — this runs on every
            // scroll event and on every render, and must never re-render the list.
            const updateScrollbarGeometry = useCallback(() => {
                const virtualList = virtuaRef.current;
                const track = scrollbarTrackRef.current;
                const thumb = scrollbarThumbRef.current;
                if (!virtualList || !track || !thumb) return;
                const { scrollSize, viewportSize } = virtualList;
                const scrollable = scrollSize > viewportSize + 1;
                track.dataset.scrollable = scrollable ? 'true' : 'false';
                if (!scrollable) return;
                // Lazily re-read clientHeight only when the cache was invalidated
                // (mount or resize); otherwise reuse it to avoid a forced reflow.
                let trackHeight = scrollbarTrackHeightRef.current;
                if (!trackHeight) {
                    trackHeight = track.clientHeight;
                    scrollbarTrackHeightRef.current = trackHeight;
                }
                const MIN_THUMB_PX = 48;
                const thumbHeight = Math.min(trackHeight, Math.max(MIN_THUMB_PX, (viewportSize / scrollSize) * trackHeight));
                const maxTop = trackHeight - thumbHeight;
                const progress = Math.min(1, Math.max(0, virtualList.scrollOffset / (scrollSize - viewportSize)));
                thumb.style.height = `${thumbHeight}px`;
                thumb.style.transform = `translateY(${progress * maxTop}px)`;
            }, []);

            // Content growth (streaming) and window resizes change the geometry
            // without necessarily scrolling — both re-render, so sync after every
            // render. Idempotent style writes; costs microseconds.
            useEffect(() => {
                updateScrollbarGeometry();
            });

            // Dragging the overlay thumb. Events deliberately bubble to the outer
            // div so the existing pointer-intent logic treats a scrollbar drag like
            // a native one (disengaging follow-bottom on upward drags).
            const handleScrollbarPointerDown = useCallback((e: ReactPointerEvent<HTMLDivElement>) => {
                const virtualList = virtuaRef.current;
                const track = scrollbarTrackRef.current;
                const thumb = scrollbarThumbRef.current;
                if (!virtualList || !track || !thumb) return;
                const { scrollSize, viewportSize } = virtualList;
                if (scrollSize <= viewportSize + 1) return;
                const trackRect = track.getBoundingClientRect();
                const thumbRect = thumb.getBoundingClientRect();
                const maxTop = trackRect.height - thumbRect.height;
                if (maxTop <= 0) return;
                const scrollPerPx = (scrollSize - viewportSize) / maxTop;
                let grabOffsetY: number;
                if (e.clientY >= thumbRect.top && e.clientY <= thumbRect.bottom) {
                    grabOffsetY = e.clientY - thumbRect.top;
                } else {
                    // Track press: jump so the thumb centers on the pointer, then drag.
                    grabOffsetY = thumbRect.height / 2;
                    const top = Math.min(maxTop, Math.max(0, e.clientY - trackRect.top - grabOffsetY));
                    virtualList.scrollTo(top * scrollPerPx);
                }
                scrollbarDragRef.current = { grabOffsetY, scrollPerPx, trackTop: trackRect.top };
                track.dataset.dragging = 'true';
                track.setPointerCapture(e.pointerId);
                e.preventDefault();
            }, []);

            const handleScrollbarPointerMove = useCallback((e: ReactPointerEvent<HTMLDivElement>) => {
                const drag = scrollbarDragRef.current;
                const virtualList = virtuaRef.current;
                if (!drag || !virtualList) return;
                const top = e.clientY - drag.trackTop - drag.grabOffsetY;
                virtualList.scrollTo(Math.max(0, top * drag.scrollPerPx));
            }, []);

            const handleScrollbarPointerUp = useCallback((e: ReactPointerEvent<HTMLDivElement>) => {
                if (!scrollbarDragRef.current) return;
                scrollbarDragRef.current = null;
                const track = scrollbarTrackRef.current;
                if (track) {
                    delete track.dataset.dragging;
                    if (track.hasPointerCapture(e.pointerId)) {
                        track.releasePointerCapture(e.pointerId);
                    }
                }
            }, []);

            // The track overlays the scroller, so native wheel scrolling dead-zones
            // on it — forward wheel deltas to the scroller instead.
            const handleScrollbarWheel = useCallback((e: ReactWheelEvent<HTMLDivElement>) => {
                virtuaRef.current?.scrollBy(e.deltaY);
            }, []);

            // Handle scroll events
            const handleScroll = useCallback(
                (offset: number) => {
                    const virtualList = virtuaRef.current;
                    if (!virtualList) return;

                    const scrollSize = virtualList.scrollSize;
                    const viewportSize = virtualList.viewportSize;
                    const now = performance.now();

                    // Detect user-initiated up-scroll: offset decreased while scrollSize
                    // didn't shrink. Programmatic scrollToBottom only ever increases offset,
                    // so a real decrease is always the user (wheel, trackpad, scrollbar drag,
                    // keyboard). If scrollSize shrinks (virtua re-measures item height smaller
                    // than estimate), virtua may clamp offset down — that's NOT user intent,
                    // so require scrollSize to have grown or stayed the same.
                    const prevOffset = prevOffsetRef.current;
                    const prevScrollSize = prevScrollSizeRef.current;
                    const USER_UP_SCROLL_TOLERANCE_PX = 10; // ignore sub-pixel jitter
                    const isInitialLayoutFollow = now < initialLayoutFollowUntilRef.current;
                    const isAutoFollowScroll =
                        (now < autoFollowScrollUntilRef.current || isInitialLayoutFollow) &&
                        now >= recentUserScrollInputUntilRef.current &&
                        !isWheelScrollingRef.current &&
                        !isPointerDownRef.current;
                    const userScrolledUp =
                        (!isAutoFollowScroll && offset < prevOffset - USER_UP_SCROLL_TOLERANCE_PX && scrollSize >= prevScrollSize) ||
                        // Scrollbar drag: pointer is down and offset is moving up — regardless of
                        // tolerance, this is unambiguous user intent.
                        (isPointerDownRef.current && offset < prevOffset);
                    prevOffsetRef.current = offset;
                    prevScrollSizeRef.current = scrollSize;

                    // Determine atBottom. Strict rule: once the user scrolls up at all, stay
                    // disengaged until they LITERALLY return to the bottom. A small flick that
                    // leaves them 20px off should not re-engage just because ENTER=100 says so.
                    //
                    // Cases:
                    // 1. At bottom + user deliberately up-scrolled → disengage immediately
                    //    (bypass LEAVE hysteresis so even small flicks release follow).
                    // 2. Already disengaged + user is scrolling DOWN toward bottom → use the
                    //    looser ENTER threshold so they can re-engage even if streaming
                    //    content keeps the absolute bottom moving away from them.
                    // 3. Already disengaged + user still actively scrolling up / sideways →
                    //    stay disengaged regardless. Any mid-flick re-engage violates intent.
                    // 4. Already disengaged + scrolling settled → only re-engage if user has
                    //    actually reached the absolute bottom (within 5px tolerance). The
                    //    usual ENTER threshold (100px) is too forgiving after an explicit
                    //    up-scroll — landing 20px short means they wanted to stop there.
                    // 5. Already at bottom + scrollSize fluctuation within LEAVE hysteresis
                    //    → keep atBottom true. Normal virtua-height-fluctuation absorption.
                    const USER_DOWN_SCROLL_TOLERANCE_PX = 10;
                    const userScrolledDown = offset > prevOffset + USER_DOWN_SCROLL_TOLERANCE_PX || (isPointerDownRef.current && offset > prevOffset);
                    const userActivelyScrolling = isWheelScrollingRef.current || isPointerDownRef.current || now < recentUserScrollInputUntilRef.current;
                    const distanceFromBottom = scrollSize - offset - viewportSize;
                    const AT_BOTTOM_STRICT_TOLERANCE_PX = 5;
                    if (userScrolledUp) {
                        userAutoFollowPauseUntilRef.current = Math.max(userAutoFollowPauseUntilRef.current, now + USER_SCROLL_PAUSE_MS);
                        autoFollowScrollUntilRef.current = 0;
                    }
                    if (userScrolledDown && distanceFromBottom <= AT_BOTTOM_STRICT_TOLERANCE_PX) {
                        userAutoFollowPauseUntilRef.current = 0;
                    }
                    const autoFollowPaused = now < userAutoFollowPauseUntilRef.current;
                    let nearBottom: boolean;
                    if (isAutoFollowScroll && isAtBottomRef.current) {
                        // Programmatic follow-bottom can produce transient offset
                        // decreases when virtua remeasures tall streaming content.
                        // Treat those as layout correction, not user intent.
                        nearBottom = true;
                    } else if (userScrolledUp && isAtBottomRef.current) {
                        nearBottom = false;
                    } else if (autoFollowPaused && !isAtBottomRef.current && distanceFromBottom > AT_BOTTOM_STRICT_TOLERANCE_PX) {
                        nearBottom = false;
                    } else if (!isAtBottomRef.current && userScrolledDown) {
                        // User is intentionally chasing the bottom during streaming.
                        // Use the standard ENTER threshold so they can catch up even when
                        // content growth nudges the true bottom further down each frame.
                        nearBottom = distanceFromBottom <= AT_BOTTOM_ENTER_THRESHOLD;
                    } else if (!isAtBottomRef.current && userActivelyScrolling) {
                        nearBottom = false;
                    } else if (!isAtBottomRef.current) {
                        // Disengaged and settled — only re-engage at the true bottom
                        nearBottom = distanceFromBottom <= AT_BOTTOM_STRICT_TOLERANCE_PX;
                    } else {
                        // Already at bottom — use LEAVE hysteresis to tolerate scrollSize jitter
                        nearBottom = distanceFromBottom <= AT_BOTTOM_LEAVE_THRESHOLD;
                    }

                    // Log atBottom state changes
                    const prevAtBottom = isAtBottomRef.current;
                    if (nearBottom !== prevAtBottom) {
                        logScrollEvent(
                            `atBottom changed ${prevAtBottom}→${nearBottom} (dist=${Math.round(scrollSize - offset - viewportSize)}px)`,
                            'state-change',
                            { offset, size: scrollSize, viewport: viewportSize, bottom: scrollSize - offset - viewportSize, atBottom: nearBottom }
                        );
                    }

                    // Update scroll debug metrics
                    updateScrollMetrics({
                        scrollOffset: offset,
                        scrollSize,
                        viewportSize,
                        isAtBottom: nearBottom,
                        isScrolling: true,
                        isGenerating: isLoading,
                    });

                    isAtBottomRef.current = nearBottom;
                    setIsAtBottom(nearBottom);
                    onScroll?.(nearBottom, offset);

                    // Remember the live scroll anchor so width reflows (sidebar open/close) can
                    // restore the exact position. Frozen while a resize is in progress.
                    if (!isResizingRef.current) scrollAnchorRef.current = captureAnchor();

                    if (isInitialLayoutFollow && nearBottom && distanceFromBottom > INITIAL_BOTTOM_DISTANCE_TOLERANCE_PX) {
                        autoFollowScrollUntilRef.current = now + AUTO_FOLLOW_SCROLL_GUARD_MS;
                        requestAnimationFrame(() => {
                            virtuaRef.current?.scrollToIndex(getBottomTargetIndex(), { align: 'end' });
                        });
                    }

                    // Track scrolling state with debounce (matches LobeHub's 150ms timer)
                    setIsScrolling(true);
                    if (scrollEndTimerRef.current) {
                        clearTimeout(scrollEndTimerRef.current);
                    }
                    scrollEndTimerRef.current = setTimeout(() => {
                        setIsScrolling(false);
                    }, 150);

                    setScrollbarVisible(true);
                    if (scrollbarHideTimerRef.current) {
                        clearTimeout(scrollbarHideTimerRef.current);
                    }
                    scrollbarHideTimerRef.current = setTimeout(() => {
                        setScrollbarVisible(false);
                    }, 1000);
                    updateScrollbarGeometry();

                    // Track visible message for timeline (at ~25% of viewport)
                    const messageIds = messageIdsRef.current;
                    if (onVisibleMessageChange && messageIds.length > 0) {
                        // Use findItemIndex to find the item at 25% of viewport
                        const targetOffset = offset + viewportSize * 0.25;
                        const index = virtualList.findItemIndex(targetOffset);

                        if (index >= 0 && index < messageIds.length) {
                            const visibleMessageId = messageIds[index];
                            if (visibleMessageId) scheduleVisibleMessageChange(visibleMessageId);
                        }
                    }
                },
                [onScroll, onVisibleMessageChange, isLoading, getBottomTargetIndex, scheduleVisibleMessageChange, captureAnchor, updateScrollbarGeometry]
            );

            // Clear scrolling state when scroll animation/momentum ends (matches LobeHub's handleScrollEnd)
            const handleScrollEnd = useCallback(() => {
                logScrollEvent('Scroll momentum/animation ended', 'scroll-end');
                setIsScrolling(false);
                if (scrollEndTimerRef.current) {
                    clearTimeout(scrollEndTimerRef.current);
                    scrollEndTimerRef.current = null;
                }
            }, []);

            // Force-disengage auto-scroll — used by input-intent handlers (wheel up, pointer
            // drag on scrollbar, keyboard up). We can't rely on handleScroll's offset-decrease
            // check alone, because the RAF auto-follow tick runs every frame and can scroll
            // back down between the user's scroll and virtua's onScroll callback, hiding the
            // decrease. Input events fire synchronously before the scroll lands, so we flip
            // atBottom here pre-emptively — that closes both the AutoScroll gate and the RAF
            // tick gate (both read isAtBottomRef.current) before the next frame.
            const disengageAutoScroll = useCallback(() => {
                const now = performance.now();
                userAutoFollowPauseUntilRef.current = Math.max(userAutoFollowPauseUntilRef.current, now + USER_SCROLL_PAUSE_MS);
                initialScrollSettleUntilRef.current = 0;
                initialLayoutFollowUntilRef.current = 0;
                autoFollowScrollUntilRef.current = 0;
                if (isAtBottomRef.current) {
                    logScrollEvent('User input — disengaging auto-scroll', 'user-disengage');
                    isAtBottomRef.current = false;
                    setIsAtBottom(false);
                }
            }, []);

            // Suspend auto-scroll while user is pointer-dragging (fixes #208).
            // Also disengage on pointer-down so scrollbar drag immediately releases follow-bottom.
            const handlePointerDown = useCallback(() => {
                isPointerDownRef.current = true;
            }, []);
            const handlePointerUp = useCallback(() => {
                isPointerDownRef.current = false;
            }, []);

            // Suspend auto-scroll while user is wheel-scrolling upward.
            // Wheel fires before the scroll lands, so flipping atBottom here wins the race
            // against the RAF follow-tick that would otherwise pull the user back down.
            // Rule: ANY up-scroll disengages until the user deliberately scrolls back down
            // to near-bottom. Do NOT auto-re-engage on timer expiry just because distance
            // happens to be small — that violates the user's explicit up-scroll intent.
            const handleWheel = useCallback(
                (e: React.WheelEvent) => {
                    if (Math.abs(e.deltaY) < 0.5) return;
                    recentUserScrollInputUntilRef.current = performance.now() + USER_SCROLL_INPUT_GUARD_MS;
                    isWheelScrollingRef.current = true;
                    if (wheelScrollTimerRef.current) {
                        clearTimeout(wheelScrollTimerRef.current);
                    }
                    wheelScrollTimerRef.current = setTimeout(() => {
                        isWheelScrollingRef.current = false;
                        wheelScrollTimerRef.current = null;
                    }, 300);

                    if (e.deltaY < 0) {
                        // Scrolling up — disengage follow-bottom and let the
                        // user's momentum finish without being pulled back down.
                        disengageAutoScroll();
                    }
                },
                [disengageAutoScroll]
            );

            // Keyboard scroll-up intents. ArrowUp / PageUp / Home all mean "I want to read
            // higher up"; like wheel, the event fires before the scroll.
            //
            // Only react when the scroll wrapper itself has focus. Events bubbling up from
            // focused children (a Copy button inside a message, a textarea, etc.) are not
            // scroll intents — arrow keys there mean navigate/move cursor, not scroll.
            const handleKeyDown = useCallback(
                (e: React.KeyboardEvent) => {
                    if (e.target !== e.currentTarget) return;
                    if (e.key === 'ArrowUp' || e.key === 'PageUp' || e.key === 'Home') {
                        recentUserScrollInputUntilRef.current = performance.now() + USER_SCROLL_INPUT_GUARD_MS;
                        disengageAutoScroll();
                    }
                },
                [disengageAutoScroll]
            );

            // Touch drag: finger moves DOWN on screen = content scrolls UP = user wants
            // to read higher. Record the starting clientY on touchstart (don't disengage
            // yet — a plain tap should not kill follow-bottom), and disengage on touchmove
            // only after finger has moved down past TOUCH_DRAG_THRESHOLD_PX.
            const TOUCH_DRAG_THRESHOLD_PX = 8;
            const handleTouchStart = useCallback((e: React.TouchEvent) => {
                touchStartYRef.current = e.touches[0]?.clientY ?? null;
            }, []);
            const handleTouchMove = useCallback(
                (e: React.TouchEvent) => {
                    const startY = touchStartYRef.current;
                    if (startY == null) return;
                    const currentY = e.touches[0]?.clientY;
                    if (currentY == null) return;
                    if (currentY - startY > TOUCH_DRAG_THRESHOLD_PX) {
                        recentUserScrollInputUntilRef.current = performance.now() + USER_SCROLL_INPUT_GUARD_MS;
                        disengageAutoScroll();
                        // Disengage once per gesture — reset so later moves don't re-fire
                        // logs (and don't re-disengage after user scrolls back to bottom).
                        touchStartYRef.current = null;
                    }
                },
                [disengageAutoScroll]
            );
            const handleTouchEnd = useCallback(() => {
                touchStartYRef.current = null;
            }, []);

            // Render a single message item
            const renderMessage = useCallback(
                (message: ChatMessage, index: number) => {
                    const isLastMessage = index === messages.length - 1;
                    const isLastAssistant = isLastMessage && message.message.role === 'assistant';
                    const showAutoTools = isLastAssistant && toolAnalysisSelectedTools.length > 0;
                    const showAutoSkills = isLastAssistant && skillAnalysisSelectedSkills.length > 0;
                    const showRetrievedMemories = isLastAssistant && retrievedMemories.length > 0;

                    const nextAssistantMessage = message.message.role === 'user' ? nextAssistantByUserId.get(message.id) : undefined;

                    // Use depth-based key for user messages so the optimistic
                    // message (key=optimistic-xxx) and real message (key=real-id)
                    // share the same key — React updates props instead of
                    // remounting, so the CSS entry animation plays exactly once.
                    const stableKey =
                        message.message.role === 'user' && message.metadata?.depth != null
                            ? `user-d${message.metadata.depth}`
                            : message.metadata?.slotId || message.id;

                    // Only the last assistant card actually cares about isLoading
                    // (it gates the streaming cursor + smooth-stream behavior). Forwarding
                    // the global value to every card means every card re-renders when
                    // generation completes — that's the beach-ball at end-of-turn. Pass
                    // false to the rest so memo() short-circuits them.
                    const messageIsLoading = isLastAssistant ? isLoading : false;

                    // pr-[15px] puts right-aligned user cards 8px from the overlay
                    // scrollbar pill (4px wide at inset 3px) — matching the 8px between
                    // the pill and the floating artifact bar (see the pr-[51px] wrapper
                    // in Chat.tsx). Fixed px so UI font scaling cannot break the
                    // symmetry. Virtua does not support padding on the scroller itself,
                    // so the inset lives on each row.
                    return (
                        <div key={stableKey} data-message-id={message.id} className="pb-2 pr-[15px]">
                            <ChatMessageCard
                                threadId={threadId}
                                threadModel={threadModel}
                                enableArtifacts={enableArtifacts}
                                isLastMessage={isLastMessage}
                                nextAssistantMessage={nextAssistantMessage}
                                message={message}
                                isLoading={messageIsLoading}
                                selectedModel={selectedModel}
                                selectedTools={selectedTools}
                                selectedMCPServers={selectedMCPServers}
                                reasoningEffort={reasoningEffort}
                                autoSelectedTools={showAutoTools ? toolAnalysisSelectedTools : undefined}
                                autoSelectedSkills={showAutoSkills ? skillAnalysisSelectedSkills : undefined}
                                retrievedMemories={showRetrievedMemories ? retrievedMemories : undefined}
                                skillExtraction={
                                    skillExtractionByMessageId?.get(message.id) ??
                                    (message.metadata?.extractedSkill
                                        ? { stage: 'done' as const, message: '', extractedSkill: message.metadata.extractedSkill }
                                        : undefined)
                                }
                                onViewExtractedSkill={onViewExtractedSkill}
                                subagentMessages={subagentMessages}
                                isDeleting={Boolean(deletingMessageIds?.has(message.id))}
                                onEditRequest={onEditRequest}
                                onBranchRequest={onBranchRequest}
                                onRetryStart={onRetryStart}
                                onRollbackRequest={onRollbackRequest}
                            />
                            {isLastMessage && (
                                <AutoScroll
                                    atBottom={isAtBottom}
                                    isAtBottomRef={isAtBottomRef}
                                    isScrolling={isScrolling}
                                    isGenerating={isFollowingGeneratedContent}
                                    scrollToBottom={autoScrollToBottom}
                                    messagesLength={messages.length}
                                    lastMessageContentLength={lastMessageContentLength}
                                />
                            )}
                            {isLastMessage && footerContent && <div className="pb-2">{footerContent}</div>}
                        </div>
                    );
                },
                [
                    messages.length,
                    nextAssistantByUserId,
                    threadId,
                    threadModel,
                    enableArtifacts,
                    isLoading,
                    selectedModel,
                    selectedTools,
                    selectedMCPServers,
                    reasoningEffort,
                    toolAnalysisSelectedTools,
                    skillAnalysisSelectedSkills,
                    retrievedMemories,
                    isAtBottom,
                    isAtBottomRef,
                    isScrolling,
                    isFollowingGeneratedContent,
                    autoScrollToBottom,
                    lastMessageContentLength,
                    footerContent,
                    skillExtractionByMessageId,
                    onViewExtractedSkill,
                    subagentMessages,
                    deletingMessageIds,
                    onEditRequest,
                    onBranchRequest,
                    onRetryStart,
                    onRollbackRequest,
                ]
            );

            if (messages.length === 0) {
                return footerContent ? <div className={className}>{footerContent}</div> : null;
            }

            return (
                <div
                    ref={outerRef}
                    style={{ height: '100%', position: 'relative' }}
                    tabIndex={-1}
                    onPointerDown={handlePointerDown}
                    onPointerUp={handlePointerUp}
                    onPointerLeave={handlePointerUp}
                    onPointerCancel={handlePointerUp}
                    onWheel={handleWheel}
                    onKeyDown={handleKeyDown}
                    onTouchStart={handleTouchStart}
                    onTouchMove={handleTouchMove}
                    onTouchEnd={handleTouchEnd}
                    onTouchCancel={handleTouchEnd}
                >
                    <VList
                        ref={virtuaRef}
                        className={cn('chat-scroll-area', className)}
                        data={messages}
                        style={{ height: '100%' }}
                        onScroll={handleScroll}
                        onScrollEnd={handleScrollEnd}
                        keepMounted={initialKeepMountedIndexes}
                        // Keep overscan bounded so long threads do not mount a tall stack of cards while scrolling.
                        bufferSize={listBufferSize}
                    >
                        {renderMessage}
                    </VList>
                    <div
                        ref={scrollbarTrackRef}
                        className="chat-overlay-scrollbar"
                        data-visible={scrollbarVisible ? 'true' : 'false'}
                        onPointerDown={handleScrollbarPointerDown}
                        onPointerMove={handleScrollbarPointerMove}
                        onPointerUp={handleScrollbarPointerUp}
                        onPointerCancel={handleScrollbarPointerUp}
                        onWheel={handleScrollbarWheel}
                    >
                        <div ref={scrollbarThumbRef} className="chat-overlay-scrollbar-thumb" />
                    </div>
                </div>
            );
        }
    )
);

VirtualizedMessageList.displayName = 'VirtualizedMessageList';
