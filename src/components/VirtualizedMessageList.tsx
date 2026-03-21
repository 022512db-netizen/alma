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
    onUserScrollIntent?: (direction: 'up' | 'down') => void;
    onVisibleMessageChange?: (messageId: string) => void;
    freezeStreamingMessage?: boolean;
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
                onUserScrollIntent,
                onVisibleMessageChange,
                freezeStreamingMessage = false,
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
            const lastStreamingMessageRef = useRef<HTMLDivElement>(null);
            const [frozenStreamingMessageHeight, setFrozenStreamingMessageHeight] = useState<number | null>(null);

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

            useLayoutEffect(() => {
                if (!freezeStreamingMessage || !isLoading) {
                    if (frozenStreamingMessageHeight != null) {
                        setFrozenStreamingMessageHeight(null);
                    }
                    return;
                }

                if (frozenStreamingMessageHeight != null) {
                    return;
                }

                const element = lastStreamingMessageRef.current;
                if (!element) {
                    return;
                }

                const nextHeight = Math.ceil(element.getBoundingClientRect().height);
                if (nextHeight > 0) {
                    setFrozenStreamingMessageHeight(nextHeight);
                }
            }, [freezeStreamingMessage, frozenStreamingMessageHeight, isLoading, messages]);

            // Sticky-bottom: continuously follow the bottom while streaming and
            // the user hasn't scrolled away (`freezeStreamingMessage` becomes
            // true when followBottom is disabled). This catches height changes
            // from tool-call cards, subagent cards, collapsible animations, etc.
            // that don't necessarily change the messages array reference.
            useEffect(() => {
                // Only run when streaming AND following bottom (not frozen)
                if (!isLoading || freezeStreamingMessage) return;

                let lastScrollSize = virtuaRef.current?.scrollSize ?? 0;
                let rafId: number | null = null;

                const tick = () => {
                    const vlist = virtuaRef.current;
                    if (!vlist) {
                        rafId = requestAnimationFrame(tick);
                        return;
                    }

                    const currentScrollSize = vlist.scrollSize;
                    if (currentScrollSize > lastScrollSize) {
                        // Content grew — scroll to the new bottom
                        vlist.scrollTo(currentScrollSize);
                    }
                    lastScrollSize = currentScrollSize;

                    rafId = requestAnimationFrame(tick);
                };

                rafId = requestAnimationFrame(tick);
                return () => {
                    if (rafId !== null) cancelAnimationFrame(rafId);
                };
            }, [isLoading, freezeStreamingMessage]);

            // Expose imperative methods
            useImperativeHandle(
                ref,
                () => ({
                    scrollToBottom: (immediate = false) => {
                        const vlist = virtuaRef.current;
                        if (messages.length === 0 || !vlist) return;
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
                                if (v && v.scrollSize - v.scrollOffset - v.viewportSize > AT_BOTTOM_THRESHOLD) {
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

                    // Check if at bottom
                    const nearBottom = scrollSize - offset - viewportSize <= AT_BOTTOM_THRESHOLD;

                    isAtBottomRef.current = nearBottom;
                    setIsAtBottom(nearBottom);
                    onScroll?.(nearBottom, offset);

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
                [onScroll, onVisibleMessageChange, messages]
            );

            // Render a single message item
            const renderMessage = useCallback(
                (message: ChatMessage, index: number) => {
                    const isLastMessage = index === messages.length - 1;
                    const isLastAssistant = isLastMessage && message.message.role === 'assistant';
                    const shouldFreezeStreamingMessage = freezeStreamingMessage && isLoading && isLastAssistant;
                    const frozenWrapperStyle =
                        shouldFreezeStreamingMessage && frozenStreamingMessageHeight != null
                            ? {
                                  height: frozenStreamingMessageHeight,
                                  overflow: 'hidden',
                              }
                            : undefined;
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
                        <div
                            key={stableKey}
                            ref={shouldFreezeStreamingMessage ? lastStreamingMessageRef : null}
                            data-message-id={message.id}
                            className="pb-4"
                            style={frozenWrapperStyle}
                        >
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
                    freezeStreamingMessage,
                    frozenStreamingMessageHeight,
                ]
            );

            if (messages.length === 0) {
                return footerContent ? <div className={className}>{footerContent}</div> : null;
            }

            return (
                <div style={{ height: '100%' }}>
                    <VList
                        ref={virtuaRef}
                        className={className}
                        style={{ height: '100%' }}
                        onScroll={handleScroll}
                        onWheel={event => {
                            if (event.deltaY < 0) {
                                onUserScrollIntent?.('up');
                            } else if (event.deltaY > 0) {
                                onUserScrollIntent?.('down');
                            }
                        }}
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
