import { useState, useEffect, useRef, useCallback, useMemo } from 'react';
import { useI18n, useModelsWithSync, useModelUsage, useSettings, useAnalytics, AnalyticsEvents } from '@/hooks';
import { usePlatformContext } from '@/contexts/usePlatformContext';
import {
    PromptInput,
    PromptInputAttachments,
    PromptInputFileUpload,
    SafePromptInputModelCombobox,
    PromptInputSubmit,
    PromptInputTextarea,
    PromptInputTextareaRef,
    PromptInputToolbar,
    PromptInputTools,
} from '@/components/ai-elements/prompt-input';
import { Button } from '@/components/ui/button';
import { AlertTriangle, ExpandIcon, XIcon, PlusIcon, ArrowDown, EyeIcon, EyeOffIcon } from 'lucide-react';
import { newChatThreadManager as chatThreadManager, ChatThreadWithMessages, ChatThread, ChatMessage } from '@/lib/newChatThreads';
import { ChatMessageCard } from '@/components/ChatMessageCard';
import { TypingIndicator } from '@/components/TypingIndicator';
import { AccessibilityRequestModal } from '@/components/AccessibilityRequestModal';
import { FileUIPart, TextUIPart } from 'ai';
import { keybindingManager } from '@/lib/keybindings';
import { filePartsToAttachments, type AttachmentDraft } from '@/lib/attachmentUtils';
import { MESSAGE_SMOKE_DURATION_MS } from '@/constants/animations';
import { ToolSelectorAction } from '@/components/ToolSelectorAction';
import type { ExtendedToolSelectionMode, ToolKey } from '@/constants/tools';
import { sortToolKeys, AUTO_TOOL_SELECTION } from '@/constants/tools';
import { deltaAccumulator } from '@/lib/deltaAccumulator';
import type { MessageDeltaPayload } from '@/types/streaming';

// Hummingbird-style context captured by the Electron main process the
// moment QuickChat is summoned. Mirror of `FrontAppContext` /
// `TraversalResult` in electron/services/focusedWindowProbe.ts — kept
// here as `any`-free local types so the renderer doesn't reach into the
// electron/ folder.
interface HummingbirdFrontAppContext {
    pid: number | null;
    appName: string | null;
    bundleId: string | null;
    appPath: string | null;
    windowTitle: string | null;
    url: string | null;
    focusedElement: { value: string | null; textSelection: string | null } | null;
    permissionDenied: boolean;
    durationMs: number;
}

interface HummingbirdTraversalResult {
    pid: number;
    windowTitle: string | null;
    content: string;
    truncated: boolean;
    source: 'ax' | 'empty';
    durationMs: number;
}

const sanitizeGenerationError = (rawError: string, fallback: string): string => {
    if (!rawError) return fallback;
    const lines = rawError.split('\n');
    const sanitized: string[] = [];
    const seen = new Set<string>();

    for (const line of lines) {
        const trimmed = line.trimEnd();
        const compact = trimmed.trim();
        if (/^(at\s|file:\/\/|node:)/.test(compact)) {
            break;
        }

        if (!compact) {
            if (sanitized.length > 0 && sanitized[sanitized.length - 1].trim() === '') {
                continue;
            }
            sanitized.push('');
            continue;
        }

        const normalized = compact.toLowerCase();
        if (seen.has(normalized)) {
            continue;
        }

        seen.add(normalized);
        sanitized.push(compact);
    }

    const joined = sanitized.join('\n').trim();
    return joined.length > 0 ? joined : fallback;
};

/**
 * Safely extract model display name as a string.
 * Some providers return model.name as an object with {id, name} instead of a string.
 * This prevents "Objects are not valid as a React child" errors.
 */
function safeModelName(name: unknown, fallback: string): string {
    if (typeof name === 'string') {
        return name;
    }
    // Handle case where name is an object with id/name
    if (name && typeof name === 'object') {
        const obj = name as Record<string, unknown>;
        if (typeof obj.name === 'string') return obj.name;
        if (typeof obj.id === 'string') return obj.id;
    }
    return fallback;
}

/**
 * LittleBird-Hummingbird-style "this is the app I'm looking at right now"
 * chip that sits between the message list and the composer. Shows icon +
 * app name + a short URL/window hint + a preview of any selected text,
 * with a toggle to exclude the context from the next send.
 */
function HummingbirdAppChip({
    front,
    traversal,
    iconDataUrl,
    included,
    onToggle,
}: {
    front: HummingbirdFrontAppContext | null;
    traversal: HummingbirdTraversalResult | null;
    iconDataUrl: string | null;
    included: boolean;
    onToggle: () => void;
}) {
    if (!front || !front.appName) return null;

    const selection = front.focusedElement?.textSelection?.trim() || null;
    const selectionPreview = selection ? (selection.length > 80 ? selection.slice(0, 80) + '…' : selection) : null;

    // Prefer URL host for browsers; fall back to window title.
    let subtitle: string | null = null;
    if (front.url) {
        try {
            subtitle = new URL(front.url).host;
        } catch {
            subtitle = front.url;
        }
    } else if (front.windowTitle) {
        const t = front.windowTitle;
        subtitle = t.length > 60 ? t.slice(0, 60) + '…' : t;
    }

    const traversedOk = traversal && traversal.source === 'ax' && traversal.content.length > 0;

    return (
        <div
            className={`mx-2 mt-1 mb-1 flex items-center gap-2 rounded-md border px-2 py-1.5 text-xs transition-colors ${
                included ? 'border-border bg-muted/40' : 'border-border/40 bg-transparent opacity-60'
            }`}
        >
            {iconDataUrl ? (
                <img src={iconDataUrl} alt={front.appName} className="h-5 w-5 shrink-0 rounded" />
            ) : (
                <div className="h-5 w-5 shrink-0 rounded bg-muted" />
            )}
            <div className="flex min-w-0 flex-1 flex-col leading-tight">
                <div className="flex items-center gap-1.5">
                    <span className="truncate font-medium text-foreground">{front.appName}</span>
                    {subtitle && <span className="truncate text-muted-foreground">· {subtitle}</span>}
                    {traversedOk && <span className="shrink-0 text-muted-foreground/70">·✓</span>}
                </div>
                {selectionPreview && (
                    <span className="truncate text-muted-foreground/80" title={selection ?? undefined}>
                        “{selectionPreview}”
                    </span>
                )}
            </div>
            <button
                type="button"
                onClick={onToggle}
                aria-label={included ? 'Exclude app context' : 'Include app context'}
                title={included ? 'Exclude this context from the next message' : 'Include this context'}
                className="shrink-0 rounded p-1 text-muted-foreground hover:bg-muted hover:text-foreground transition-colors"
            >
                {included ? <EyeIcon className="h-3.5 w-3.5" /> : <EyeOffIcon className="h-3.5 w-3.5" />}
            </button>
        </div>
    );
}

