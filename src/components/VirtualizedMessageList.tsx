import { memo, forwardRef, useRef, useImperativeHandle, useCallback, useEffect, useState, ReactNode, useLayoutEffect } from 'react';
import { VList, VListHandle } from 'virtua';
import { FileUIPart } from 'ai';
import { ChatMessageCard } from './ChatMessageCard';
import type { ChatMessage, RetrievedMemory } from '@/types/chat';
import type { SubagentMessage } from '@/types/streaming';
import type { ExtendedToolSelectionMode } from '@/constants/tools';
import type { ReasoningEffort } from '@/components/ReasoningEffortAction';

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
    /** Get whether the list is currently scrolled near the bottom */
    isAtBottom: () => boolean;
}

// Threshold for considering the user is "at bottom"
const AT_BOTTOM_THRESHOLD = 50;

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
            const vlistElementRef = useRef<HTMLDivElement>(null);
            const [isAtBottom, setIsAtBottom] = useState(true);
            const prevMessagesLengthRef = useRef(messages.length);
            const messageIndexMap = useRef<Map<string, number>>(new Map());
            const isAtBottomRef = useRef(true);
            const autoScrollSuspendedRef = useRef(false);
            // Track whether the user is actively scrolling via wheel/touch
            // This distinguishes real user scrolls from programmatic scrolls
            // (e.g., virtua's internal $fixScrollJump that adjusts scrollTop)
            const userScrollingRef = useRef(false);
            const lastUserScrollOffsetRef = useRef<number | null>(null);
            const lastScrollKeyRef = useRef<string | undefined>(undefined);
            const hasInitialScrolledRef = useRef(false);
            // Ref to avoid stale isLoading closures in event handlers
            const isLoadingRef = useRef(isLoading);
            isLoadingRef.current = isLoading;
            // Timer ref for wheel handler (needed for callback ref cleanup)
            const wheelTimerRef = useRef<ReturnType<typeof setTimeout>>();

            // Keep ref in sync with state
            useEffect(() => {
                isAtBottomRef.current = isAtBottom;
            }, [isAtBottom]);

            // Handle initial scroll to bottom when thread loads
            // Note: We check scrollKey change inside the effect to ensure proper timing
            useLayoutEffect(() => {
                // Reset hasInitialScrolledRef when scrollKey changes
                if (scrollKey !== lastScrollKeyRef.current) {
                    lastScrollKeyRef.current = scrollKey;
                    hasInitialScrolledRef.current = false;
                    autoScrollSuspendedRef.current = false;
                    lastUserScrollOffsetRef.current = null;
                }

                if (hasInitialScrolledRef.current || messages.length === 0) {
                    return;
                }

                // Use multiple attempts to ensure VList is ready
                let attempts = 0;
                const maxAttempts = 30;
                let lastScrollSize = 0;
                let stableCount = 0;

                const attemptScroll = () => {
                    attempts++;
                    const vlist = virtuaRef.current;
                    const scrollSize = vlist?.scrollSize ?? 0;
                    const viewportSize = vlist?.viewportSize ?? 0;

                    // Check if scrollSize has stabilized (same value for 3 consecutive frames)
                    if (scrollSize === lastScrollSize && scrollSize > 0) {
                        stableCount++;
                    } else {
                        stableCount = 0;
                        lastScrollSize = scrollSize;
                    }

                    // Scroll when either: 1) scrollSize is stable for 3 frames, or 2) we've waited long enough and have some content
                    const shouldScroll = stableCount >= 3 || (attempts >= 15 && scrollSize > viewportSize);

                    if (vlist && scrollSize > 0 && shouldScroll) {
                        vlist.scrollTo(scrollSize);
                        hasInitialScrolledRef.current = true;
                        setIsAtBottom(true);

                        // Wait for scroll position to stabilize before showing content
                        // This prevents users from seeing the scroll animation
                        let checkAttempts = 0;
                        const maxCheckAttempts = 20; // Max 1000ms wait for complex content
                        let lastCheckedScrollSize = scrollSize;
                        let stableChecks = 0;

                        const waitAndShow = () => {
                            checkAttempts++;
                            const currentScrollSize = vlist.scrollSize;
                            const currentOffset = vlist.scrollOffset;
                            const expectedOffset = currentScrollSize - vlist.viewportSize;
                            const isAtBottom = Math.abs(currentOffset - expectedOffset) < 50;

                            // Check if scrollSize has stabilized
                            if (currentScrollSize === lastCheckedScrollSize) {
                                stableChecks++;
                            } else {
                                // scrollSize changed - scroll to new bottom
                                vlist.scrollTo(currentScrollSize);
                                stableChecks = 0;
                                lastCheckedScrollSize = currentScrollSize;
                            }

                            // Show content when: stable for 3 checks AND at bottom, OR max attempts reached
                            if ((stableChecks >= 3 && isAtBottom) || checkAttempts >= maxCheckAttempts) {
                                // Final correction if needed
                                if (!isAtBottom) {
                                    vlist.scrollTo(vlist.scrollSize);
                                    // Wait for final scroll to take effect
                                    setTimeout(() => onInitialScrollComplete?.(), 50);
                                } else {
                                    onInitialScrollComplete?.();
                                }
                            } else {
                                setTimeout(waitAndShow, 50);
                            }
                        };

                        // Start checking after a brief delay for scroll to take effect
                        setTimeout(waitAndShow, 50);
                    } else if (attempts < maxAttempts) {
                        requestAnimationFrame(attemptScroll);
                    } else {
                        // Fallback: try to scroll anyway and mark as complete
                        if (vlist && scrollSize > 0) {
                            vlist.scrollTo(scrollSize);
                        }
                        hasInitialScrolledRef.current = true;
                        onInitialScrollComplete?.();
                    }
                };

                requestAnimationFrame(attemptScroll);
            }, [scrollKey, messages.length, onInitialScrollComplete]);

            // Ensure streaming auto-scroll isn't "stuck" disabled between generations
            useEffect(() => {
                if (!isLoading) {
                    autoScrollSuspendedRef.current = false;
                }
            }, [isLoading]);

            // Track real user scroll gestures (wheel/touch) to distinguish from
            // programmatic scroll adjustments (e.g., virtua's $fixScrollJump).
            // This prevents false "scroll-up" detection that causes message jitter.
            //
            // IMPORTANT: When the user scrolls UP during streaming, we set
            // autoScrollSuspendedRef directly from the wheel/touch handler — not
            // from handleScroll.  This is critical because:
            //   1. Wheel events fire BEFORE rAF callbacks in the browser event loop,
            //      so the rAF auto-scroll loop will see the suspended flag immediately.
            //   2. handleScroll fires AFTER rAF (scroll events are dispatched after
            //      layout), so relying on it alone leaves a one-frame window where
            //      the rAF loop can call scrollTo() and yank the user back to the
            //      bottom — which is the root cause of the jitter.
            //
            // Uses isLoadingRef (not closure isLoading) to avoid stale closure issues
            // when the effect doesn't re-run between isLoading changes and element
            // mount timing.
            useEffect(() => {
                const el = vlistElementRef.current;
                if (!el) return;

                const onWheel = (e: WheelEvent) => {
                    userScrollingRef.current = true;
                    clearTimeout(wheelTimerRef.current);
                    wheelTimerRef.current = setTimeout(() => {
                        userScrollingRef.current = false;
                    }, 200);

                    // Immediately suspend auto-scroll when user scrolls up during
                    // streaming.  Uses ref to always read current isLoading value,
                    // avoiding stale closure issues.
                    if (e.deltaY < 0 && isLoadingRef.current) {
                        autoScrollSuspendedRef.current = true;
                    }
                };

                const onTouchStart = () => {
                    userScrollingRef.current = true;
                };

                const onTouchEnd = () => {
                    // Keep the flag a bit longer for momentum scrolling
                    setTimeout(() => {
                        userScrollingRef.current = false;
                    }, 300);
                };

                el.addEventListener('wheel', onWheel, { passive: true });
                el.addEventListener('touchstart', onTouchStart, { passive: true });
                el.addEventListener('touchend', onTouchEnd, { passive: true });

                return () => {
                    clearTimeout(wheelTimerRef.current);
                    el.removeEventListener('wheel', onWheel);
                    el.removeEventListener('touchstart', onTouchStart);
                    el.removeEventListener('touchend', onTouchEnd);
                };
            }, [isLoading]);

            // Build message index map for quick lookup
            useEffect(() => {
                const map = new Map<string, number>();
                messages.forEach((msg, index) => {
                    map.set(msg.id, index);
                });
                messageIndexMap.current = map;
            }, [messages]);

            // Auto-scroll to bottom when new messages arrive
            useEffect(() => {
                const prevLength = prevMessagesLengthRef.current;
                const currentLength = messages.length;
                prevMessagesLengthRef.current = currentLength;

                // If messages were added and we were at bottom, scroll to bottom.
                // Also respect autoScrollSuspended — if the user scrolled up during
                // streaming, don't yank them back down when new messages arrive.
                if (currentLength > prevLength && isAtBottomRef.current && !autoScrollSuspendedRef.current) {
                    requestAnimationFrame(() => {
                        virtuaRef.current?.scrollToIndex(currentLength - 1, { align: 'end', smooth: false });
                    });
                }
            }, [messages.length]);

            // Auto-scroll during streaming when content height changes
            // This handles the case where the last message content grows during generation
            // and when new footer content (e.g., permission requests) appears
            useEffect(() => {
                if (!isLoading || !isAtBottomRef.current) return;

                let animationFrameId: number;

                // Track the last scrollSize we programmatically scrolled to.
                // Used for defensive scroll-up detection: if the actual offset
                // is significantly less than where we last scrolled, something
                // (likely the user) moved the scroll position backward.
                let lastScrolledToSize = 0;

                const checkAndScroll = () => {
                    const vlist = virtuaRef.current;
                    if (!vlist) {
                        animationFrameId = requestAnimationFrame(checkAndScroll);
                        return;
                    }

                    // If the user intentionally scrolled away, stop auto-scrolling
                    // entirely.  Let VList handle its own layout naturally (including
                    // $fixScrollJump for viewport stability).  Do NOT call
                    // vlist.scrollTo() here — doing so triggers Virtua's async scroll
                    // loop which fights user gestures and can freeze scrolling.
                    if (autoScrollSuspendedRef.current) {
                        animationFrameId = requestAnimationFrame(checkAndScroll);
                        return;
                    }

                    // If the user is actively scrolling (wheel/touch), don't fight it.
                    // Wait for the gesture to end — handleScroll will set
                    // autoScrollSuspendedRef if needed.
                    if (userScrollingRef.current) {
                        animationFrameId = requestAnimationFrame(checkAndScroll);
                        return;
                    }

                    const currentScrollSize = vlist.scrollSize;
                    const viewportSize = vlist.viewportSize;
                    const currentScrollOffset = vlist.scrollOffset;
                    const distanceFromBottom = currentScrollSize - currentScrollOffset - viewportSize;

                    // Defensive: detect scroll-up that wasn't caught by the wheel
                    // handler (e.g., due to event timing or handler not being
                    // attached).  If scroll position moved significantly backward
                    // from our last programmatic target, treat it as user scroll.
                    if (lastScrolledToSize > 0) {
                        const maxOffset = Math.max(0, lastScrolledToSize - viewportSize);
                        if (maxOffset - currentScrollOffset > AT_BOTTOM_THRESHOLD) {
                            autoScrollSuspendedRef.current = true;
                            animationFrameId = requestAnimationFrame(checkAndScroll);
                            return;
                        }
                    }

                    // Scroll to bottom if not already there.
                    if (distanceFromBottom > 1) {
                        lastScrolledToSize = currentScrollSize;
                        vlist.scrollTo(currentScrollSize);
                    }

                    animationFrameId = requestAnimationFrame(checkAndScroll);
                };

                animationFrameId = requestAnimationFrame(checkAndScroll);

                return () => {
                    cancelAnimationFrame(animationFrameId);
                };
            }, [isLoading]);

            // Expose imperative methods
            useImperativeHandle(
                ref,
                () => ({
                    scrollToBottom: (immediate = false) => {
                        if (messages.length === 0) return;
                        autoScrollSuspendedRef.current = false;
                        virtuaRef.current?.scrollToIndex(messages.length - 1, {
                            align: 'end',
                            smooth: !immediate,
                        });
                        isAtBottomRef.current = true;
                        setIsAtBottom(true);
                    },
                    scrollToMessage: (messageId: string) => {
                        const index = messageIndexMap.current.get(messageId);
                        if (index !== undefined) {
                            autoScrollSuspendedRef.current = true;
                            virtuaRef.current?.scrollToIndex(index, {
                                align: 'start',
                                smooth: true,
                            });
                            isAtBottomRef.current = false;
                            setIsAtBottom(false);
                            onVisibleMessageChange?.(messageId);
                        }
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

                    const prevOffset = lastUserScrollOffsetRef.current;
                    lastUserScrollOffsetRef.current = offset;

                    const scrollSize = virtualList.scrollSize;
                    const viewportSize = virtualList.viewportSize;

                    // Check if at bottom
                    const nearBottom = scrollSize - offset - viewportSize <= AT_BOTTOM_THRESHOLD;

                    // Only treat scroll-offset changes as "user scrolled up/down" when
                    // there is an active user gesture (wheel / touch).  Programmatic
                    // scrollTop adjustments — such as virtua's internal $fixScrollJump
                    // that compensates for item-resize above the viewport — also fire
                    // this callback, but they should NOT flip the suspended flag.
                    const isUserGesture = userScrollingRef.current;
                    const scrolledUp = isUserGesture && prevOffset != null && offset < prevOffset - 2;
                    const scrolledDown = isUserGesture && prevOffset != null && offset > prevOffset + 2;

                    if (scrolledUp) {
                        autoScrollSuspendedRef.current = true;
                    } else if (autoScrollSuspendedRef.current && scrolledDown && nearBottom && !isLoading) {
                        // Only auto-resume when NOT streaming.  During streaming, trackpad
                        // momentum / elastic bounce can produce brief downward scroll events
                        // while userScrollingRef is still true (within the 200ms timeout),
                        // which would falsely resume auto-scroll and yank the user back to
                        // the bottom — causing the "jitter" reported during code-block
                        // generation.  While streaming, resumption happens exclusively via
                        // the scroll-to-bottom button (scrollToBottom()).
                        autoScrollSuspendedRef.current = false;
                    }

                    const effectiveNearBottom = nearBottom && !autoScrollSuspendedRef.current;
                    isAtBottomRef.current = effectiveNearBottom;
                    setIsAtBottom(effectiveNearBottom);
                    onScroll?.(effectiveNearBottom, offset);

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

                    return (
                        <div key={stableKey} data-message-id={message.id} className="pb-4">
                            <ChatMessageCard
                                threadId={threadId}
                                threadModel={threadModel}
                                enableArtifacts={enableArtifacts}
                                isLastMessage={isLastMessage}
                                nextAssistantMessage={nextAssistantMessage}
                                message={message}
                                isLoading={isLoading}
                                selectedModel={selectedModel}
                                selectedTools={selectedTools}
                                selectedMCPServers={selectedMCPServers}
                                reasoningEffort={reasoningEffort}
                                autoSelectedTools={showAutoTools ? toolAnalysisSelectedTools : undefined}
                                autoSelectedSkills={showAutoSkills ? skillAnalysisSelectedSkills : undefined}
                                retrievedMemories={showRetrievedMemories ? retrievedMemories : undefined}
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
                <div ref={vlistElementRef} style={{ height: '100%' }}>
                    <VList
                        ref={virtuaRef}
                        className={className}
                        style={{ height: '100%' }}
                        onScroll={handleScroll}
                        // Pre-render content for smooth scrolling (in pixels)
                        bufferSize={typeof window !== 'undefined' ? window.innerHeight : 800}
                    >
                        {messages.map((message, index) => renderMessage(message, index))}
                        {/* Footer content rendered as part of the virtualized list */}
                        {footerContent && (
                            <div key="__footer__" className="pb-4">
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
