import {
    memo,
    forwardRef,
    useRef,
    useImperativeHandle,
    useCallback,
    useEffect,
    useLayoutEffect,
    useMemo,
    useState,
    ReactNode,
    type PointerEvent as ReactPointerEvent,
    type WheelEvent as ReactWheelEvent,
} from 'react';
import { Virtuoso, type VirtuosoHandle } from 'react-virtuoso';
import { cn } from '@/lib/utils';
import { CHAT_ROW_GUTTER } from '@/lib/chatColumn';
import { FileUIPart } from 'ai';
import { ChatMessageCard } from './ChatMessageCard';
import { MessageTimeBoundary } from './MessageTimeBoundary';
import { MessageRenderBoundary } from './MessageRenderBoundary';
import type { ChatMessage, RetrievedMemory, SkillExtractionStage, ExtractedSkillInfo } from '@/types/chat';
import type { SubagentMessage } from '@/types/streaming';
import type { ExtendedToolSelectionMode } from '@/constants/tools';
import type { ReasoningEffort } from '@/components/ReasoningEffortAction';
import { updateScrollMetrics } from '@/lib/scrollDebugLog';
import { useStreamPhase } from '@/lib/streamDebugStore';
import { referenceInitialLocation } from '@/lib/references/messageNavigation';
import { estimateMessageHeights } from '@/lib/messageHeightEstimate';
import { findLiveTailIndex, findLiveTurnStartIndex } from '@/lib/liveTail';
import { collectTaskToolAnchors, sliceSubagentMessagesByOwner, type TaskToolAnchors } from '@/lib/subagentMessageUtils';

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
    /** Source-message navigation starts at this row, not the last reply. */
    initialMessageId?: string;
    /** Callback when initial scroll is complete */
    onInitialScrollComplete?: () => void;
}

export interface VirtualizedMessageListHandle {
    scrollToBottom: (immediate?: boolean) => void;
    scrollToMessage: (messageId: string) => void;
    scrollToOffset: (offset: number) => void;
    /** Get whether the list is currently scrolled near the bottom */
    isAtBottom: () => boolean;
    /**
     * Measured, not debounced: true when the scroller has nothing below the
     * fold — content that doesn't overflow counts, since there is no bottom
     * to scroll to. For after-the-fact checks (rail expand/collapse settled).
     */
    isScrolledToEnd: () => boolean;
}

// Distance from the bottom (px) still considered "at bottom" — drives both
// follow-to-bottom re-engagement and the scroll-to-bottom button in Chat.
const AT_BOTTOM_THRESHOLD_PX = 120;
/** How long an activity rail's expand/collapse takes to finish growing (CollapseRegion + anchor window). */
export const ACTIVITY_TOGGLE_SETTLE_MS = 700;
/** Cadence of the belt-and-suspenders bottom-pin check while streaming (see the effect that uses it). */
const PIN_CORRECTOR_INTERVAL_MS = 250;
/** How long after a thread is entered the bottom pin waits for row heights to settle (see entryPinUntilRef). */
const ENTRY_PIN_WINDOW_MS = 1500;
/** Quiet period (no content-height change) after which the entry-window pin fires. */
const ENTRY_PIN_SETTLE_MS = 50;
/** Longest the entry-window pin is deferred while heights keep changing (a streaming reply never goes quiet). */
const ENTRY_PIN_MAX_WAIT_MS = 200;
// Throttle interval for notifying the timeline which message is centered.
const VISIBLE_MESSAGE_NOTIFY_INTERVAL_MS = 96;
// Overscan (px above/below the viewport) — keeps a modest buffer so scrolling
// doesn't reveal blank space, without mounting a tall stack of heavy cards.
// Rows are mounted this far outside the viewport. Tool-heavy assistant cards on
// long agent threads run to ~2,000 DOM nodes / 2,500 px each and take 100–300 ms
// to mount; with 600 px of overscan a fast wheel gesture reached them while they
// were still mounting, so the area under the finger was blank until the task
// finished — read as "scrolling lags behind my hand". 1,800 px (~3 viewports)
// gets the mount done while the row is still comfortably off-screen. Memory cost
// is a handful of extra cards.
const OVERSCAN_PX = 1800;