export function QuickChat() {
    const { t } = useI18n();
    const { track } = useAnalytics();
    const [input, setInput] = useState('');
    const [isLoading, setIsLoading] = useState(false);
    const [generationError, setGenerationError] = useState<string | null>(null);
    const { isMac } = usePlatformContext();
    const { recordModelUsage } = useModelUsage();
    const { models } = useModelsWithSync();
    const { settings } = useSettings();
    const [selectedModel, setSelectedModel] = useState<string>('');
    const [attachedFiles, setAttachedFiles] = useState<AttachmentDraft[]>([]);
    const [selectedTools, setSelectedTools] = useState<ExtendedToolSelectionMode>([]);
    const [selectedMCPServers, setSelectedMCPServers] = useState<string[]>([]);
    const [currentThread, setCurrentThread] = useState<ChatThreadWithMessages | null>(null);
    const textAreaRef = useRef<PromptInputTextareaRef>(null);
    const messagesEndRef = useRef<HTMLDivElement>(null);
    const messagesContainerRef = useRef<HTMLDivElement>(null);
    const messagesContentRef = useRef<HTMLDivElement>(null);
    const [followBottom, setFollowBottom] = useState(false);
    const followBottomRef = useRef(false);
    followBottomRef.current = followBottom;
    const [hasOverflow, setHasOverflow] = useState(false);
    // threshold was used previously; keep logic strict to 1px now
    const [isModelSelectOpen, setIsModelSelectOpen] = useState(false);
    // Use ref to track popover state synchronously for blur handler (state updates are async)
    const isModelSelectOpenRef = useRef(false);
    const isToolSelectorOpenRef = useRef(false);
    const suppressBlurHideRef = useRef(false);
    const inputContainerRef = useRef<HTMLDivElement>(null);
    const [inputHeight, setInputHeight] = useState(0);
    const [deletingMessageIds, setDeletingMessageIds] = useState<Set<string>>(new Set());
    const [retryingMessageId, setRetryingMessageId] = useState<string | null>(null);
    // Click-through ("ambient") mode — window stays visible but ignores mouse
    // events. The actual native flag lives in main.ts; this is just a mirror
    // for UI rendering. Toggling sends an IPC; the renderer also listens for
    // changes triggered by the global shortcut.
    const [clickThrough, setClickThrough] = useState(false);
    // Accessibility permission state. Banner shows when probe came back empty
    // because Alma isn't trusted yet; auto-dismisses on grant.
    const [needsAxPermission, setNeedsAxPermission] = useState(false);
    const [axStatus, setAxStatus] = useState<'granted' | 'denied' | 'unsupported'>('granted');
    // Hummingbird-style pre-warmed context. Main captures the frontmost
    // app & traverses its AX tree the moment QuickChat opens (before we
    // steal focus); renderer caches the results and ships them with each
    // message. State (not refs) so the app chip re-renders; refs are kept
    // in sync for the send closure to read without stale-closure issues.
    const [frontAppContext, setFrontAppContext] = useState<HummingbirdFrontAppContext | null>(null);
    const [traversalResult, setTraversalResult] = useState<HummingbirdTraversalResult | null>(null);
    const [appIconDataUrl, setAppIconDataUrl] = useState<string | null>(null);
    const [includeContext, setIncludeContext] = useState(true);
    const frontAppContextRef = useRef<HummingbirdFrontAppContext | null>(null);
    const traversalResultRef = useRef<HummingbirdTraversalResult | null>(null);
    const includeContextRef = useRef(true);
    useEffect(() => {
        frontAppContextRef.current = frontAppContext;
    }, [frontAppContext]);
    useEffect(() => {
        traversalResultRef.current = traversalResult;
    }, [traversalResult]);
    useEffect(() => {
        includeContextRef.current = includeContext;
    }, [includeContext]);
    // Memoize the index of the message being retried to avoid O(n^2) lookups in render
    const retryingMessageIndex = useMemo(() => {
        if (!retryingMessageId || !currentThread?.messages) return -1;
        return currentThread.messages.findIndex(m => m.id === retryingMessageId);
    }, [retryingMessageId, currentThread?.messages]);
    const deletionSnapshotsRef = useRef<Map<string, { message: ChatMessage; index: number; threadId: string }>>(new Map());
    const deletionTimersRef = useRef<Record<string, number>>({});
    const lastThreadIdRef = useRef<string | null>(null);
    const sanitizedGenerationError = useMemo(() => {
        if (!generationError) return null;
        return sanitizeGenerationError(generationError, t('errors.generationError'));
    }, [generationError, t]);

    // Memoize model options for the combobox to prevent re-renders during streaming
    const modelOptions = useMemo(
        () =>
            Array.isArray(models) && models.length > 0
                ? models.map(model => {
                      const safeName = safeModelName(model.name, model.id);
                      const safeId = safeModelName(model.id, '');
                      const safeProviderName = safeModelName(model.providerName, model.providerId);
                      return {
                          value: `${model.providerId}:${safeId}`,
                          label: safeName && safeName !== safeId ? safeName : safeId,
                          modelId: safeId,
                          providerName: safeProviderName,
                          providerType: model.providerType,
                      };
                  })
                : [],
        [models]
    );

    const resetDeletionState = useCallback(() => {
        setDeletingMessageIds(() => new Set());
        deletionSnapshotsRef.current.clear();
        Object.values(deletionTimersRef.current).forEach(timer => clearTimeout(timer));
        deletionTimersRef.current = {};
    }, []);

    const applyPendingDeletions = useCallback((thread: ChatThreadWithMessages | null): ChatThreadWithMessages | null => {
        if (!thread) return thread;
        if (deletionSnapshotsRef.current.size === 0) return thread;
        const pending = Array.from(deletionSnapshotsRef.current.values()).filter(snapshot => snapshot.threadId === thread.id);
        if (pending.length === 0) return thread;

        const nextMessages = [...thread.messages];
        let mutated = false;

        pending.forEach(({ message, index }) => {
            if (nextMessages.some(m => m.id === message.id)) return;
            const insertIndex = Math.min(index, nextMessages.length);
            nextMessages.splice(insertIndex, 0, message);
            mutated = true;
        });

        return mutated ? { ...thread, messages: nextMessages } : thread;
    }, []);

    const finalizeDeletion = useCallback((messageId: string, targetThreadId?: string) => {
        deletionSnapshotsRef.current.delete(messageId);
        setDeletingMessageIds(prev => {
            if (!prev.has(messageId)) return prev;
            const next = new Set(prev);
            next.delete(messageId);
            return next;
        });
        setCurrentThread(prev => {
            if (!prev || (targetThreadId && prev.id !== targetThreadId)) return prev;
            if (!prev.messages.some(m => m.id === messageId)) return prev;
            return { ...prev, messages: prev.messages.filter(m => m.id !== messageId) };
        });
        if (deletionTimersRef.current[messageId]) {
            clearTimeout(deletionTimersRef.current[messageId]);
            delete deletionTimersRef.current[messageId];
        }
    }, []);

    const markMessageDeleting = useCallback(
        (messageId: string, targetThreadId?: string) => {
            setCurrentThread(prev => {
                if (!prev || (targetThreadId && prev.id !== targetThreadId)) return prev;
                const idx = prev.messages.findIndex(m => m.id === messageId);
                if (idx !== -1 && !deletionSnapshotsRef.current.has(messageId)) {
                    deletionSnapshotsRef.current.set(messageId, { message: prev.messages[idx], index: idx, threadId: prev.id });
                }
                return prev;
            });

            setDeletingMessageIds(prev => {
                if (prev.has(messageId)) return prev;
                const next = new Set(prev);
                next.add(messageId);
                return next;
            });

            if (typeof window === 'undefined') {
                finalizeDeletion(messageId, targetThreadId);
                return;
            }

            if (deletionTimersRef.current[messageId]) {
                clearTimeout(deletionTimersRef.current[messageId]);
            }

            deletionTimersRef.current[messageId] = window.setTimeout(() => {
                finalizeDeletion(messageId, targetThreadId);
            }, MESSAGE_SMOKE_DURATION_MS);
        },
        [finalizeDeletion]
    );

    const refreshThread = useCallback(
        async (threadIdToRefresh: string) => {
            try {
                const latestThread = await chatThreadManager.getThread(threadIdToRefresh);
                if (!latestThread) return;
                setCurrentThread(prev => {
                    if (prev && prev.id !== threadIdToRefresh) {
                        return prev;
                    }
                    return applyPendingDeletions(latestThread);
                });
            } catch (error) {
                console.error('Failed to refresh thread:', error);
            }
        },
        [applyPendingDeletions]
    );

    useEffect(() => {
        const activeThreadId = currentThread?.id ?? null;
        if (activeThreadId !== lastThreadIdRef.current) {
            lastThreadIdRef.current = activeThreadId;
            resetDeletionState();
        }
    }, [currentThread?.id, resetDeletionState]);

    useEffect(() => {
        setGenerationError(null);
    }, [currentThread?.id]);

    useEffect(() => {
        const timersRef = deletionTimersRef.current;
        const snapshotsRef = deletionSnapshotsRef.current;
        return () => {
            Object.values(timersRef).forEach(timer => clearTimeout(timer));
            snapshotsRef.clear();
        };
    }, []);

    // Track quick chat window opened
    useEffect(() => {
        track(AnalyticsEvents.QUICK_CHAT_OPENED);
    }, [track]);

    const handleModelSelect = useCallback(
        (modelId: string) => {
            setSelectedModel(modelId);
            recordModelUsage(modelId);
        },
        [recordModelUsage]
    );

    // Wrapper to update both state and ref for model select popover
    const handleModelSelectOpenChange = useCallback((open: boolean) => {
        isModelSelectOpenRef.current = open;
        setIsModelSelectOpen(open);
    }, []);

    // Callback for tool selector hover card open/close
    const handleToolSelectorOpenChange = useCallback((open: boolean) => {
        isToolSelectorOpenRef.current = open;
    }, []);

    const handleSelectedToolsChange = useCallback((tools: ExtendedToolSelectionMode) => {
        if (tools === AUTO_TOOL_SELECTION) {
            setSelectedTools(AUTO_TOOL_SELECTION);
        } else {
            // Sort built-in tools, keep MCP tools at the end
            const builtInTools = tools.filter(t => !t.includes('__')) as ToolKey[];
            const mcpTools = tools.filter(t => t.includes('__'));
            setSelectedTools([...sortToolKeys(builtInTools), ...mcpTools]);
        }
    }, []);

    // Keep track of whether user is near bottom; resume follow when they return
    // Depends on hasMessages because the scroll container is conditionally mounted (line ~856)
    const hasMessages = (currentThread?.messages?.length ?? 0) > 0;
    useEffect(() => {
        const el = messagesContainerRef.current;
        if (!el) return;

        const lastTop = { current: el.scrollTop } as { current: number };
        const handleScroll = () => {
            const top = el.scrollTop;
            const atBottom = el.scrollHeight - top - el.clientHeight <= 1; // strict bottom
            const delta = top - lastTop.current;
            lastTop.current = top;

            // If user scrolls up, disable follow. Ignore programmatic scrolls that land at bottom.
            if (delta < 0 && !atBottom) {
                setFollowBottom(false);
            } else if (atBottom) {
                setFollowBottom(true);
            }

            setHasOverflow(el.scrollHeight - el.clientHeight > 2);
        };

        el.addEventListener('scroll', handleScroll, { passive: true });
        setHasOverflow(el.scrollHeight - el.clientHeight > 2);
        return () => el.removeEventListener('scroll', handleScroll);
    }, [hasMessages]);

    // Helper to scroll to the absolute bottom (only on explicit action)
    const scrollToBottom = useCallback((behavior: ScrollBehavior = 'smooth') => {
        const el = messagesContainerRef.current;
        if (!el) return;
        // Use scrollTo to guarantee bottom, then ensure via sentinel
        el.scrollTo({ top: el.scrollHeight, behavior });
        messagesEndRef.current?.scrollIntoView({ behavior });
    }, []);

    // Observe content height changes (streaming tokens, images load) to keep following
    // Depends on hasMessages because the content ref is conditionally mounted
    useEffect(() => {
        const contentEl = messagesContentRef.current;
        if (!contentEl) return;

        const pinToBottom = () => {
            const el = messagesContainerRef.current;
            if (!el) return;
            el.scrollTop = el.scrollHeight;
            // Sentinel fallback in case scrollHeight lags due to nested async layout (markdown, images)
            messagesEndRef.current?.scrollIntoView({ block: 'end', behavior: 'auto' });
        };

        const ro = new ResizeObserver(() => {
            const el = messagesContainerRef.current;
            if (!el) return;
            setHasOverflow(el.scrollHeight - el.clientHeight > 2);
            if (followBottomRef.current) {
                // Pin now, then again next frame to catch post-layout growth (e.g. async markdown render)
                pinToBottom();
                requestAnimationFrame(pinToBottom);
            }
        });
        ro.observe(contentEl);
        // Also observe the scroll container to catch viewport changes (input height resize, window resize)
        ro.observe(messagesContainerRef.current ?? contentEl);
        return () => ro.disconnect();
    }, [hasMessages]);

    // Track input container height to position the follow-bottom button
    useEffect(() => {
        const el = inputContainerRef.current;
        if (!el) return;

        const measure = () => setInputHeight(el.getBoundingClientRect().height);
        measure();
        const ro = new ResizeObserver(measure);
        ro.observe(el);
        return () => ro.disconnect();
    }, []);

    // Listen for thread updates via WebSocket
    useEffect(() => {
        if (!currentThread?.id) return;

        const threadId = currentThread.id;

        const unsubscribe = chatThreadManager.addListener(message => {
            if (message.type === 'thread_generating') {
                const threadData = message.data as Pick<ChatThread, 'id' | 'isGenerating'>;
                if (threadData.id !== threadId) return;
                setIsLoading(threadData.isGenerating);
                // Don't clear retryingMessageId here - let it clear when message is no longer in the list
                return;
            }

            if (message.type === 'generation_error' || message.type === 'error') {
                const errorData = message.data as { threadId?: string; error: string };
                if (errorData.threadId && errorData.threadId !== threadId) {
                    return;
                }
                const errorText = errorData.error?.trim() ? errorData.error : t('errors.generationError');
                console.error('Generation error:', errorText);
                setGenerationError(errorText);
                setIsLoading(false);
                setRetryingMessageId(null);
                return;
            }

            if (message.type === 'message_deleted') {
                const { id, threadId: messageThreadId } = message.data as { id: string; threadId?: string };
                if (messageThreadId && messageThreadId !== threadId) {
                    return;
                }
                markMessageDeleting(id, messageThreadId ?? threadId);
                return;
            }

            if (message.type === 'message_added') {
                const newMessage = message.data as ChatMessage;
                if (newMessage.threadId !== threadId) return;
                // Initialize delta accumulator for new messages
                deltaAccumulator.initMessage(newMessage);
                refreshThread(threadId);
                return;
            }

            if (message.type === 'message_delta') {
                // Handle delta-based streaming updates
                const deltaPayload = message.data as MessageDeltaPayload;
                if (deltaPayload.threadId !== threadId) return;
                const updatedMessage = deltaAccumulator.applyDeltas(deltaPayload);
                if (!updatedMessage) return;
                setCurrentThread(prev => {
                    if (!prev || prev.id !== threadId) return prev;
                    const idx = prev.messages.findIndex(m => m.id === deltaPayload.messageId);
                    if (idx === -1) return prev;
                    const nextMessages = [...prev.messages];
                    nextMessages[idx] = updatedMessage;
                    return applyPendingDeletions({ ...prev, messages: nextMessages });
                });
                return;
            }

            if (message.type === 'message_streaming' || message.type === 'message_updated') {
                const streamingMessage = message.data as ChatMessage;
                if (streamingMessage.threadId !== threadId) return;
                // Sync accumulator for full message updates
                deltaAccumulator.syncMessage(streamingMessage);
                setCurrentThread(prev => {
                    if (!prev || prev.id !== threadId) return prev;
                    const idx = prev.messages.findIndex(m => m.id === streamingMessage.id);
                    if (idx === -1) return prev;
                    const nextMessages = [...prev.messages];
                    nextMessages[idx] = streamingMessage;
                    return applyPendingDeletions({ ...prev, messages: nextMessages });
                });
                return;
            }

            if (message.type === 'thread_updated') {
                const updatedThreadMeta = message.data as ChatThread;
                if (updatedThreadMeta.id !== threadId) return;
                refreshThread(threadId);
            }
        });

        return () => {
            unsubscribe();
        };
    }, [currentThread?.id, markMessageDeleting, applyPendingDeletions, t, refreshThread]);

    // Clear retryingMessageId when the message is no longer in the thread (replaced by new response)
    useEffect(() => {
        if (!retryingMessageId || !currentThread) return;
        const messageStillExists = currentThread.messages.some(m => m.id === retryingMessageId);
        if (!messageStillExists) {
            setRetryingMessageId(null);
        }
    }, [retryingMessageId, currentThread]);

    useEffect(() => {
        if (models.length > 0 && !selectedModel) {
            const firstModel = `${models[0].providerId}:${models[0].id}`;
            handleModelSelect(firstModel);
            console.log('Auto-selected model:', firstModel);
        } else if (models.length === 0) {
            console.warn('No models available');
        }
    }, [handleModelSelect, models, selectedModel]);

    // Sync click-through state from main process (initial value + reactive
    // updates triggered by the global shortcut wake path).
    useEffect(() => {
        let active = true;
        window.quickChatWindow?.getClickThrough().then(v => {
            if (active) setClickThrough(!!v);
        });
        const off = window.quickChatWindow?.onClickThroughChanged(setClickThrough);
        return () => {
            active = false;
            off?.();
        };
    }, []);

    // Listen for "I tried to inject screen context but lacked AX trust"
    // signals from the server. Only show the banner when we actually need
    // to prompt — not on every QuickChat open.
    useEffect(() => {
        const off = window.quickChatWindow?.onNeedsAccessibilityPermission(() => setNeedsAxPermission(true));
        return () => {
            off?.();
        };
    }, []);

    // Track AX trust state so the banner self-dismisses when the user
    // grants permission via the overlay flow.
    useEffect(() => {
        let active = true;
        window.accessibility?.getStatus().then(s => {
            if (active) setAxStatus(s ?? 'denied');
        });
        const off = window.accessibility?.onStatusChanged(s => {
            setAxStatus(s);
            if (s === 'granted') setNeedsAxPermission(false);
        });
        return () => {
            active = false;
            off?.();
        };
    }, []);

    // Hummingbird pre-warm: main pushes front-app context + traversal when
    // QuickChat becomes visible. We cache the most recent values and ship
    // them with each send. Also fetch once on mount in case main captured
    // before this effect subscribed (race on first-ever open).
    useEffect(() => {
        const api = (
            window as unknown as {
                quickChatWindow?: {
                    onFrontAppContext?: (cb: (ctx: HummingbirdFrontAppContext | null) => void) => () => void;
                    onTraversedContent?: (cb: (r: HummingbirdTraversalResult | null) => void) => () => void;
                    onAppIcon?: (cb: (payload: { pid: number | null; dataUrl: string } | null) => void) => () => void;
                    getCachedContext?: () => Promise<{
                        front: HummingbirdFrontAppContext | null;
                        traversal: HummingbirdTraversalResult | null;
                        appIconDataUrl: string | null;
                    }>;
                };
            }
        ).quickChatWindow;
        if (!api) return;

        const offFront = api.onFrontAppContext?.(ctx => {
            setFrontAppContext(ctx);
            // When a fresh capture rolls in, the traversal is not ready
            // yet — clear it so we don't ship a stale pairing.
            setTraversalResult(null);
            // Icon will arrive via onAppIcon shortly; clear the old one
            // so the chip doesn't show the previous app's icon briefly.
            setAppIconDataUrl(null);
        });
        const offTraversal = api.onTraversedContent?.(result => {
            setTraversalResult(result);
        });
        const offIcon = api.onAppIcon?.(payload => {
            if (payload && payload.dataUrl) setAppIconDataUrl(payload.dataUrl);
        });

        // Catch up with whatever main already captured BEFORE we mounted.
        // Do NOT re-capture — by now Alma is frontmost and a fresh capture
        // would see Alma itself and be rejected by isOwnApp.
        api.getCachedContext?.()
            .then(snapshot => {
                if (snapshot?.front) setFrontAppContext(snapshot.front);
                if (snapshot?.traversal) setTraversalResult(snapshot.traversal);
                if (snapshot?.appIconDataUrl) setAppIconDataUrl(snapshot.appIconDataUrl);
            })
            .catch(() => {
                /* ignore */
            });

        return () => {
            offFront?.();
            offTraversal?.();
            offIcon?.();
        };
    }, []);

    // Apply the user's "start in ambient mode" preference once on first mount.
    // We only push this once: subsequent toggles by the user shouldn't be
    // overwritten on settings refresh.
    const appliedClickThroughDefaultRef = useRef(false);
    useEffect(() => {
        if (appliedClickThroughDefaultRef.current) return;
        if (!settings) return;
        appliedClickThroughDefaultRef.current = true;
        if (settings.general.quickChatClickThroughDefault) {
            window.quickChatWindow?.setClickThrough(true);
        }
    }, [settings]);

    const toggleClickThrough = useCallback(() => {
        const next = !clickThrough;
        setClickThrough(next); // optimistic — main will echo back via onClickThroughChanged
        window.quickChatWindow?.setClickThrough(next);
    }, [clickThrough]);

    // Focus input when window shows
    useEffect(() => {
        const cleanup = window.quickChatWindow?.onFocusInput(() => {
            setTimeout(() => {
                if (textAreaRef.current) {
                    textAreaRef.current.focus();
                    textAreaRef.current.select();
                }
            }, 200);
        });

        // Initial focus - more aggressive
        const focusTimer = setTimeout(() => {
            if (textAreaRef.current) {
                textAreaRef.current.focus();
                textAreaRef.current.select();
            }
        }, 300);

        // Additional focus attempts
        const focusInterval = setInterval(() => {
            if (textAreaRef.current && document.activeElement !== textAreaRef.current) {
                textAreaRef.current.focus();
            }
        }, 500);

        // Clean up after 3 seconds
        const cleanupTimer = setTimeout(() => {
            clearInterval(focusInterval);
        }, 3000);

        return () => {
            cleanup?.();
            clearTimeout(focusTimer);
            clearTimeout(cleanupTimer);
            clearInterval(focusInterval);
        };
    }, []);

    // Handle keyboard shortcuts
    useEffect(() => {
        const handleKeyDown = (e: KeyboardEvent) => {
            // Close on Escape
            if (e.key === 'Escape') {
                window.quickChatWindow?.close();
                return;
            }

            // Toggle on Ctrl/Cmd+Shift+Space
            const isShortcut = e.key === ' ' && e.shiftKey && (e.ctrlKey || e.metaKey);
            if (isShortcut) {
                e.preventDefault();
                window.quickChatWindow?.close();
            }
        };

        window.addEventListener('keydown', handleKeyDown);
        return () => window.removeEventListener('keydown', handleKeyDown);
    }, []);

    // Optionally hide on window blur based on settings
    useEffect(() => {
        if (!settings?.general?.quickChatHideOnBlur) return;
        const handleBlur = () => {
            if (suppressBlurHideRef.current) return;
            // Use refs for synchronous check (state updates are async and may not reflect latest value)
            if (isModelSelectOpenRef.current) return;
            if (isToolSelectorOpenRef.current) return;
            // Hide the quick chat window when it loses focus
            window.quickChatWindow?.hide().catch(() => void 0);
        };
        window.addEventListener('blur', handleBlur);
        return () => window.removeEventListener('blur', handleBlur);
    }, [settings?.general?.quickChatHideOnBlur]);

    const handleFileSelect = (file: File, dataUrl?: string, mediaType?: string, filePath?: string) => {
        const actualMediaType = mediaType || file.type || 'application/octet-stream';
        setAttachedFiles(prev => [...prev, { file, dataUrl, mediaType: actualMediaType, filePath }]);
    };

    const handleRemoveFile = (index: number) => {
        setAttachedFiles(prev => prev.filter((_, i) => i !== index));
    };

    const handleExpand = async (threadId?: string) => {
        try {
            suppressBlurHideRef.current = true;
            // Pass MCP servers and tools selection to main window
            return await window.quickChatWindow?.expand(threadId, {
                selectedMCPServers,
                selectedTools,
            });
        } catch (error) {
            console.error('Failed to expand window:', error);
            return 'failed';
        } finally {
            setTimeout(() => (suppressBlurHideRef.current = false), 600);
        }
    };

    const handleClose = async () => {
        try {
            suppressBlurHideRef.current = true;
            await window.quickChatWindow?.close();
        } catch (error) {
            console.error('Failed to close window:', error);
        } finally {
            setTimeout(() => (suppressBlurHideRef.current = false), 600);
        }
    };

    const handleNewChat = useCallback(async () => {
        // Clear current thread and UI state - don't create a new thread yet
        setCurrentThread(null);
        setInput('');
        setAttachedFiles([]);
        setSelectedTools([]);

        // Focus input for new conversation
        setTimeout(() => {
            if (textAreaRef.current) {
                textAreaRef.current.focus();
            }
        }, 100);
    }, []);

    // Initialize keybinding manager for quick chat window
    useEffect(() => {
        if (settings?.keybindings) {
            keybindingManager.updateFromSettings(settings.keybindings);
        }
    }, [settings?.keybindings]);

    // Listen for new chat thread shortcut
    useEffect(() => {
        const handleNewChatThread = () => {
            handleNewChat();
        };

        window.addEventListener('app:newChatThread', handleNewChatThread);

        return () => {
            window.removeEventListener('app:newChatThread', handleNewChatThread);
        };
    }, [handleNewChat]);

    const sendMessage = async () => {
        if ((!input.trim() && attachedFiles.length === 0) || !selectedModel) return;

        // Submitting while the assistant is streaming steers the running turn
        // (server folds the message in at the next step boundary) instead of
        // racing a second parallel generation on the same thread.
        const isSteering = isLoading && !!currentThread;

        setGenerationError(null);

        // Create thread if it doesn't exist yet (lazy creation)
        let threadToUse = currentThread;
        if (!threadToUse) {
            try {
                const thread = await chatThreadManager.createThread();
                threadToUse = {
                    ...thread,
                    messages: [],
                };
                setCurrentThread(applyPendingDeletions(threadToUse));
            } catch (error) {
                console.error('Failed to create thread:', error);
                return;
            }
        }

        // Create content parts for text and images
        const contentParts: Array<TextUIPart | FileUIPart> = [];

        if (input.trim()) {
            contentParts.push({
                type: 'text',
                text: input.trim(),
            });
        }

        // Add file parts: images as FileUIPart, non-images with filePath as text
        for (const attachment of attachedFiles) {
            console.log('Processing attachment:', {
                name: attachment.file.name,
                mediaType: attachment.mediaType,
                hasDataUrl: !!attachment.dataUrl,
                dataUrlLength: attachment.dataUrl?.length,
                filePath: attachment.filePath,
            });

            const mt = attachment.mediaType || 'application/octet-stream';
            const isImage = mt.startsWith('image/');

            if (isImage && attachment.dataUrl) {
                // Images: send as FileUIPart with data URL
                const filePart: FileUIPart = {
                    type: 'file',
                    mediaType: mt,
                    url: attachment.dataUrl,
                    filename: attachment.file.name,
                };
                console.log('Adding image file part:', filePart);
                contentParts.push(filePart);
            } else if (!isImage && attachment.filePath) {
                // Non-images with file path: send filepath as text
                console.log('Adding file path as text:', attachment.filePath);
                contentParts.push({
                    type: 'text',
                    text: attachment.filePath,
                });
            } else if (attachment.dataUrl) {
                // Fallback: send as FileUIPart with data URL
                const filePart: FileUIPart = {
                    type: 'file',
                    mediaType: mt === 'application/json' || mt.startsWith('text/') ? 'text/plain' : mt,
                    url: attachment.dataUrl,
                    filename: attachment.file.name,
                };
                console.log('Adding fallback file part:', filePart);
                contentParts.push(filePart);
            } else {
                console.warn('Attachment has no dataUrl or filePath:', attachment.file.name);
            }
        }

        const userMessage = {
            role: 'user' as const,
            parts: contentParts,
        };

        // Clear input and images immediately for better UX
        setInput('');
        setAttachedFiles([]);
        setIsLoading(true);
        // Follow bottom when user submits so the new message and streaming response stay visible
        setFollowBottom(true);
        requestAnimationFrame(() => scrollToBottom('instant'));

        // Convert ToolSelectionMode to array for API
        const toolsForApi = selectedTools === AUTO_TOOL_SELECTION ? [AUTO_TOOL_SELECTION] : selectedTools;

        try {
            if (isSteering) {
                // Steer the in-flight generation; falls back to a normal turn
                // server-side if it just finished.
                await chatThreadManager.steerGeneration(threadToUse.id, selectedModel, userMessage, {
                    tools: toolsForApi,
                });
            } else {
                // Send user message and trigger response generation in a single WebSocket request
                await chatThreadManager.generateResponse(threadToUse.id, selectedModel, userMessage, {
                    tools: toolsForApi,
                    fromQuickChat: true,
                    hummingbirdContext: includeContextRef.current
                        ? {
                              frontApp: frontAppContextRef.current,
                              traversal: traversalResultRef.current,
                          }
                        : undefined,
                });
            }

            // Keep focus on input for continued conversation
            setTimeout(() => {
                if (textAreaRef.current) {
                    textAreaRef.current.focus();
                }
            }, 100);
        } catch (error) {
            console.error('Quick chat error:', error);
            // A failed steer must not flip the loading state — the original
            // generation is still streaming server-side.
            if (!isSteering) {
                setIsLoading(false);
            }
        }
    };

    return (
        <div
            className={`h-screen w-screen bg-transparent border border-border overflow-hidden flex flex-col relative ${isMac ? 'rounded-[26px] shadow-2xl' : ''} ${
                clickThrough ? 'opacity-60' : ''
            }`}
        >
            {/* Background layer for transparent windows */}
            <div
                className={`absolute inset-0 bg-background/80 ${isMac ? 'rounded-[26px]' : ''}`}
                style={{ backdropFilter: 'blur(18px)', WebkitBackdropFilter: 'blur(18px)' }}
            />

            {/* Header with controls - Fixed at top */}
            <div
                className="flex items-center justify-between px-3 py-2 bg-background/80 flex-shrink-0 relative z-10"
                style={{ WebkitAppRegion: isModelSelectOpen ? 'no-drag' : 'drag' } as React.CSSProperties}
            >
                <span className="text-sm font-medium text-muted-foreground">
                    {clickThrough ? 'Quick Chat · ambient (press shortcut to wake)' : 'Quick Chat'}
                </span>
                <div className="flex items-center gap-1" style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}>
                    <Button
                        size="icon"
                        variant="ghost"
                        className="h-6 w-6"
                        onClick={toggleClickThrough}
                        title={
                            clickThrough
                                ? 'Disable click-through (also: press the QuickChat shortcut)'
                                : 'Enable click-through (window stays visible but ignores mouse)'
                        }
                    >
                        {clickThrough ? <EyeOffIcon className="h-3 w-3" /> : <EyeIcon className="h-3 w-3" />}
                    </Button>
                    <Button size="icon" variant="ghost" className="h-6 w-6" onClick={handleNewChat} title="New chat">
                        <PlusIcon className="h-3 w-3" />
                    </Button>
                    <Button size="icon" variant="ghost" className="h-6 w-6" onClick={() => handleExpand(currentThread?.id)} title="Expand to main window">
                        <ExpandIcon className="h-3 w-3" />
                    </Button>
                    <Button size="icon" variant="ghost" className="h-6 w-6" onClick={handleClose} title="Close (Esc)">
                        <XIcon className="h-3 w-3" />
                    </Button>
                </div>
            </div>

            {/* Codex-style pre-permission modal. Mounts inside QuickChat so
                it dims only this window; the in-window flow keeps the user
                in context instead of throwing them at System Settings cold. */}
            <AccessibilityRequestModal open={needsAxPermission && axStatus !== 'granted'} onDismiss={() => setNeedsAxPermission(false)} appName="QuickChat" />

            {/* Messages area - Scrollable middle section */}
            <div className="flex-1 min-h-0 overflow-hidden bg-background/80 relative z-10">
                {currentThread && currentThread.messages && currentThread.messages.length > 0 ? (
                    <div className="h-full overflow-y-auto overflow-x-hidden px-2 py-2" ref={messagesContainerRef}>
                        <div ref={messagesContentRef} className="space-y-2 pb-4">
                            {currentThread.messages.map((message, index) => {
                                // Hide message that is being retried and all messages after it (optimistic UI)
                                // This implements the expected behavior:
                                // - For retry of assistant message: that message and all following messages should disappear
                                // - For retry of user message (which actually retries the next assistant): same behavior
                                if (retryingMessageIndex !== -1 && index >= retryingMessageIndex) {
                                    return null;
                                }
                                const isLastMessage = index === currentThread.messages.length - 1;
                                // Pre-compute nextAssistantMessage for user messages
                                let nextAssistantMessage: ChatMessage | undefined;
                                if (message.message.role === 'user') {
                                    for (let i = index + 1; i < currentThread.messages.length; i++) {
                                        const candidate = currentThread.messages[i];
                                        if (candidate.message.role === 'user') break;
                                        if (candidate.message.role === 'assistant') {
                                            nextAssistantMessage = candidate;
                                            break;
                                        }
                                    }
                                }
                                return (
                                    <ChatMessageCard
                                        key={message.id}
                                        threadId={currentThread.id}
                                        threadModel={currentThread.model}
                                        enableArtifacts={currentThread.enableArtifacts}
                                        isLastMessage={isLastMessage}
                                        nextAssistantMessage={nextAssistantMessage}
                                        message={message}
                                        isLoading={isLoading}
                                        selectedModel={selectedModel}
                                        selectedTools={selectedTools}
                                        isDeleting={deletingMessageIds.has(message.id)}
                                        onEditRequest={({ text, fileParts }) => {
                                            setInput(text);
                                            setAttachedFiles(filePartsToAttachments(fileParts ?? []));
                                            // Focus input for editing
                                            setTimeout(() => {
                                                if (textAreaRef.current) {
                                                    textAreaRef.current.focus();
                                                    const len = textAreaRef.current.value.length;
                                                    textAreaRef.current.setSelectionRange(len, len);
                                                }
                                            }, 0);
                                        }}
                                        onRetryStart={messageId => {
                                            setRetryingMessageId(messageId);
                                            setIsLoading(true);
                                        }}
                                    />
                                );
                            })}
                            {(isLoading || retryingMessageId) &&
                                currentThread.messages.length > 0 &&
                                (retryingMessageId || currentThread.messages[currentThread.messages.length - 1].message.role === 'user') && <TypingIndicator />}
                            <div ref={messagesEndRef} />
                        </div>
                    </div>
                ) : (
                    <div className="h-full flex items-center justify-center">
                        <div className="text-center text-muted-foreground">
                            <p className="text-sm">Start a conversation...</p>
                        </div>
                    </div>
                )}
            </div>

            {/* Scroll-to-bottom floater */}
            {hasOverflow && !followBottom && (
                <Button
                    onClick={() => {
                        setFollowBottom(true);
                        scrollToBottom('smooth');
                    }}
                    title="Scroll to bottom"
                    size="icon"
                    variant="outline"
                    className="scroll-to-bottom-button absolute w-10 h-10 rounded-full left-1/2 -translate-x-1/2 z-10 border border-border/60 bg-background/70 text-foreground/80 shadow-2xl transition-transform duration-200 hover:scale-110 hover:text-foreground supports-[backdrop-filter]:backdrop-blur-lg dark:border-white/10 dark:bg-background/30 dark:text-white/80"
                    style={{ bottom: `${inputHeight + 12}px` }}
                >
                    <ArrowDown className="w-4 h-4" />
                </Button>
            )}

            {/* Input area - Always fixed at bottom */}
            <div className="flex-shrink-0 bg-background/80 relative z-10" ref={inputContainerRef}>
                {sanitizedGenerationError && (
                    <div className="px-2 pt-2">
                        <div className="flex items-start gap-2 rounded-lg border border-destructive/40 bg-destructive/10 px-3 py-2 text-xs text-destructive">
                            <AlertTriangle className="mt-0.5 h-3.5 w-3.5 flex-shrink-0" />
                            <div className="flex-1">
                                <p className="text-[13px] font-medium">{t('errors.generationError')}</p>
                                <p className="text-[11px] text-destructive/90 whitespace-pre-wrap break-words">{sanitizedGenerationError}</p>
                            </div>
                            <button
                                type="button"
                                aria-label={t('common.close')}
                                className="rounded-full p-1 text-destructive transition-colors hover:bg-destructive/10"
                                onClick={() => setGenerationError(null)}
                            >
                                <XIcon className="h-3 w-3" />
                            </button>
                        </div>
                    </div>
                )}

                {/* Input form */}
                <div className="p-2 pt-0">
                    <HummingbirdAppChip
                        front={frontAppContext}
                        traversal={traversalResult}
                        iconDataUrl={appIconDataUrl}
                        included={includeContext}
                        onToggle={() => setIncludeContext(v => !v)}
                    />
                    <PromptInput
                        onSubmit={e => {
                            e.preventDefault();
                            sendMessage();
                        }}
                        className="bg-transparent"
                    >
                        <PromptInputAttachments attachments={attachedFiles} onRemove={handleRemoveFile} />
                        <PromptInputTextarea
                            ref={textAreaRef}
                            value={input}
                            onChange={e => setInput(e.target.value)}
                            onImagePaste={(file, dataUrl) => handleFileSelect(file, dataUrl, file.type || 'image/png')}
                            placeholder={
                                models.length === 0
                                    ? 'No models available. Please configure providers first.'
                                    : !selectedModel
                                      ? 'Please select a model first...'
                                      : includeContext && frontAppContext?.appName
                                        ? `Chat with ${frontAppContext.appName}…`
                                        : t('chat.typing')
                            }
                            disabled={!selectedModel || models.length === 0}
                            className="min-h-[3rem] max-h-[4rem] text-sm resize-none"
                            submitKey={settings?.keybindings?.sendMessage}
                            useSystemCaret={settings?.ui?.useSystemCaret}
                        />
                        <PromptInputToolbar className="px-2 py-1">
                            <PromptInputTools className="gap-1">
                                <PromptInputFileUpload
                                    onFileSelect={handleFileSelect}
                                    disabled={!selectedModel || isLoading}
                                    accept="image/*,.pdf,.doc,.docx,.txt,.md,.json,.csv"
                                    maxSizeInMB={10}
                                />
                                <ToolSelectorAction
                                    selectedTools={selectedTools}
                                    onChange={handleSelectedToolsChange}
                                    selectedMCPServers={selectedMCPServers}
                                    onMCPServersChange={setSelectedMCPServers}
                                    onOpenChange={handleToolSelectorOpenChange}
                                />
                                <SafePromptInputModelCombobox
                                    value={selectedModel}
                                    onValueChange={handleModelSelect}
                                    open={isModelSelectOpen}
                                    onOpenChange={handleModelSelectOpenChange}
                                    models={modelOptions}
                                    placeholder="Select model..."
                                    emptyText="No models available"
                                />
                            </PromptInputTools>
                            <PromptInputSubmit
                                className="h-7 w-7 absolute right-1.5 bottom-1.5 rounded-md"
                                status={generationError ? 'error' : isLoading ? 'streaming' : 'ready'}
                                disabled={!selectedModel || (!input.trim() && attachedFiles.length === 0)}
                            />
                        </PromptInputToolbar>
                    </PromptInput>
                </div>
            </div>
        </div>
    );
}
