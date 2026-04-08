import { memo, forwardRef, useRef, useImperativeHandle, useCallback, useEffect, useState, ReactNode, useLayoutEffect } from 'react';
import { VList, type VListHandle } from 'virtua';
import { FileUIPart } from 'ai';
import { ChatMessageCard } from './ChatMessageCard';
import type { ChatMessage, RetrievedMemory, SkillExtractionStage, ExtractedSkillInfo } from '@/types/chat';
import type { SubagentMessage } from '@/types/streaming';
import type { ExtendedToolSelectionMode } from '@/constants/tools';
import type { ReasoningEffort } from '@/components/ReasoningEffortAction';
import { logScrollEvent, updateScrollMetrics } from '@/lib/scrollDebugLog';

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
        isScrolling,
        isGenerating,
        scrollToBottom,
        messagesLength,
        lastMessageContentLength,
    }: {
        atBottom: boolean;
        isScrolling: boolean;
        isGenerating: boolean;
        scrollToBottom: () => void;
        messagesLength: number;
        lastMessageContentLength: number;
    }) => {
        // Use ref to avoid shouldAutoScroll oscillation causing infinite scroll loops.
        // The ref is always up-to-date (synced on every render) but doesn't trigger the effect.
        const shouldAutoScrollRef = useRef(false);
        shouldAutoScrollRef.current = atBottom && isGenerating && !isScrolling;

        // Fire on content changes; check latest scroll state via ref
        useEffect(() => {
            if (shouldAutoScrollRef.current) {
                logScrollEvent(`Content changed (msgs=${messagesLength}, contentLen=${lastMessageContentLength})`, 'auto-content');
                scrollToBottom();
            }
        }, [scrollToBottom, messagesLength, lastMessageContentLength]);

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
                        logScrollEvent(`Initial scroll to bottom (attempts=${attempts}, stableCount=${stableCount}, scrollSize=${scrollSize})`, 'initial', {
                            offset: scrollSize,
                            size: scrollSize,
                            viewport: viewportSize,
                            bottom: 0,
                            atBottom: true,
                        });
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
                const lastMsg = messages.at(-1);
                if (!lastMsg?.message?.parts) return 0;
                let len = 0;
                for (const part of lastMsg.message.parts) {
                    if (part.type === 'text' && 'text' in part) {
                        len += (part as { text: string }).text.length;
                    }
                }
                return len;
            })();

            // Scroll to the absolute bottom of the list (instant jump).
            // Uses scrollTo(scrollSize) instead of scrollToIndex because Alma renders
            // AutoScroll + footer as separate VList children after messages.
            // scrollToIndex(messages.length-1) would only reach the last message,
            // leaving footer content (typing indicator) below the viewport.
            const autoScrollToBottom = useCallback(() => {
                const vlist = virtuaRef.current;
                if (!vlist) return;
                vlist.scrollTo(vlist.scrollSize);
            }, []);

            // Follow scrollSize growth during streaming.
            // This catches CSS height transitions on tool/subagent cards (260ms ease)
            // that don't change message content — so AutoScroll's content-driven deps
            // miss them. Uses isAtBottomRef (not state) to avoid oscillation issues.
            // This is safe now because the old anchor/freeze mechanisms that used to
            // fight with the RAF loop have been removed.
            useEffect(() => {
                if (!isLoading) return;

                let lastScrollSize = virtuaRef.current?.scrollSize ?? 0;
                let rafId: number | null = null;

                const tick = () => {
                    const vlist = virtuaRef.current;
                    if (vlist && isAtBottomRef.current && !isPointerDownRef.current && !isWheelScrollingRef.current) {
                        const currentScrollSize = vlist.scrollSize;
                        if (currentScrollSize > lastScrollSize) {
                            logScrollEvent(
                                `RAF: scrollSize grew ${lastScrollSize}→${currentScrollSize} (+${currentScrollSize - lastScrollSize}px)`,
                                'raf-follow',
                                {
                                    offset: vlist.scrollOffset,
                                    size: currentScrollSize,
                                    viewport: vlist.viewportSize,
                                    bottom: currentScrollSize - vlist.scrollOffset - vlist.viewportSize,
                                    atBottom: true,
                                    generating: true,
                                }
                            );
                            vlist.scrollTo(currentScrollSize);
                        }
                        lastScrollSize = currentScrollSize;
                    } else if (vlist) {
                        // Not at bottom — just track the size so we don't
                        // trigger a stale jump when user scrolls back down
                        lastScrollSize = vlist.scrollSize;
                    }
                    rafId = requestAnimationFrame(tick);
                };

                rafId = requestAnimationFrame(tick);
                return () => {
                    if (rafId !== null) cancelAnimationFrame(rafId);
                };
            }, [isLoading]);

            // Cleanup timers on unmount
            useEffect(() => {
                return () => {
                    if (scrollEndTimerRef.current) {
                        clearTimeout(scrollEndTimerRef.current);
                    }
                    if (wheelScrollTimerRef.current) {
                        clearTimeout(wheelScrollTimerRef.current);
                    }
                };
            }, []);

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

                    // Check if at bottom using hysteresis to prevent oscillation
                    // from virtual rendering height fluctuations
                    const distanceFromBottom = scrollSize - offset - viewportSize;
                    const threshold = isAtBottomRef.current
                        ? AT_BOTTOM_LEAVE_THRESHOLD // Harder to leave — absorbs scrollSize fluctuations
                        : AT_BOTTOM_ENTER_THRESHOLD; // Normal threshold to enter
                    const nearBottom = distanceFromBottom <= threshold;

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

            // Suspend auto-scroll while user is pointer-dragging (fixes #208)
            const handlePointerDown = useCallback(() => {
                isPointerDownRef.current = true;
            }, []);
            const handlePointerUp = useCallback(() => {
                isPointerDownRef.current = false;
            }, []);

            // Suspend auto-scroll while user is wheel-scrolling upward.
            // Wheel events don't trigger pointer down/up, so without this
            // the RAF loop forces the view back to bottom during streaming.
            const handleWheel = useCallback((e: React.WheelEvent) => {
                if (e.deltaY < 0) {
                    // Scrolling up — pause auto-scroll
                    isWheelScrollingRef.current = true;
                    if (wheelScrollTimerRef.current) {
                        clearTimeout(wheelScrollTimerRef.current);
                    }
                    wheelScrollTimerRef.current = setTimeout(() => {
                        isWheelScrollingRef.current = false;
                        wheelScrollTimerRef.current = null;
                    }, 300);
                }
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
                    onPointerDown={handlePointerDown}
                    onPointerUp={handlePointerUp}
                    onPointerLeave={handlePointerUp}
                    onPointerCancel={handlePointerUp}
                    onWheel={handleWheel}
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
                                isScrolling={isScrolling}
                                isGenerating={isLoading}
                                scrollToBottom={autoScrollToBottom}
                                messagesLength={messages.length}
                                lastMessageContentLength={lastMessageContentLength}
                            />
                        )}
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