/**
 * Virtualized chat message list built on react-virtuoso.
 *
 * Virtuoso natively owns virtualization + stick-to-bottom (`followOutput`) + a
 * debounced "am I at the bottom?" signal (`atBottomStateChange`) + resize-driven
 * re-measurement. That replaces the previous hand-rolled state machine (RAF
 * spring follow-loop, three time-window guards, a separate AutoScroll child, and
 * wheel/touch/keyboard intent handlers) — which derived that boolean from a
 * fluctuating scrollSize and produced the scroll jitter + scroll-to-bottom button
 * flicker. The public props/handle are unchanged so Chat.tsx is untouched.
 */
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
                initialMessageId,
                onInitialScrollComplete,
            },
            ref
        ) => {
            const virtuosoRef = useRef<VirtuosoHandle>(null);
            const scrollerElRef = useRef<HTMLElement | Window | null>(null);
            const isAtBottomRef = useRef(true);
            // Custom overlay scrollbar (the app hides the native one). Driven straight
            // to the DOM off the scroller's native scroll metrics — no React state, so
            // scrolling never re-renders the list.
            const scrollbarTrackRef = useRef<HTMLDivElement | null>(null);
            const scrollbarThumbRef = useRef<HTMLDivElement | null>(null);
            const scrollbarTrackHeightRef = useRef(0);
            const scrollbarHideTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
            const scrollbarDragRef = useRef<{ grabOffsetY: number; scrollPerPx: number; trackTop: number } | null>(null);
            // Low-pass state for the thumb — absorbs the virtualized scroller's
            // scrollHeight/scrollTop jitter (heights re-measured as cards mount).
            const scrollbarSmoothTopRef = useRef(0);
            const scrollbarSmoothHeightRef = useRef(0);
            const scrollbarSmoothInitRef = useRef(false);
            const scrollbarSettleTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
            const streamPhase = useStreamPhase();
            const isFollowingGeneratedContent = isLoading || streamPhase === 'flushing';

            // message id -> index, for scrollToMessage and visible-message notify.
            const messageIndexMap = useMemo(() => {
                const map = new Map<string, number>();
                messages.forEach((m, i) => map.set(m.id, i));
                return map;
            }, [messages]);

            // Map a user message to the assistant reply that follows it (used by
            // ChatMessageCard to render inline branch/next affordances).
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

            // Per-card subagent slices. The thread-wide map changes identity on
            // every subagent flush (~25 Hz per streaming subagent); passing it to
            // every ChatMessageCard re-rendered all visible cards each time. Each
            // card gets only its own subagents, and a slice whose entries did not
            // change keeps its identity so memo() bails. Anchor scans are cached
            // per message object (messages are immutable; only the streaming one
            // is replaced), so this is O(subagents + messages) per flush.
            const taskAnchorsCacheRef = useRef(new WeakMap<ChatMessage, TaskToolAnchors | null>());
            const subagentSlicesRef = useRef<Map<string, Map<string, SubagentMessage>>>(new Map());
            const subagentMessagesByOwner = useMemo(() => {
                if (!subagentMessages || subagentMessages.size === 0) {
                    subagentSlicesRef.current = new Map();
                    return subagentSlicesRef.current;
                }
                const cache = taskAnchorsCacheRef.current;
                const anchorsOf = (messageId: string): TaskToolAnchors | null => {
                    const index = messageIndexMap.get(messageId);
                    const message = index === undefined ? undefined : messages[index];
                    if (!message) return null;
                    let anchors = cache.get(message);
                    if (anchors === undefined) {
                        anchors = collectTaskToolAnchors(message.message);
                        cache.set(message, anchors);
                    }
                    return anchors;
                };
                const next = sliceSubagentMessagesByOwner(subagentMessages, messageIndexMap.keys(), anchorsOf, subagentSlicesRef.current);
                subagentSlicesRef.current = next;
                return next;
            }, [subagentMessages, messages, messageIndexMap]);

            // --- visible-message notify (timeline highlight), throttled ---------
            const lastVisibleIdRef = useRef<string | null>(null);
            const visibleNotifyTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
            const lastNotifyAtRef = useRef(0);
            const messagesRef = useRef(messages);
            messagesRef.current = messages;
            // Which message the reader is "on": the rendered row under a reading
            // line a quarter down the viewport. Clamped at both ends — sitting at
            // the bottom means the latest message, full stop. The old pick was
            // "25% into the rendered index range", which at the end of a thread
            // landed a few rows above the last one (the range includes overscan
            // and every row above the viewport), so the timeline marker never
            // reached the newest turn while the reader was already there.
            const pickVisibleMessageId = useCallback((): string | null => {
                const list = messagesRef.current;
                if (list.length === 0) return null;
                const scroller = scrollerElRef.current;
                if (!scroller || scroller instanceof Window) return null;
                if (isAtBottomRef.current) return list[list.length - 1].id;
                if (scroller.scrollTop <= 4) return list[0].id;
                const rows = scroller.querySelectorAll<HTMLElement>('[data-message-id]');
                if (rows.length === 0) return null;
                const readingLine = scroller.getBoundingClientRect().top + scroller.clientHeight * 0.25;
                for (const row of rows) {
                    if (row.getBoundingClientRect().bottom >= readingLine) return row.dataset.messageId ?? null;
                }
                return rows[rows.length - 1].dataset.messageId ?? null;
            }, []);
            const flushVisible = useCallback(() => {
                visibleNotifyTimerRef.current = null;
                const id = pickVisibleMessageId();
                if (!id || id === lastVisibleIdRef.current) return;
                lastVisibleIdRef.current = id;
                lastNotifyAtRef.current = performance.now();
                onVisibleMessageChange?.(id);
            }, [onVisibleMessageChange, pickVisibleMessageId]);
            const scheduleVisible = useCallback(() => {
                if (!onVisibleMessageChange) return;
                if (visibleNotifyTimerRef.current) return;
                const elapsed = performance.now() - lastNotifyAtRef.current;
                visibleNotifyTimerRef.current = setTimeout(flushVisible, Math.max(0, VISIBLE_MESSAGE_NOTIFY_INTERVAL_MS - elapsed));
            }, [flushVisible, onVisibleMessageChange]);
            useEffect(() => {
                // reset on thread switch
                lastVisibleIdRef.current = null;
                lastNotifyAtRef.current = 0;
                if (visibleNotifyTimerRef.current) {
                    clearTimeout(visibleNotifyTimerRef.current);
                    visibleNotifyTimerRef.current = null;
                }
            }, [scrollKey]);
            useEffect(
                () => () => {
                    if (visibleNotifyTimerRef.current) clearTimeout(visibleNotifyTimerRef.current);
                },
                []
            );

            const readScrollTop = useCallback(() => {
                const el = scrollerElRef.current;
                if (!el || el instanceof Window) return 0;
                return el.scrollTop;
            }, []);

            // --- overlay scrollbar (synced to the native scroller, DOM-only) --------
            // `snap` jumps straight to the target (drag + scroll-idle settle);
            // otherwise the thumb is low-passed toward the target so the scroller's
            // scrollHeight/scrollTop jitter (from re-measuring off-screen cards on
            // first scroll-through) doesn't make it lurch or tick backwards.
            // scrollHeight/clientHeight of the scroller, refreshed from ResizeObserver
            // callbacks (which run after layout, so the reads are free). The scroll
            // handler below runs on every scroll event, usually right after Virtuoso
            // committed newly mounted rows — reading scrollHeight there forced a
            // synchronous layout of the whole list per event (~10 ms each on a long
            // thread, the top app-side cost while scrolling). scrollTop alone is
            // cheap to read.
            const scrollGeometryRef = useRef({ scrollHeight: 0, clientHeight: 0 });
            const refreshScrollGeometry = useCallback(() => {
                const scroller = scrollerElRef.current;
                if (!scroller || scroller instanceof Window) return;
                scrollGeometryRef.current = { scrollHeight: scroller.scrollHeight, clientHeight: scroller.clientHeight };
            }, []);
            const updateScrollbarGeometry = useCallback(
                (snap = false) => {
                    const scroller = scrollerElRef.current;
                    const track = scrollbarTrackRef.current;
                    const thumb = scrollbarThumbRef.current;
                    if (!scroller || scroller instanceof Window || !track || !thumb) return;
                    if (!scrollGeometryRef.current.scrollHeight) refreshScrollGeometry();
                    const scrollSize = scrollGeometryRef.current.scrollHeight;
                    const viewportSize = scrollGeometryRef.current.clientHeight;
                    const scrollable = scrollSize > viewportSize + 1;
                    track.dataset.scrollable = scrollable ? 'true' : 'false';
                    if (!scrollable) return;
                    // Reading clientHeight forces layout; cache it, invalidated on resize.
                    let trackHeight = scrollbarTrackHeightRef.current;
                    if (!trackHeight) {
                        trackHeight = track.clientHeight;
                        scrollbarTrackHeightRef.current = trackHeight;
                    }
                    const MIN_THUMB_PX = 48;
                    const targetHeight = Math.min(trackHeight, Math.max(MIN_THUMB_PX, (viewportSize / scrollSize) * trackHeight));
                    const maxTop = trackHeight - targetHeight;
                    const progress = Math.min(1, Math.max(0, scroller.scrollTop / (scrollSize - viewportSize)));
                    const targetTop = progress * maxTop;
                    const immediate = snap || !!scrollbarDragRef.current || !scrollbarSmoothInitRef.current;
                    if (immediate) {
                        scrollbarSmoothTopRef.current = targetTop;
                        scrollbarSmoothHeightRef.current = targetHeight;
                        scrollbarSmoothInitRef.current = true;
                    } else {
                        const A = 0.28;
                        scrollbarSmoothTopRef.current += (targetTop - scrollbarSmoothTopRef.current) * A;
                        scrollbarSmoothHeightRef.current += (targetHeight - scrollbarSmoothHeightRef.current) * A;
                    }
                    thumb.style.height = `${scrollbarSmoothHeightRef.current}px`;
                    thumb.style.transform = `translateY(${scrollbarSmoothTopRef.current}px)`;
                },
                [refreshScrollGeometry]
            );

            const showScrollbar = useCallback(() => {
                const track = scrollbarTrackRef.current;
                if (!track) return;
                track.dataset.visible = 'true';
                if (scrollbarHideTimerRef.current) clearTimeout(scrollbarHideTimerRef.current);
                scrollbarHideTimerRef.current = setTimeout(() => {
                    if (scrollbarTrackRef.current) scrollbarTrackRef.current.dataset.visible = 'false';
                }, 1000);
            }, []);

            const setScrollerScrollTop = useCallback((top: number) => {
                const scroller = scrollerElRef.current;
                if (scroller && !(scroller instanceof Window)) scroller.scrollTop = top;
            }, []);

            const handleScrollbarPointerDown = useCallback(
                (e: ReactPointerEvent<HTMLDivElement>) => {
                    const scroller = scrollerElRef.current;
                    const track = scrollbarTrackRef.current;
                    const thumb = scrollbarThumbRef.current;
                    if (!scroller || scroller instanceof Window || !track || !thumb) return;
                    // Grabbing the scrollbar is explicit navigation intent —
                    // disengage pinning (re-engages at bottom, see onNativeScroll).
                    pinDisengagedRef.current = true;
                    const scrollSize = scroller.scrollHeight;
                    const viewportSize = scroller.clientHeight;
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
                        // Track press: center the thumb on the pointer, then drag.
                        grabOffsetY = thumbRect.height / 2;
                        setScrollerScrollTop(Math.min(maxTop, Math.max(0, e.clientY - trackRect.top - grabOffsetY)) * scrollPerPx);
                    }
                    scrollbarDragRef.current = { grabOffsetY, scrollPerPx, trackTop: trackRect.top };
                    track.dataset.dragging = 'true';
                    track.setPointerCapture(e.pointerId);
                    e.preventDefault();
                },
                [setScrollerScrollTop]
            );
            const handleScrollbarPointerMove = useCallback(
                (e: ReactPointerEvent<HTMLDivElement>) => {
                    const drag = scrollbarDragRef.current;
                    if (!drag) return;
                    setScrollerScrollTop(Math.max(0, (e.clientY - drag.trackTop - drag.grabOffsetY) * drag.scrollPerPx));
                },
                [setScrollerScrollTop]
            );
            const handleScrollbarPointerUp = useCallback((e: ReactPointerEvent<HTMLDivElement>) => {
                if (!scrollbarDragRef.current) return;
                scrollbarDragRef.current = null;
                const track = scrollbarTrackRef.current;
                if (track) {
                    delete track.dataset.dragging;
                    if (track.hasPointerCapture(e.pointerId)) track.releasePointerCapture(e.pointerId);
                }
                // Releasing the thumb at the bottom is a deliberate return — re-engage.
                const scroller = scrollerElRef.current;
                if (scroller && !(scroller instanceof Window) && scroller.scrollHeight - scroller.scrollTop - scroller.clientHeight <= 4) {
                    pinDisengagedRef.current = false;
                }
            }, []);
            // The track overlays the scroller, so wheel over it would dead-zone —
            // forward the delta to the scroller.
            const handleScrollbarWheel = useCallback((e: ReactWheelEvent<HTMLDivElement>) => {
                const scroller = scrollerElRef.current;
                if (scroller && !(scroller instanceof Window)) scroller.scrollTop += e.deltaY;
            }, []);

            // Virtuoso's debounced at-bottom signal is the single source of truth.
            // Virtuoso can fire this synchronously during its own render/commit, so
            // defer the parent-notifying work (Chat setState + store notify) to a
            // microtask to avoid "setState while rendering a different component".
            const handleAtBottomStateChange = useCallback(
                (atBottom: boolean) => {
                    isAtBottomRef.current = atBottom;
                    // The bottom clamp of the timeline marker keys off this flag,
                    // and it settles after the last scroll event.
                    scheduleVisible();
                    queueMicrotask(() => {
                        const scrollTop = readScrollTop();
                        updateScrollMetrics({
                            scrollOffset: scrollTop,
                            scrollSize: 0,
                            viewportSize: 0,
                            isAtBottom: atBottom,
                            isScrolling: false,
                            isGenerating: isLoading,
                        });
                        onScroll?.(atBottom, scrollTop);
                    });
                },
                [onScroll, readScrollTop, isLoading, scheduleVisible]
            );

            // Native scroll listener on Virtuoso's scroller — feeds Chat's shadow
            // (scrollTop) which atBottomStateChange (edge-triggered) doesn't cover.
            // Keep the bottom pinned when scrollable content grows while the user
            // is following the stream. Virtuoso's followOutput only reacts to DATA
            // changes; the footer (typing/status indicators, approval cards)
            // mounting or growing — and Virtuoso's own ASYNC spacer-height updates
            // that fold the footer into scrollHeight a frame or two later — never
            // trigger it, so right after a submit the indicator row painted below
            // the fold and then visibly "jumped" into view once something else
            // re-pinned. Observing the scroller's CONTENT element catches every
            // total-height change at ResizeObserver timing (after layout, BEFORE
            // paint), so the pin lands in the same frame and the indicator appears
            // already at the bottom — no clipped first frame, no jump.
            const contentHeightRef = useRef(0);
            const contentObserverRef = useRef<ResizeObserver | null>(null);
            // USER INTENT gate for every pin mechanism below. Position alone
            // cannot distinguish "content grew under me" from "I am scrolling
            // up through the near-bottom zone": wheel ticks are 20–60px while
            // the at-bottom threshold is 120px, so a position-only pin snaps
            // the user back before they can ever escape the zone (reported as
            // "scrolling up during thinking keeps getting dragged back down").
            // Any upward gesture disengages pinning entirely; reaching the
            // bottom again (scroll-to-bottom button or manual) re-engages it.
            const pinDisengagedRef = useRef(false);
            const pinScrollerToBottom = useCallback(() => {
                if (pinDisengagedRef.current) return;
                const scroller = scrollerElRef.current;
                if (!scroller || scroller instanceof Window) return;
                scroller.scrollTo({ top: scroller.scrollHeight, behavior: 'auto' });
            }, []);
            // The gate is per thread: a thread always opens at the bottom, so it
            // must open pinned. Left over from the previous thread (the user had
            // scrolled up there), it silently stopped the new thread from
            // following its own streaming output.
            // Also re-pin once when a thread mounted on the single-message path
            // (which skips the initial bottom scroll, see initialTopMostItemIndex)
            // then receives its history in one batch: a cold switch into a running
            // turn can show the live message before the history fetch lands, and
            // Virtuoso would otherwise keep the top-of-list position — the thread
            // opened scrolled to the top.
            // History is told apart from the new-chat handshake's reply (one row
            // appended under the single user message) by the FIRST row changing:
            // history lands above the live message. A length-only `+2` test missed
            // a 1-user + 1-assistant thread (live reply, then a 2-row history).
            const entryRef = useRef<{ key?: string; length: number; firstId?: string; singleMount: boolean }>({ length: 0, singleMount: false });
            // Entering a thread, Virtuoso lands on the last message only after
            // several frames (initialTopMostItemIndex waits for measured sizes),
            // and rows keep changing height while they mount and re-measure
            // (markdown, code highlighting, images, tool cards, Virtuoso's own
            // measure-and-remount pass). Two failure modes, both ending on the
            // first message:
            // - The content observer's synchronous `scrollTo(scrollHeight)` raced
            //   Virtuoso: each jump remounted rows below the fold, scrollHeight
            //   swung by thousands of px, the browser's clamp of scrollTop read to
            //   Virtuoso as an UPWARD scroll, and its upward-scroll size
            //   compensation then scrollBy(-delta)'d on every re-measure — walking
            //   the view back to the top.
            // - Once the view was more than AT_BOTTOM_THRESHOLD_PX off the bottom,
            //   no guard recovered it (followOutput, the content observer and the
            //   corrector all require already being near the bottom), so a thread
            //   entered mid-stream stayed at the top while it streamed.
            // So for ENTRY_PIN_WINDOW_MS after entry the bottom is held
            // unconditionally (unless the user scrolls up), but only pinned once
            // heights have been quiet for ENTRY_PIN_SETTLE_MS (at most
            // ENTRY_PIN_MAX_WAIT_MS, so a streaming reply cannot starve it), plus
            // a final pin when the window closes. Not armed for a reference jump
            // (initialMessageId) or the single-message mount until its history lands.
            const entryPinUntilRef = useRef(0);
            const entrySettleTimerRef = useRef(0);
            const entryPendingSinceRef = useRef(0);
            const entryCloseTimerRef = useRef(0);
            useLayoutEffect(() => {
                const entry = entryRef.current;
                const length = messages.length;
                const firstId = messages[0]?.id;
                const armEntryPin = () => {
                    entryPinUntilRef.current = performance.now() + ENTRY_PIN_WINDOW_MS;
                    window.clearTimeout(entryCloseTimerRef.current);
                    entryCloseTimerRef.current = window.setTimeout(() => {
                        window.clearTimeout(entrySettleTimerRef.current);
                        entryPendingSinceRef.current = 0;
                        // Through Virtuoso, not a raw scrollTo: it targets the last
                        // row by index, so rows still re-measuring don't strand it.
                        if (!pinDisengagedRef.current) virtuosoRef.current?.scrollToIndex({ index: 'LAST', align: 'end' });
                    }, ENTRY_PIN_WINDOW_MS);
                };
                if (entry.key !== scrollKey || entry.length === 0) {
                    if (entry.key !== scrollKey) pinDisengagedRef.current = false;
                    entryPinUntilRef.current = 0;
                    window.clearTimeout(entryCloseTimerRef.current);
                    if (length > 1 && !initialMessageId) armEntryPin();
                    entryRef.current = { key: scrollKey, length, firstId, singleMount: length === 1 };
                    return;
                }
                if (entry.singleMount && length > entry.length && (firstId !== entry.firstId || length >= entry.length + 2) && !pinDisengagedRef.current) {
                    entry.singleMount = false;
                    virtuosoRef.current?.scrollToIndex({ index: 'LAST', align: 'end' });
                    if (!initialMessageId) armEntryPin();
                }
                entry.length = length;
                entry.firstId = firstId;
                // messages[0]?.id is read through `messages`; length + first id are the real triggers.
                // eslint-disable-next-line react-hooks/exhaustive-deps
            }, [scrollKey, messages.length, messages[0]?.id, initialMessageId]);
            // Expanding an activity segment is a reading gesture: treat it like an
            // upward wheel tick and disengage pinning, or the content observer
            // snaps the view to the bottom the moment the rail grows.
            // Once the rail has settled, a scroller that still sits at the end
            // (or never overflowed at all) has nothing to protect — re-engage,
            // or a short thread that fits the viewport stays unpinned forever
            // (no scroll event will ever come to re-arm it).
            useEffect(() => {
                let settle = 0;
                const onActivityToggle = () => {
                    pinDisengagedRef.current = true;
                    window.clearTimeout(settle);
                    settle = window.setTimeout(() => {
                        const scroller = scrollerElRef.current;
                        if (!scroller || scroller instanceof Window) return;
                        if (scroller.scrollHeight - scroller.scrollTop - scroller.clientHeight <= 4) pinDisengagedRef.current = false;
                    }, ACTIVITY_TOGGLE_SETTLE_MS);
                };
                window.addEventListener('alma-activity-toggle', onActivityToggle);
                return () => {
                    window.clearTimeout(settle);
                    window.removeEventListener('alma-activity-toggle', onActivityToggle);
                };
            }, []);
            // Timestamp of the user's last downward gesture (wheel down / scrollbar
            // drag) — reaching the bottom only re-engages pinning within a short
            // window after one of these, so programmatic pull-backs never re-arm
            // the machinery against the user.
            const lastDownwardIntentAtRef = useRef(0);
            const observeScrollerContent = useCallback(
                (scroller: HTMLElement | null) => {
                    contentObserverRef.current?.disconnect();
                    contentObserverRef.current = null;
                    contentHeightRef.current = 0;
                    window.clearTimeout(entrySettleTimerRef.current);
                    entryPendingSinceRef.current = 0;
                    if (!scroller) return;
                    // Virtuoso DOM: scroller > viewport (height:100%, NEVER resizes)
                    // > [item-list, footer-container]. The scrollable height is the
                    // sum of those two — observe both; the viewport/scroller
                    // themselves are useless as resize targets.
                    const attach = () => {
                        const itemList = scroller.querySelector('[data-testid="virtuoso-item-list"]');
                        if (!itemList) return false;
                        const targets: Element[] = [itemList];
                        for (const sibling of itemList.parentElement?.children ?? []) {
                            if (sibling !== itemList) targets.push(sibling);
                        }
                        const totalHeight = () => targets.reduce((sum, el) => sum + (el as HTMLElement).offsetHeight, 0);
                        contentHeightRef.current = totalHeight();
                        let prevClientHeight = scroller.clientHeight;
                        const observer = new ResizeObserver(() => {
                            refreshScrollGeometry();
                            const height = totalHeight();
                            const contentGrowth = height - contentHeightRef.current;
                            contentHeightRef.current = height;
                            // A shrinking viewport (composer grew taller, window got
                            // shorter) pushes the bottom of the content below the
                            // fold exactly like content growth does — fold it into
                            // the same decision.
                            const clientShrink = prevClientHeight - scroller.clientHeight;
                            prevClientHeight = scroller.clientHeight;
                            const effectiveGrowth = Math.max(0, contentGrowth) + Math.max(0, clientShrink);
                            // Thread entry: hold the bottom regardless of distance,
                            // but never pin mid-measure (see entryPinUntilRef). Any
                            // change counts, since rows re-measuring shrink as well
                            // as grow.
                            const now = performance.now();
                            if (now < entryPinUntilRef.current) {
                                if (contentGrowth !== 0 || clientShrink !== 0) {
                                    if (!entryPendingSinceRef.current) entryPendingSinceRef.current = now;
                                    const delay = Math.max(0, Math.min(ENTRY_PIN_SETTLE_MS, entryPendingSinceRef.current + ENTRY_PIN_MAX_WAIT_MS - now));
                                    window.clearTimeout(entrySettleTimerRef.current);
                                    entrySettleTimerRef.current = window.setTimeout(() => {
                                        entryPendingSinceRef.current = 0;
                                        pinScrollerToBottom();
                                    }, delay);
                                }
                                return;
                            }
                            if (effectiveGrowth <= 0) return;
                            // Distance-based decision, computed synchronously right
                            // here: was the view at/near the bottom BEFORE this
                            // growth? Deliberately NOT isAtBottomRef — Virtuoso's
                            // atBottom signal is async/debounced, reads false during
                            // the mount dance, and flips false whenever the footer
                            // stack alone exceeds the threshold — all of which
                            // wedged the pin exactly when it was needed most.
                            const gapBefore = scroller.scrollHeight - scroller.scrollTop - scroller.clientHeight - effectiveGrowth;
                            if (gapBefore <= AT_BOTTOM_THRESHOLD_PX) {
                                pinScrollerToBottom();
                            }
                        });
                        for (const el of targets) observer.observe(el);
                        observer.observe(scroller);
                        contentObserverRef.current = observer;
                        return true;
                    };
                    // The inner nodes usually exist by ref time; if not, retry on
                    // the next frame (still before anything user-visible streams).
                    if (!attach()) requestAnimationFrame(() => void attach());
                },
                [pinScrollerToBottom, refreshScrollGeometry]
            );
            useEffect(
                () => () => {
                    contentObserverRef.current?.disconnect();
                    window.clearTimeout(entrySettleTimerRef.current);
                    window.clearTimeout(entryCloseTimerRef.current);
                },
                []
            );

            // Belt-and-suspenders for the loading/streaming phase: whatever the
            // cause (paths the observers can't see — style/transform reflows,
            // late Virtuoso spacer settles, ...), if the view has drifted a small
            // distance off the bottom while a turn is in flight, snap it back on
            // the next frame. Bounded by the at-bottom threshold so a user who
            // deliberately scrolled up is never fought, and a 4px deadband avoids
            // pin churn.
            //
            // Throttled to PIN_CORRECTOR_INTERVAL_MS: reading scrollHeight/scrollTop
            // forces a synchronous layout, and doing that on EVERY animation frame
            // (right after each React commit, before the frame's own layout) was
            // the single most expensive app-side function while streaming — ~8% of
            // the main thread at 120 Hz. A quarter-second cadence still catches
            // any drift long before a user could notice it.
            useEffect(() => {
                if (!isFollowingGeneratedContent) return;
                let raf = 0;
                let lastCheck = 0;
                const tick = (ts: number) => {
                    raf = requestAnimationFrame(tick);
                    if (ts - lastCheck < PIN_CORRECTOR_INTERVAL_MS) return;
                    lastCheck = ts;
                    const scroller = scrollerElRef.current;
                    if (!pinDisengagedRef.current && performance.now() >= entryPinUntilRef.current && scroller && !(scroller instanceof Window)) {
                        const gap = scroller.scrollHeight - scroller.scrollTop - scroller.clientHeight;
                        if (gap > 4 && gap <= AT_BOTTOM_THRESHOLD_PX) {
                            scroller.scrollTo({ top: scroller.scrollHeight, behavior: 'auto' });
                        }
                    }
                };
                raf = requestAnimationFrame(tick);
                return () => cancelAnimationFrame(raf);
            }, [isFollowingGeneratedContent]);

            const handleScrollerRef = useCallback(
                (el: HTMLElement | Window | null) => {
                    // Guard: only react when the node actually changed. Virtuoso may
                    // invoke scrollerRef repeatedly with the same element; bumping
                    // state unconditionally here would form a render loop
                    // (setState → render → scrollerRef → setState …) that starves
                    // the list of ever rendering its rows.
                    if (scrollerElRef.current === el) return;
                    scrollerElRef.current = el;
                    observeScrollerContent(el instanceof Window ? null : el);
                    // Re-run the listener effect below for the NEW node. Without
                    // this, a transient empty-messages render (thread switch)
                    // made that effect fire while the ref was still null — it
                    // bailed, its deps never changed again, and the wheel/scroll
                    // listeners were never attached for the whole session: user
                    // scroll intent went undetected while the (ref-reading) pin
                    // machinery kept dragging the view to the bottom.
                    setScrollerEpoch(e => e + 1);
                },
                [observeScrollerContent]
            );
            const [scrollerEpoch, setScrollerEpoch] = useState(0);
            useEffect(() => {
                const el = scrollerElRef.current;
                if (!el || el instanceof Window) return;
                let raf = 0;
                const onNativeScroll = () => {
                    // Re-engage pinning only when the user DELIBERATELY returned to
                    // the bottom (a recent downward wheel landing there). A bare
                    // "gap ≤ 4" check also matched PROGRAMMATIC pull-backs, which
                    // reset the gate and made the pin machinery self-sustaining:
                    // wheel up → some writer pulls back → gate resets → repeat —
                    // the user could never escape.
                    const geom = scrollGeometryRef.current;
                    if (
                        pinDisengagedRef.current &&
                        geom.scrollHeight - el.scrollTop - geom.clientHeight <= 4 &&
                        performance.now() - lastDownwardIntentAtRef.current < 300
                    ) {
                        pinDisengagedRef.current = false;
                    }
                    updateScrollbarGeometry();
                    showScrollbar();
                    // Snap the smoothed thumb to the exact position once scrolling
                    // settles, so the low-pass leaves no residual offset at rest.
                    if (scrollbarSettleTimerRef.current) clearTimeout(scrollbarSettleTimerRef.current);
                    scrollbarSettleTimerRef.current = setTimeout(() => updateScrollbarGeometry(true), 90);
                    scheduleVisible();
                    if (!onScroll) return;
                    if (raf) return;
                    raf = requestAnimationFrame(() => {
                        raf = 0;
                        onScroll(isAtBottomRef.current, el.scrollTop);
                    });
                };
                el.addEventListener('scroll', onNativeScroll, { passive: true });
                // Any upward wheel gesture is explicit "let me read back" intent —
                // disengage every pin mechanism until the user returns to bottom.
                // Downward wheels stamp a timestamp so onNativeScroll can tell a
                // user-driven return-to-bottom from a programmatic one.
                const onWheelIntent = (e: WheelEvent) => {
                    if (e.deltaY < 0) pinDisengagedRef.current = true;
                    else if (e.deltaY > 0) lastDownwardIntentAtRef.current = performance.now();
                };
                el.addEventListener('wheel', onWheelIntent, { passive: true });
                // Content growth (streaming) / width resize changes the geometry
                // without a scroll — invalidate the cached track height and re-sync.
                let ro: ResizeObserver | null = null;
                if (typeof ResizeObserver !== 'undefined') {
                    ro = new ResizeObserver(() => {
                        scrollbarTrackHeightRef.current = 0;
                        refreshScrollGeometry();
                        updateScrollbarGeometry();
                    });
                    ro.observe(el);
                }
                refreshScrollGeometry();
                updateScrollbarGeometry();
                return () => {
                    el.removeEventListener('wheel', onWheelIntent);
                    el.removeEventListener('scroll', onNativeScroll);
                    if (raf) cancelAnimationFrame(raf);
                    ro?.disconnect();
                };
                // eslint-disable-next-line react-hooks/exhaustive-deps
            }, [onScroll, scrollKey, updateScrollbarGeometry, showScrollbar, scrollerEpoch, scheduleVisible]);

            useEffect(
                () => () => {
                    if (scrollbarHideTimerRef.current) clearTimeout(scrollbarHideTimerRef.current);
                    if (scrollbarSettleTimerRef.current) clearTimeout(scrollbarSettleTimerRef.current);
                },
                []
            );

            // Rows mounting/unmounting (and new messages arriving) move the reading
            // line's target without a scroll event; recompute then too.
            const handleRangeChanged = useCallback(() => scheduleVisible(), [scheduleVisible]);

            // NOTE: there is deliberately no per-delta "scroll to LAST" effect here.
            // Content growth of the streaming message is pinned by the content
            // ResizeObserver above at layout time (free — layout already happened),
            // and the throttled corrector below catches anything else. The old
            // per-delta effect read scrollHeight inside a passive effect right after
            // every commit, which forced a full synchronous layout ~25×/s while
            // streaming (~10% of the main thread in profiles).

            // Initial scroll settles synchronously via initialTopMostItemIndex, so
            // reveal the content on the next frame (no visible scroll jump).
            useEffect(() => {
                const raf = requestAnimationFrame(() => onInitialScrollComplete?.());
                return () => cancelAnimationFrame(raf);
                // eslint-disable-next-line react-hooks/exhaustive-deps
            }, [scrollKey]);

            useImperativeHandle(
                ref,
                () => ({
                    scrollToBottom: (immediate = false) => {
                        if (messages.length === 0) return;
                        // Explicit "take me to the bottom" (scroll-to-bottom button,
                        // submit) — re-engage the pin machinery.
                        pinDisengagedRef.current = false;
                        virtuosoRef.current?.scrollToIndex({ index: 'LAST', align: 'end', behavior: immediate ? 'auto' : 'smooth' });
                        isAtBottomRef.current = true;
                    },
                    scrollToMessage: (messageId: string) => {
                        const index = messageIndexMap.get(messageId);
                        if (index === undefined) return;
                        // A source/timeline jump is the same reading intent as
                        // scrolling up. Disable the internal pin too, not only
                        // Chat's follow-bottom state, or late measurements and
                        // data refreshes can pull the reader back to the end.
                        pinDisengagedRef.current = true;
                        virtuosoRef.current?.scrollToIndex({ index, align: 'start', behavior: 'smooth' });
                        isAtBottomRef.current = false;
                        onVisibleMessageChange?.(messageId);
                    },
                    scrollToOffset: (offset: number) => {
                        virtuosoRef.current?.scrollTo({ top: offset });
                    },
                    isAtBottom: () => isAtBottomRef.current,
                    isScrolledToEnd: () => {
                        const scroller = scrollerElRef.current;
                        if (!scroller || scroller instanceof Window) return true;
                        return scroller.scrollHeight - scroller.scrollTop - scroller.clientHeight <= 4;
                    },
                }),
                [messageIndexMap, messages.length, onVisibleMessageChange]
            );

            // The live tail is the last row that is not a compaction indicator. An
            // auto-compaction during a running turn appends its indicator after
            // the reply that is still generating; judging "last" by raw position
            // made that reply stop streaming (and show its end-of-turn file
            // cards) while the turn went on.
            // A message inserted into the running turn (steer) is passed over too,
            // so the reply that is still streaming stays live (see liveTail.ts).
            const liveTailIndex = useMemo(() => findLiveTailIndex(messages, isLoading), [messages, isLoading]);
            // The running turn starts at the last user message that opened it;
            // deleting anything before it must not stop the reply that is still
            // generating.
            const liveTurnStartIndex = useMemo(() => findLiveTurnStartIndex(messages, isLoading), [messages, isLoading]);
            // Per-row height estimates for this Virtuoso mount (keyed by scrollKey).
            // Virtuoso only reads them while its size tree is still empty, so they
            // are computed once per mount and the same array is kept across
            // streaming re-renders. See messageHeightEstimate.ts for why the
            // default first-item probe made long threads freeze on entry.
            const heightEstimatesRef = useRef<{ key: string | undefined; estimates: number[] } | null>(null);
            let heightEstimates: number[] | undefined;
            if (messages.length > 1) {
                let entry = heightEstimatesRef.current;
                if (entry === null || entry.key !== scrollKey) {
                    entry = { key: scrollKey, estimates: estimateMessageHeights(messages) };
                    heightEstimatesRef.current = entry;
                }
                heightEstimates = entry.estimates;
            }
            const itemContent = useCallback(
                (index: number, message: ChatMessage) => {
                    const isLastMessage = index === liveTailIndex;
                    const isLastAssistant = isLastMessage && message.message.role === 'assistant';
                    const showAutoTools = isLastAssistant && toolAnalysisSelectedTools.length > 0;
                    const showAutoSkills = isLastAssistant && skillAnalysisSelectedSkills.length > 0;
                    const showRetrievedMemories = isLastAssistant && retrievedMemories.length > 0;
                    const nextAssistantMessage = message.message.role === 'user' ? nextAssistantByUserId.get(message.id) : undefined;
                    // Only the last assistant card cares about isLoading (streaming
                    // cursor + smooth-stream); pass false to the rest so memo() bails.
                    const messageIsLoading = isLastAssistant ? isLoading : false;

                    // Row gutter: 24px on the left past the column's own pl-3, and
                    // 39px on the right (15px keeps right-aligned user cards clear of
                    // the scrollbar, plus the same 24px) — the reading column needs
                    // breathing room from the sidebar divider and the rail. The
                    // inset lives on each row so the scrollbar stays at the edge.
                    return (
                        <div data-message-id={message.id} className={cn('pb-2', CHAT_ROW_GUTTER)}>
                            <MessageTimeBoundary message={message} previous={messages[index - 1]} />
                            <MessageRenderBoundary message={message}>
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
                                    subagentMessages={subagentMessagesByOwner.get(message.id)}
                                    isDeleting={Boolean(deletingMessageIds?.has(message.id))}
                                    isInLiveTurn={isLoading && index >= liveTurnStartIndex}
                                    onEditRequest={onEditRequest}
                                    onBranchRequest={onBranchRequest}
                                    onRetryStart={onRetryStart}
                                    onRollbackRequest={onRollbackRequest}
                                />
                            </MessageRenderBoundary>
                        </div>
                    );
                },
                [
                    liveTailIndex,
                    liveTurnStartIndex,
                    messages,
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
                    skillExtractionByMessageId,
                    onViewExtractedSkill,
                    subagentMessagesByOwner,
                    deletingMessageIds,
                    onEditRequest,
                    onBranchRequest,
                    onRetryStart,
                    onRollbackRequest,
                ]
            );

            // Stable per-item key. User messages key by depth so the optimistic and
            // real message share a key (props update instead of remount → the CSS
            // entry animation plays once).
            const computeItemKey = useCallback((_index: number, message: ChatMessage) => {
                return message.message.role === 'user' && message.metadata?.depth != null
                    ? `user-d${message.metadata.depth}`
                    : message.metadata?.slotId || message.id;
            }, []);

            // Stick to bottom when new content arrives AND the user was already at
            // the bottom; if they've scrolled up, don't yank them back. Use instant
            // ('auto') scrolling while generating — a smooth animation can't keep up
            // with fast token streaming and falls behind, disengaging the follow.
            const followOutput = useCallback(
                (atBottom: boolean) =>
                    atBottom && !pinDisengagedRef.current ? (isFollowingGeneratedContent ? ('auto' as const) : ('smooth' as const)) : false,
                [isFollowingGeneratedContent]
            );

            const Footer = useCallback(() => (footerContent ? <div className={cn('pb-2', CHAT_ROW_GUTTER)}>{footerContent}</div> : null), [footerContent]);

            if (messages.length === 0) {
                return footerContent ? <div className={className}>{footerContent}</div> : null;
            }

            return (
                <div style={{ height: '100%', position: 'relative' }}>
                    <Virtuoso
                        // Remount per thread so initialTopMostItemIndex re-applies and
                        // the new thread opens scrolled to the bottom.
                        key={scrollKey}
                        ref={virtuosoRef}
                        className={cn('chat-scroll-area', className)}
                        style={{ height: '100%' }}
                        data={messages}
                        computeItemKey={computeItemKey}
                        itemContent={itemContent}
                        followOutput={followOutput}
                        atBottomThreshold={AT_BOTTOM_THRESHOLD_PX}
                        atBottomStateChange={handleAtBottomStateChange}
                        rangeChanged={handleRangeChanged}
                        scrollerRef={handleScrollerRef}
                        // Single-message mounts (the new-chat handshake) skip the
                        // initial-location scroll and render the row synchronously
                        // (SSR path). Virtuoso's normal mount otherwise runs a
                        // measure dance that unmounts and remounts the rows a few
                        // frames later — invisible behind the thread-switch fade,
                        // but the handshake keeps content visible to show the
                        // composer→thread slide, so the just-landed user message
                        // visibly blinked out and back (PM: new-chat message
                        // flicker). Scrolling to the end is a no-op for one message,
                        // so nothing is lost by skipping it.
                        initialTopMostItemIndex={
                            messages.length === 1
                                ? undefined
                                : referenceInitialLocation(
                                      messages.map(message => message.id),
                                      initialMessageId
                                  )
                        }
                        initialItemCount={messages.length === 1 ? 1 : undefined}
                        heightEstimates={heightEstimates}
                        increaseViewportBy={OVERSCAN_PX}
                        components={{ Footer }}
                    />
                    {/* Overlay scrollbar (native one is hidden via CSS). Synced to the
                        scroller in the scroll/resize effect above; DOM-only, no state. */}
                    <div
                        ref={scrollbarTrackRef}
                        className="chat-overlay-scrollbar"
                        data-visible="false"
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
