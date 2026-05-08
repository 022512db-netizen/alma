import { memo, forwardRef, useRef, useImperativeHandle, useCallback, useEffect, useState, ReactNode, useLayoutEffect } from 'react';
import { VList, type VListHandle } from 'virtua';
import { FileUIPart } from 'ai';
import { ChatMessageCard } from './ChatMessageCard';
import type { ChatMessage, RetrievedMemory, SkillExtractionStage, ExtractedSkillInfo } from '@/types/chat';
import type { SubagentMessage } from '@/types/streaming';
import type { ExtendedToolSelectionMode } from '@/constants/tools';
import type { ReasoningEffort } from '@/components/ReasoningEffortAction';
import { logScrollEvent, updateScrollMetrics } from '@/lib/scrollDebugLog';
import { useStreamDebugInfo } from '@/lib/streamDebugStore';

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
            const [isAtBottom, setIsAtBottom] = useState(true);
            const messageIndexMap = useRef<Map<string, number>>(new Map());
            const isAtBottomRef = useRef(true);
            const lastScrollKeyRef = useRef<string | undefined>(undefined);
            const hasInitialScrolledRef = useRef(false);
            const [isScrolling, setIsScrolling] = useState(false);
            const scrollEndTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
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
            const autoFollowScrollUntilRef = useRef(0);
            const recentUserScrollInputUntilRef = useRef(0);
            const userAutoFollowPauseUntilRef = useRef(0);
            const streamDebug = useStreamDebugInfo();
            const isFollowingGeneratedContent = isLoading || streamDebug.phase === 'flushing';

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
                    isAtBottomRef.current = true;
                    setIsAtBottom(true);
                    prevOffsetRef.current = 0;
                    prevScrollSizeRef.current = 0;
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

                const revealOnce = () => {
                    if (hasInitialScrolledRef.current) return;
                    hasInitialScrolledRef.current = true;
                    onInitialScrollComplete?.();
                };

                const pinToBottom = () => {
                    const vlist = virtuaRef.current;
                    if (!vlist) return false;
                    autoFollowScrollUntilRef.current = performance.now() + AUTO_FOLLOW_SCROLL_GUARD_MS;
                    // Prefer scrollToIndex(last, align:'end') over scrollTo(scrollSize): virtua iterates
                    // measure-and-scroll until the last item is actually aligned to the viewport bottom,
                    // which is robust against estimated→real height discrepancies during initial mount.
                    if (messages.length > 0) {
                        vlist.scrollToIndex(messages.length - 1, { align: 'end' });
                    } else {
                        vlist.scrollTo(vlist.scrollSize);
                    }
                    const settledSize = vlist.scrollSize;
                    prevOffsetRef.current = settledSize;
                    prevScrollSizeRef.current = settledSize;
                    return true;
                };

                const followBottomForSettlingContent = (framesLeft: number, lastSize: number) => {
                    if (!isCurrentRun() || framesLeft <= 0) return;
                    schedule(() => {
                        const vlist = virtuaRef.current;
                        if (!vlist || !isAtBottomRef.current || isPointerDownRef.current || isWheelScrollingRef.current) return;
                        const nextSize = vlist.scrollSize;
                        if (nextSize !== lastSize) {
                            autoFollowScrollUntilRef.current = performance.now() + AUTO_FOLLOW_SCROLL_GUARD_MS;
                            if (messages.length > 0) {
                                vlist.scrollToIndex(messages.length - 1, { align: 'end' });
                            } else {
                                vlist.scrollTo(nextSize);
                            }
                            const settledSize = vlist.scrollSize;
                            prevOffsetRef.current = settledSize;
                            prevScrollSizeRef.current = settledSize;
                        }
                        followBottomForSettlingContent(framesLeft - 1, vlist.scrollSize);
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
                        pinToBottom();
                        revealOnce();
                        followBottomForSettlingContent(18, scrollSize);
                    } else if (attempts < maxAttempts) {
                        schedule(attemptScroll);
                    } else {
                        pinToBottom();
                        revealOnce();
                    }
                };

                schedule(attemptScroll);
                return clearInitialScrollWork;
            }, [scrollKey, messages.length, onInitialScrollComplete, clearInitialScrollWork]);

            // Build message index map for quick lookup
            useEffect(() => {
                const map = new Map<string, number>();
                messages.forEach((msg, index) => {
                    map.set(msg.id, index);
                });
                messageIndexMap.current = map;
            }, [messages]);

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
            const SETTLE_AFTER_FOLLOW_MS = 600;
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
                    if (wheelScrollTimerRef.current) {
                        clearTimeout(wheelScrollTimerRef.current);
                    }
                    clearInitialScrollWork();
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
                            vlist.scrollTo(vlist.scrollSize);
                        } else {
                            vlist.scrollToIndex(messages.length - 1, {
                                align: 'end',
                                smooth: true,
                            });
                            // After smooth scroll to last message, ensure footer is also visible
                            requestAnimationFrame(() => {
                                const v = virtuaRef.current;
                                if (v && v.scrollSize - v.scrollOffset - v.viewportSize > AT_BOTTOM_ENTER_THRESHOLD) {
                                    v.scrollTo(v.scrollSize);
                                }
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
                [messages.length, onVisibleMessageChange]
            );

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
                    const isAutoFollowScroll =
                        now < autoFollowScrollUntilRef.current &&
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

                    // Track scrolling state with debounce (matches LobeHub's 150ms timer)
                    setIsScrolling(true);
                    if (scrollEndTimerRef.current) {
                        clearTimeout(scrollEndTimerRef.current);
                    }
                    scrollEndTimerRef.current = setTimeout(() => {
                        setIsScrolling(false);
                    }, 150);

                    // Track visible message for timeline (at ~25% of viewport)
                    if (onVisibleMessageChange && messages.length > 0) {
                        // Use findItemIndex to find the item at 25% of viewport
                        const targetOffset = offset + viewportSize * 0.25;
                        const index = virtualList.findItemIndex(targetOffset);

                        if (index >= 0 && index < messages.length) {
                            const visibleMessage = messages[index];
                            if (visibleMessage) {
                                onVisibleMessageChange(visibleMessage.id);
                            }
                        }
                    }
                },
                [onScroll, onVisibleMessageChange, messages, isLoading]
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

                    // Pre-compute nextAssistantMessage for user messages
                    let nextAssistantMessage: ChatMessage | undefined;
                    if (message.message.role === 'user') {
                        for (let i = index + 1; i < messages.length; i++) {
                            const candidate = messages[i];
                            if (candidate.message.role === 'user') break;
                            if (candidate.message.role === 'assistant') {
                                nextAssistantMessage = candidate;
                                break;
                            }
                        }
                    }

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

                    return (
                        <div key={stableKey} data-message-id={message.id} className="pb-2">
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
                        </div>
                    );
                },
                [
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
                ]
            );

            if (messages.length === 0) {
                return footerContent ? <div className={className}>{footerContent}</div> : null;
            }

            return (
                <div
                    style={{ height: '100%' }}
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
                        className={className}
                        style={{ height: '100%' }}
                        onScroll={handleScroll}
                        onScrollEnd={handleScrollEnd}
                        // Pre-render content for smooth scrolling (in pixels)
                        bufferSize={typeof window !== 'undefined' ? window.innerHeight : 800}
                    >
                        {messages.map((message, index) => renderMessage(message, index))}
                        {/* AutoScroll is a separate VList child placed after all messages.
                            VList's virtualization ensures it only mounts when the bottom
                            region is within the buffer zone — matching LobeHub's pattern
                            of placing <AutoScroll /> inside the last VList item. */}
                        {messages.length > 0 && (
                            <AutoScroll
                                key="__autoscroll__"
                                atBottom={isAtBottom}
                                isAtBottomRef={isAtBottomRef}
                                isScrolling={isScrolling}
                                isGenerating={isFollowingGeneratedContent}
                                scrollToBottom={autoScrollToBottom}
                                messagesLength={messages.length}
                                lastMessageContentLength={lastMessageContentLength}
                            />
                        )}
                        {/* Footer content rendered as part of the virtualized list */}
                        {footerContent && (
                            <div key="__footer__" className="pb-2">
                                {footerContent}
                            </div>
                        )}
                    </VList>
                </div>
            );
        }
    )
);

VirtualizedMessageList.displayName = 'VirtualizedMessageList';
