import { useState, useEffect, useRef, useCallback, useMemo, useLayoutEffect } from 'react';
import { toast } from 'sonner';
import useSWR, { useSWRConfig } from 'swr';
import { useNavigate, useParams } from 'react-router-dom';
import { useAtom } from 'jotai';
import { newChatThreadManager as chatThreadManager, ChatThreadWithMessages, ChatThread, ChatMessage } from '@/lib/newChatThreads';
import { ConversationTimeline } from '@/components/ConversationTimeline';
import { VirtualizedMessageList, VirtualizedMessageListHandle } from '@/components/VirtualizedMessageList';
import { AgentCrewPanel } from '@/components/AgentCrewPanel';
import { chatApiClient } from '@/services';
import { BroadcastMessage } from '@/services';
import type {
    ToolAnalysisStage,
    ToolAnalysisProgressData,
    SkillAnalysisStage,
    SkillAnalysisProgressData,
    MemoryRetrievalStage,
    MemoryRetrievalProgressData,
    RetrievedMemory,
    QueuedMessage,
    SkillExtractionStage,
    SkillExtractionProgressData,
    ExtractedSkillInfo,
} from '@/types/chat';
import { useI18n, useSettings, usePrompts, useSkills, useMCPServers, useMCPClientTools, useThreadTodos } from '@/hooks';
import { TypingIndicator } from '@/components/TypingIndicator';
import { TodoListIndicator } from '@/components/TodoListIndicator';
import { AlertTriangle, ArrowDown, Pencil, XIcon, Gauge, Clock, Trash2, ArrowUpIcon } from 'lucide-react';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { QuoteDisplay } from '@/components/QuoteDisplay';
import { fileQuoteAtom, formatQuoteForSubmission } from '@/atoms/quote';
import { composerPrefillAtom } from '@/atoms/composerPrefill';
import { appshotHiddenContextsAtom, pendingAppshotAtom, serialiseAppshotContexts } from '@/atoms/appshot';
import { PromptInputTextareaRef } from '@/components/ai-elements/prompt-input';
import { ChatComposer } from '@/components/ChatComposer';
import { ModelWithProvider } from '@/services';
import { FileUIPart, TextUIPart, isToolUIPart, ToolUIPart } from 'ai';
import { PendingApprovalCards } from '@/components/PendingApprovalCards';

function escapeRegExp(value: string): string {
    return value.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
}
import { Suggestions, Suggestion } from '@/components/ai-elements/suggestion';
import { Button } from '@/components/ui/button';
import { filePartsToAttachments, type AttachmentDraft } from '@/lib/attachmentUtils';
import { AUTO_SKILL_SELECTION, type SkillSelectionMode } from '@/components/SkillSelectorAction';
import { type ReasoningEffort } from '@/components/ReasoningEffortAction';
import { DebugPanelToggle } from '@/components/DebugPanelToggle';
import { DebugPanel } from '@/components/DebugPanel';
import type { ExtendedToolSelectionMode, ToolKey } from '@/constants/tools';
import { sortToolKeys, AUTO_TOOL_SELECTION, ALL_TOOL_KEYS } from '@/constants/tools';
import { useReveal } from '@/contexts/useRevealContext';
import { useArtifactWorkspaceContext } from '@/contexts/useArtifactWorkspaceContext';
import { useChristmas } from '@/contexts/ChristmasContext';
import { CHRISTMAS_MARKER, SnowAccumulation } from '@/components/ChristmasEffects';
import { threadStates } from '@/lib/threadState';
import { cn } from '@/lib/utils';
import { PromptsPicker, type PickerSelectResult, type BuiltInCommand } from '@/components/PromptsPicker';
import { WorkspaceFilesPicker } from '@/components/WorkspaceFilesPicker';
import { useACPCommands, usePluginCommands } from '@/hooks';
import { PluginStatusBarInline } from '@/components/PluginStatusBar';
import { settingsSyncClient } from '@/lib/settingsSync';
import { pluginsApiClient } from '@/services/pluginsApiClient';

const extractResponseBodyError = (responseBodyJson: string): string | null => {
    // Fix invalid JSON escape sequences (e.g., \` which is not valid in JSON)
    // JSON only allows: \", \\, \/, \b, \f, \n, \r, \t, \uXXXX
    const fixedJson = responseBodyJson.replace(/\\([^"\\/bfnrtu])/g, '$1');

    try {
        const parsed = JSON.parse(fixedJson);
        if (parsed?.error?.message) {
            const msg = parsed.error.message;
            const metadata = parsed.error.metadata;
            if (metadata?.raw) {
                // Try to parse the nested raw JSON as well
                try {
                    const rawParsed = JSON.parse(metadata.raw.replace(/\\([^"\\/bfnrtu])/g, '$1'));
                    if (rawParsed?.error?.message) {
                        return `${msg}\n${rawParsed.error.message}`;
                    }
                } catch {
                    // If nested parse fails, just return the raw string
                    return `${msg}\n${metadata.raw}`;
                }
                return `${msg}\n${metadata.raw}`;
            }
            return msg;
        }
        if (parsed?.error && typeof parsed.error === 'string') {
            return parsed.error;
        }
        if (parsed?.message) {
            return parsed.message;
        }
    } catch {
        // Not valid JSON, return null
    }
    return null;
};

const sanitizeGenerationError = (rawError: string, fallback: string): string => {
    if (!rawError) return fallback;

    // Try to extract meaningful error from responseBody first
    const responseBodyMatch = rawError.match(/responseBody:\s*'([^']+)'/);
    if (responseBodyMatch) {
        const extracted = extractResponseBodyError(responseBodyMatch[1]);
        if (extracted) {
            return extracted;
        }
    }

    // Also try responseBody with double quotes or as raw JSON
    const responseBodyMatch2 = rawError.match(/responseBody:\s*"([^"]+)"/);
    if (responseBodyMatch2) {
        const extracted = extractResponseBodyError(responseBodyMatch2[1].replace(/\\"/g, '"'));
        if (extracted) {
            return extracted;
        }
    }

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

interface ChatProps {
    currentThread?: ChatThreadWithMessages | null;
    models?: Array<ModelWithProvider>;
    selectedModel?: string;
    setSelectedModel?: (model: string) => void;
    isLoading?: boolean;
    setIsLoading?: (loading: boolean) => void;
    loadModels?: () => void;
    onShowShadowChange?: (showShadow: boolean) => void;
    updateThread?: (updater: (thread: ChatThreadWithMessages) => ChatThreadWithMessages) => void;
    deletingMessageIds?: Set<string>;
    subagentMessages?: Map<string, import('@/types/streaming').SubagentMessage>;
}

/** Wrapper for unified debug panel */
function DebugPanelWrapper() {
    return <DebugPanel />;
}

export function Chat({
    models,
    setSelectedModel,
    currentThread,
    selectedModel = '',
    setIsLoading = () => {},
    onShowShadowChange,
    updateThread,
    deletingMessageIds,
    subagentMessages,
}: ChatProps) {
    const { t } = useI18n();
    const { settings } = useSettings();
    const { mutate: globalMutate } = useSWRConfig();
    const { messagesVisible, inputVisible, fadeDuration, immediate } = useReveal();
    const { mcpServers } = useMCPServers();
    const { mcpTools: allMcpTools } = useMCPClientTools();
    // Get enabled MCP server IDs and tool IDs
    const enabledMCPServerNames = useMemo(() => new Set(mcpServers.filter(s => s.enabled).map(s => s.name)), [mcpServers]);
    const allEnabledMCPServerIds = useMemo(() => mcpServers.filter(s => s.enabled).map(s => s.id), [mcpServers]);
    const enabledMCPToolIds = useMemo(
        () => allMcpTools.filter(t => enabledMCPServerNames.has(t.serverName)).map(t => t.id),
        [allMcpTools, enabledMCPServerNames]
    );
    const {
        updateStreamingFile,
        removeStreamingFile,
        clearStreamingFiles,
        selectFile,
        isOpen: isArtifactSidebarOpen,
        workspaceId,
        fileTree,
        setSendMessage,
        setIsGenerating,
    } = useArtifactWorkspaceContext();

    const { threadId } = useParams<{ threadId: string }>();
    const navigate = useNavigate();
    const [input, setInput] = useState('');
    const [localIsLoading, setLocalIsLoading] = useState(false);
    const [generationError, setGenerationError] = useState<string | null>(null);
    const [attachedFiles, setAttachedFiles] = useState<AttachmentDraft[]>([]);
    const [slashSelectedSkills, setSlashSelectedSkills] = useState<Array<{ id: string; name: string }>>([]);
    const [selectedTools, setSelectedTools] = useState<ExtendedToolSelectionMode>([]);
    const [toolsCompactView, setToolsCompactView] = useState(false);
    const userHasModifiedToolsRef = useRef(false);
    const prevModelSupportedToolsRef = useRef(false);

    // Helper to get default tool selection from settings
    const getDefaultToolSelection = useCallback((): ExtendedToolSelectionMode => {
        const defaultSetting = settings?.chat?.defaultToolSelection ?? 'auto';
        switch (defaultSetting) {
            case 'auto':
                return AUTO_TOOL_SELECTION;
            case 'all':
                // Include all built-in tools and enabled MCP tools
                return [...ALL_TOOL_KEYS, ...enabledMCPToolIds];
            case 'none':
                return [];
            default:
                return AUTO_TOOL_SELECTION;
        }
    }, [settings?.chat?.defaultToolSelection, enabledMCPToolIds]);

    // Helper to get default skill selection from settings
    const getDefaultSkillSelection = useCallback((): SkillSelectionMode => {
        const defaultSetting = settings?.chat?.defaultSkillSelection ?? 'auto';
        switch (defaultSetting) {
            case 'auto':
                return AUTO_SKILL_SELECTION;
            case 'all':
                // Will be handled by returning undefined - let component select all
                return [];
            case 'none':
                return [];
            default:
                return AUTO_SKILL_SELECTION;
        }
    }, [settings?.chat?.defaultSkillSelection]);
    const [selectedMCPServers, setSelectedMCPServers] = useState<string[]>([]);
    const [reasoningEffort, setReasoningEffort] = useState<ReasoningEffort>('medium');
    const [editingTargetId, setEditingTargetId] = useState<string | null>(null);
    const [retryingMessageId, setRetryingMessageId] = useState<string | null>(null);
    // Queued messages submitted while generation is in progress
    const [queuedMessages, setQueuedMessages] = useState<QueuedMessage[]>([]);
    // Ref to track current queuedMessages for thread switching (avoids dependency cycle in effect)
    const queuedMessagesRef = useRef<QueuedMessage[]>([]);
    queuedMessagesRef.current = queuedMessages;
    // File quote for referencing code from file preview
    const [fileQuote, setFileQuote] = useAtom(fileQuoteAtom);
    // Memoize the index of the message being retried to avoid O(n^2) lookups in render
    const retryingMessageIndex = useMemo(() => {
        if (!retryingMessageId || !currentThread?.messages) return -1;
        return currentThread.messages.findIndex(m => m.id === retryingMessageId);
    }, [retryingMessageId, currentThread?.messages]);

    // Memoize visible messages (filtered by retry state) for virtualization
    // Also return empty array when thread ID doesn't match URL to prevent showing stale messages during switch
    const visibleMessages = useMemo(() => {
        // Don't render messages from stale thread data during switch (prevents flicker)
        if (currentThread?.id !== threadId) return [];
        if (!currentThread?.messages) return [];
        if (retryingMessageIndex === -1) return currentThread.messages;
        return currentThread.messages.slice(0, retryingMessageIndex);
    }, [currentThread?.id, currentThread?.messages, retryingMessageIndex, threadId]);

    const [inputHeight, setInputHeight] = useState(0);
    const [toolAnalysisStage, setToolAnalysisStage] = useState<ToolAnalysisStage | null>(null);
    const [toolAnalysisMessage, setToolAnalysisMessage] = useState<string | null>(null);
    const [toolAnalysisSelectedTools, setToolAnalysisSelectedTools] = useState<string[]>([]);
    const [skillAnalysisStage, setSkillAnalysisStage] = useState<SkillAnalysisStage | null>(null);
    const [skillAnalysisMessage, setSkillAnalysisMessage] = useState<string | null>(null);
    const [skillAnalysisSelectedSkills, setSkillAnalysisSelectedSkills] = useState<string[]>([]);
    const [memoryRetrievalStage, setMemoryRetrievalStage] = useState<MemoryRetrievalStage | null>(null);
    const [memoryRetrievalMessage, setMemoryRetrievalMessage] = useState<string | null>(null);
    const [retrievedMemories, setRetrievedMemories] = useState<RetrievedMemory[]>([]);
    // Skill extraction state (auto-extract skills from long tasks)
    const [skillExtractionByMessageId, setSkillExtractionByMessageId] = useState<
        Map<string, { stage: SkillExtractionStage; message: string; extractedSkill?: ExtractedSkillInfo }>
    >(new Map());
    // Image generation placeholder state. Tracks WHICH thread is generating an
    // image (not a bare boolean) so the placeholder never leaks into other
    // threads when switching, and reappears when switching back mid-generation.
    const [imageGeneratingThreadId, setImageGeneratingThreadId] = useState<string | null>(null);
    const isImageGenerating = imageGeneratingThreadId != null && imageGeneratingThreadId === threadId;
    // Context compaction state
    const [isCompacting, setIsCompacting] = useState(false);
    const [compactionInfo, setCompactionInfo] = useState<{ compactedCount: number; savedTokens: number } | null>(null);
    // Context usage state
    const [contextUsage, setContextUsage] = useState<{ usagePercent: number; totalTokens: number; contextWindow: number } | null>(null);
    // Todo list from hook - extracts from message history
    const uiMessages = useMemo(() => currentThread?.messages?.map(m => m.message), [currentThread?.messages]);
    const { todos, updateTodos, clearRealtimeTodos, clearTodos } = useThreadTodos(uiMessages, threadId);

    // Quick reply suggestions - only show if the LAST assistant message has suggestions
    const quickReplySuggestions = useMemo(() => {
        if (!visibleMessages.length || localIsLoading) return [];
        // Find the last assistant message
        for (let i = visibleMessages.length - 1; i >= 0; i--) {
            const msg = visibleMessages[i];
            if (msg.message.role === 'assistant') {
                // Return suggestions only if this last assistant message has them
                return msg.metadata?.suggestions?.length ? msg.metadata.suggestions : [];
            }
        }
        return [];
    }, [visibleMessages, localIsLoading]);

    const textAreaRef = useRef<PromptInputTextareaRef>(null);
    const messagesContainerRef = useRef<HTMLDivElement>(null);
    const virtualizedListRef = useRef<VirtualizedMessageListHandle>(null);
    const inputContainerRef = useRef<HTMLDivElement>(null);
    const [followBottom, setFollowBottom] = useState(true);
    const followBottomRef = useRef(followBottom);
    followBottomRef.current = followBottom;
    const lastVirtualizedScrollTopRef = useRef(0);
    const updateFollowBottom = useCallback((next: boolean) => {
        followBottomRef.current = next;
        setFollowBottom(next);
    }, []);

    // Conversation Timeline state
    const [showTimeline, setShowTimeline] = useState(false);
    const [currentVisibleMessageId, setCurrentVisibleMessageId] = useState<string | null>(null);

    // True when this Chat mount is the destination of Main.tsx's new-chat
    // handshake. Detected by looking at the SWR-cached thread for a user
    // message with the `fromNewChatPreview` metadata flag — Main.tsx pre-
    // warms the cache with that flagged optimistic message before navigate.
    // Captured once via lazy init so the value is stable for the lifetime
    // of Chat (the threadId-change useEffect below reuses this captured
    // value rather than re-deriving — re-deriving would be racy since the
    // cache flips to the real message after the swap, and the real message
    // does not carry the flag).
    const { cache: swrCacheForInit } = useSWRConfig();
    const [isNewChatArrival] = useState<boolean>(() => {
        const entry = swrCacheForInit.get(`thread-${threadId}`);
        const cached = (entry as { data?: ChatThreadWithMessages } | undefined)?.data;
        const firstUserMessage = cached?.messages?.find(m => m.message.role === 'user');
        return Boolean(firstUserMessage?.metadata?.fromNewChatPreview);
    });

    // Thread content visibility state - used to hide content during thread switch to prevent flicker.
    // Initialize as false (default) EXCEPT when arriving via the new-chat handshake from
    // src/pages/Main.tsx — in that case the preview already animated into view and the user
    // expects to immediately see the user message slide leftward as the floating artifact bar
    // appears. A fade-in opacity transition would mask that slide.
    const [threadContentReady, setThreadContentReady] = useState<boolean>(isNewChatArrival);
    const [threadContentReadyThreadId, setThreadContentReadyThreadId] = useState<string | undefined>(() => (isNewChatArrival ? threadId : undefined));

    // Stable callback for VirtualizedMessageList — its useLayoutEffect treats this as a
    // dependency, so an inline arrow re-fires the effect on every Chat render.
    const handleInitialScrollComplete = useCallback(() => {
        setThreadContentReady(true);
        setThreadContentReadyThreadId(threadId);
    }, [threadId]);

    // Track whether initial scroll has been done for the current thread
    const hasScrolledRef = useRef(false);

    // Notify plugins when thread is activated
    useEffect(() => {
        if (threadId) {
            chatApiClient.activateThread(threadId).catch(err => {
                console.error('[Chat] Failed to activate thread:', err);
            });
        }
    }, [threadId]);

    // Reset thread content visibility state when switching threads.
    // Gated by `lastResetThreadIdRef` so it runs ONCE per threadId, not on
    // every render: clearRealtimeTodos is a dep but its reference can change
    // when uiMessages updates (e.g., when the user message is added), and a
    // re-fire would flip threadContentReady back to false — making the just-
    // added user message disappear under the opacity-0 state.
    const lastResetThreadIdRef = useRef<string | undefined>(undefined);
    useLayoutEffect(() => {
        if (lastResetThreadIdRef.current === threadId) return;
        lastResetThreadIdRef.current = threadId;

        // Don't hide content when arriving via the new-chat handshake — the
        // preview already showed the user message and we want the leftward
        // slide animation triggered by the floating artifact bar to be
        // visible (not masked by a fade-in).
        setThreadContentReady(isNewChatArrival);
        setThreadContentReadyThreadId(isNewChatArrival ? threadId : undefined);
        hasScrolledRef.current = isNewChatArrival;
        lastVirtualizedScrollTopRef.current = 0;
        updateFollowBottom(true);
        // Clear tool/skill analysis and memory retrieval state
        setToolAnalysisStage(null);
        setToolAnalysisMessage(null);
        setToolAnalysisSelectedTools([]);
        setSkillAnalysisStage(null);
        setSkillAnalysisMessage(null);
        setSkillAnalysisSelectedSkills([]);
        setMemoryRetrievalStage(null);
        setMemoryRetrievalMessage(null);
        setRetrievedMemories([]);
        // Clear context compaction state
        setIsCompacting(false);
        setCompactionInfo(null);
        // Clear realtime todos to prevent cross-thread leakage
        clearRealtimeTodos();
        // isNewChatArrival is captured via useState lazy init at first render
        // and is stable for the lifetime of this component — intentionally not
        // a dep, so this reset effect runs only on actual threadId changes.
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [threadId, clearRealtimeTodos, updateFollowBottom]);

    // Listen for plugin settings changes and reload the plugin
    useEffect(() => {
        const unsubscribe = settingsSyncClient.addSettingsListener(async message => {
            if (message.type === 'plugin_settings_updated') {
                const { id } = message.data;
                try {
                    // Get plugin info to check if it's enabled
                    const plugin = await pluginsApiClient.getPlugin(id);
                    if (plugin?.enabled) {
                        // Reload plugin by disabling and re-enabling
                        await pluginsApiClient.disablePlugin(id);
                        await pluginsApiClient.enablePlugin(id);
                        // Re-trigger thread.activated hook to update plugin UI (e.g., status bar)
                        if (threadId) {
                            await chatApiClient.activateThread(threadId);
                        }
                    }
                } catch (err) {
                    console.error(`[Chat] Failed to reload plugin ${id}:`, err);
                }
            }
        });

        return unsubscribe;
    }, [threadId]);

    // Prompts picker state
    const [promptsPickerOpen, setPromptsPickerOpen] = useState(false);
    const [promptsSearchValue, setPromptsSearchValue] = useState('');
    const { prompts } = usePrompts();
    const { enabledSkills } = useSkills();
    const enabledSkillsByName = useMemo(() => {
        const map = new Map<string, { id: string; name: string }>();
        for (const skill of enabledSkills) {
            map.set(skill.name, { id: skill.id, name: skill.name });
        }
        return map;
    }, [enabledSkills]);
    // Ref to store pending prompt content for immediate submission (bypasses async state update)
    const pendingPromptContentRef = useRef<string | null>(null);
    // Same idea for attachments — used by the new-chat hero auto-submit handshake
    const pendingAttachmentsRef = useRef<AttachmentDraft[] | null>(null);
    // Ref to store sendMessage function for stable callback reference
    const sendMessageRef = useRef<() => void>(() => {});

    // Workspace files picker state
    const [filesPickerOpen, setFilesPickerOpen] = useState(false);
    const [filesSearchValue, setFilesSearchValue] = useState('');

    // Christmas easter egg
    const { enableChristmasForThread, setCurrentThread } = useChristmas();
    const sanitizedGenerationError = useMemo(() => {
        if (!generationError) return null;
        return sanitizeGenerationError(generationError, t('errors.generationError'));
    }, [generationError, t]);

    // Check if current model supports reasoning
    const selectedModelSupportsReasoning = useMemo(() => {
        if (!selectedModel || !models) return false;
        const model = models.find(m => `${m.providerId}:${m.id}` === selectedModel);
        return model?.capabilities?.reasoning === true;
    }, [selectedModel, models]);

    // Check if current model supports tools (native function calling or via XML middleware)
    const selectedModelSupportsTools = useMemo(() => {
        if (!selectedModel || !models) return false;
        const model = models.find(m => `${m.providerId}:${m.id}` === selectedModel);
        return model?.capabilities?.functionCalling === true || model?.capabilities?.functionCallingViaXml === true;
    }, [selectedModel, models]);

    // Extract provider info from selected model to check if it's ACP
    const selectedProviderInfo = useMemo(() => {
        if (!selectedModel || !models) return { providerId: null, isAcp: false };
        const model = models.find(m => `${m.providerId}:${m.id}` === selectedModel);
        if (!model) return { providerId: null, isAcp: false };
        return {
            providerId: model.providerId,
            isAcp: model.providerType === 'acp',
        };
    }, [selectedModel, models]);

    // Fetch ACP commands if the current provider is ACP
    const { commands: acpCommands } = useACPCommands(threadId ?? null, selectedProviderInfo.providerId, selectedProviderInfo.isAcp);

    // Fetch plugin commands
    const { commands: pluginCommands, executeCommand: executePluginCommand } = usePluginCommands();

    // Built-in commands
    const builtInCommands = useMemo<BuiltInCommand[]>(() => [{ id: 'compact', description: t('chat.compact.commandDescription') }], [t]);

    // Memoize model change handler
    const handleModelChange = useCallback(
        (value: string) => {
            setSelectedModel?.(value);
            // Clear any previous generation error when model changes
            setGenerationError(null);
        },
        [setSelectedModel]
    );

    // Stable reference for messages existence check (avoids re-triggering effect on every currentThread change)
    const messagesLength = currentThread?.messages?.length ?? 0;

    // When messages are loaded for the current thread, handle content visibility
    // Note: Scroll to bottom is now handled by VirtualizedMessageList's onInitialScrollComplete callback
    useEffect(() => {
        // Only proceed if we haven't scrolled yet and currentThread matches the URL threadId
        if (!hasScrolledRef.current && currentThread?.id === threadId && currentThread?.messages) {
            hasScrolledRef.current = true;

            // Empty thread - show content immediately (VirtualizedMessageList will handle scroll for non-empty)
            if (currentThread.messages.length === 0) {
                setThreadContentReady(true);
                setThreadContentReadyThreadId(threadId);
            }
            // For non-empty threads, VirtualizedMessageList will call onInitialScrollComplete
        }
        // Use messagesLength instead of currentThread?.messages to avoid unstable array reference dependency
        // threadContentReady is intentionally excluded - this effect sets it, shouldn't re-run when it changes
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [threadId, currentThread?.id, messagesLength]);

    // Christmas easter egg detection - check for marker in assistant messages
    useEffect(() => {
        if (!currentThread?.id || !currentThread?.messages || currentThread.messages.length === 0) return;

        // Check all assistant messages for the Christmas marker
        for (const msg of currentThread.messages) {
            if (msg.message.role !== 'assistant') continue;

            const textContent =
                msg.message.parts
                    ?.filter((part): part is TextUIPart => part.type === 'text')
                    .map(part => part.text)
                    .join('') || '';

            if (textContent.includes(CHRISTMAS_MARKER)) {
                enableChristmasForThread(currentThread.id);
                break;
            }
        }
    }, [currentThread?.id, currentThread?.messages, enableChristmasForThread]);

    // Update current thread in Christmas context when switching threads
    useEffect(() => {
        setCurrentThread(currentThread?.id ?? null);
    }, [currentThread?.id, setCurrentThread]);

    // Get or initialize thread state
    const getThreadState = useCallback((id: string) => {
        if (!threadStates.has(id)) {
            threadStates.set(id, {
                input: '',
                isLoading: false,
                attachedFiles: [],
                selectedTools: undefined, // undefined means user hasn't set tools yet, allowing auto-enable
                selectedMCPServers: [],
                reasoningEffort: 'medium',
                queuedMessages: [],
            });
        }
        return threadStates.get(id)!;
    }, []);

    // Save thread state
    const saveThreadState = useCallback(
        (
            id: string,
            state: Partial<{
                input: string;
                isLoading: boolean;
                attachedFiles: AttachmentDraft[];
                selectedTools: ExtendedToolSelectionMode;
                selectedMCPServers: string[];
                reasoningEffort: ReasoningEffort;
                queuedMessages: QueuedMessage[];
            }>
        ) => {
            const currentState = getThreadState(id);
            threadStates.set(id, { ...currentState, ...state });
        },
        [getThreadState]
    );

    const syncSlashSelectedSkillsFromInput = useCallback(
        (value: string) => {
            const tokenNames = Array.from(value.matchAll(/<([^>\n]+)>/g), match => match[1].trim()).filter(Boolean);
            const tokenNameSet = new Set(tokenNames);

            setSlashSelectedSkills(prev => {
                if (tokenNameSet.size === 0) {
                    return prev.length === 0 ? prev : [];
                }

                const next: Array<{ id: string; name: string }> = [];
                const seenNames = new Set<string>();

                for (const skill of prev) {
                    if (tokenNameSet.has(skill.name) && !seenNames.has(skill.name)) {
                        next.push(skill);
                        seenNames.add(skill.name);
                    }
                }

                for (const skillName of tokenNames) {
                    if (seenNames.has(skillName)) continue;
                    const matchedSkill = enabledSkillsByName.get(skillName);
                    if (!matchedSkill) continue;
                    next.push(matchedSkill);
                    seenNames.add(skillName);
                }

                if (next.length === prev.length && next.every((skill, index) => skill.id === prev[index].id && skill.name === prev[index].name)) {
                    return prev;
                }
                return next;
            });
        },
        [enabledSkillsByName]
    );

    // Track previous threadId to detect actual thread switches
    const prevThreadIdForStateRef = useRef<string | undefined>(undefined);
    const pendingServerLoadingSyncThreadRef = useRef<string | null>(null);

    // Load thread state when threadId changes
    useEffect(() => {
        const prevThreadId = prevThreadIdForStateRef.current;
        const isThreadSwitch = prevThreadId !== threadId;
        prevThreadIdForStateRef.current = threadId;

        if (threadId) {
            // Save queuedMessages to old thread before switching
            if (isThreadSwitch && prevThreadId) {
                saveThreadState(prevThreadId, { queuedMessages: queuedMessagesRef.current });
            }

            const state = getThreadState(threadId);
            // Check if currentThread has been updated to match the new threadId
            // This is important because currentThread updates asynchronously
            const isCurrentThreadSynced = currentThread?.id === threadId;

            // Check for pending state from QuickChat expand
            // eslint-disable-next-line @typescript-eslint/no-explicit-any
            const pendingState = (window as any).__pendingThreadState as
                | { threadId: string; selectedMCPServers?: string[]; selectedTools?: string[] | '__auto__' }
                | undefined;
            const hasPendingState = pendingState && pendingState.threadId === threadId;

            // Load tools from persisted thread data if available, otherwise use session state
            const persistedTools = isCurrentThreadSynced ? currentThread?.tools : undefined;
            const persistedToolsCompactView = isCurrentThreadSynced ? currentThread?.toolsCompactView : undefined;

            // Only reset input/loading/files/tools when actually switching threads
            // This prevents refetch-triggered currentThread updates from resetting localIsLoading
            // while user is in the middle of sending a message
            if (isThreadSwitch) {
                // Load reasoningEffort from session state on thread switch
                // (persisted effort from currentThread will be applied by a separate ref-guarded effect)
                setReasoningEffort(state.reasoningEffort ?? 'medium');
                setInput(state.input);
                syncSlashSelectedSkillsFromInput(state.input);
                // Use server-side isGenerating state only if currentThread matches the new threadId
                // Otherwise use cached state (defaults to false for new threads)
                const serverIsGenerating = isCurrentThreadSynced ? currentThread?.isGenerating : undefined;
                pendingServerLoadingSyncThreadRef.current = isCurrentThreadSynced ? null : threadId;
                setLocalIsLoading(serverIsGenerating ?? state.isLoading);
                setAttachedFiles(state.attachedFiles);

                // Apply pending state from QuickChat if available, otherwise use saved/default
                if (hasPendingState) {
                    // Apply MCP servers from QuickChat
                    if (pendingState.selectedMCPServers) {
                        setSelectedMCPServers(pendingState.selectedMCPServers);
                        saveThreadState(threadId, { selectedMCPServers: pendingState.selectedMCPServers });
                    } else {
                        setSelectedMCPServers(state.selectedMCPServers ?? []);
                    }
                    // Apply tools from QuickChat
                    if (pendingState.selectedTools !== undefined) {
                        setSelectedTools(pendingState.selectedTools);
                        saveThreadState(threadId, { selectedTools: pendingState.selectedTools });
                        userHasModifiedToolsRef.current = true;
                    } else {
                        // Prefer persisted tools from database, then session state, then default
                        setSelectedTools(persistedTools ?? state.selectedTools ?? getDefaultToolSelection());
                        userHasModifiedToolsRef.current = persistedTools !== undefined || state.selectedTools !== undefined;
                    }
                    // Clear pending state after applying
                    // eslint-disable-next-line @typescript-eslint/no-explicit-any
                    delete (window as any).__pendingThreadState;
                } else {
                    // Prefer persisted tools from database, then session state, then default from settings
                    setSelectedTools(persistedTools ?? state.selectedTools ?? getDefaultToolSelection());
                    setSelectedMCPServers(state.selectedMCPServers ?? []);
                    // If thread has persisted or saved tools state, mark as user-modified to prevent auto-switch
                    userHasModifiedToolsRef.current = persistedTools !== undefined || state.selectedTools !== undefined;
                }

                // Load tools compact view preference from database
                if (persistedToolsCompactView !== undefined) {
                    setToolsCompactView(persistedToolsCompactView);
                }

                // Restore queuedMessages from new thread's state
                setQueuedMessages(state.queuedMessages ?? []);
            }
        } else {
            // Save queuedMessages to old thread before clearing
            if (isThreadSwitch && prevThreadId) {
                saveThreadState(prevThreadId, { queuedMessages: queuedMessagesRef.current });
            }
            setInput('');
            setSlashSelectedSkills([]);
            setLocalIsLoading(false);
            setAttachedFiles([]);
            setSelectedTools(getDefaultToolSelection());
            setToolsCompactView(false);
            setSelectedMCPServers([]);
            userHasModifiedToolsRef.current = false;
            setReasoningEffort('medium');
            setQueuedMessages([]);
            pendingServerLoadingSyncThreadRef.current = null;
        }
    }, [
        threadId,
        getThreadState,
        saveThreadState,
        currentThread?.id,
        currentThread?.messages?.length,
        currentThread?.tools,
        currentThread?.toolsCompactView,
        currentThread?.isGenerating,
        getDefaultToolSelection,
        syncSlashSelectedSkillsFromInput,
    ]);

    useEffect(() => {
        if (!threadId || currentThread?.id !== threadId) return;
        if (pendingServerLoadingSyncThreadRef.current !== threadId) return;

        pendingServerLoadingSyncThreadRef.current = null;
        const serverIsGenerating = currentThread.isGenerating ?? false;
        setLocalIsLoading(serverIsGenerating);
        setIsLoading(serverIsGenerating);
        saveThreadState(threadId, { isLoading: serverIsGenerating });
    }, [threadId, currentThread?.id, currentThread?.isGenerating, setIsLoading, saveThreadState]);

    // Composer prefill from `alma://compose?...` deep links. The atom carries
    // a monotonic token so a fresh signal always re-fires even when the text
    // payload happens to repeat. Declared after the thread-switch effect so
    // it wins the setInput race when both fire in the same commit (e.g. user
    // clicks a link that targets a different thread).
    const [composerPrefill, setComposerPrefill] = useAtom(composerPrefillAtom);
    const consumedPrefillTokenRef = useRef<number | null>(null);
    useEffect(() => {
        if (!composerPrefill) return;
        if (consumedPrefillTokenRef.current === composerPrefill.token) return;
        consumedPrefillTokenRef.current = composerPrefill.token;
        setInput(composerPrefill.text);
        setComposerPrefill(null);
    }, [composerPrefill, setComposerPrefill]);

    // Pending Appshot — bound below (after handleFileSelect is in scope).
    const [pendingAppshot, setPendingAppshot] = useAtom(pendingAppshotAtom);
    const [appshotHiddenContexts, setAppshotHiddenContexts] = useAtom(appshotHiddenContextsAtom);
    const consumedAppshotTokenRef = useRef<number | null>(null);

    // Track if we've already applied persisted reasoning effort / tools for this thread
    const appliedPersistedReasoningForThreadRef = useRef<string | null>(null);
    // Track if we've already applied persisted tools for this thread to avoid re-applying on every currentThread update
    const appliedPersistedToolsForThreadRef = useRef<string | null>(null);

    // Separate effect to apply persisted tools when currentThread loads for the first time
    // This handles the case where currentThread?.tools loads after the initial thread switch
    useEffect(() => {
        // Only apply if:
        // 1. We have a threadId and currentThread is synced
        // 2. We haven't already applied persisted tools for this thread
        // 3. currentThread has tools data or toolsCompactView data
        if (threadId && currentThread?.id === threadId && appliedPersistedToolsForThreadRef.current !== threadId) {
            // Apply tools if available
            if (currentThread?.tools !== undefined && currentThread?.tools !== null) {
                appliedPersistedToolsForThreadRef.current = threadId;
                setSelectedTools(currentThread.tools);
                saveThreadState(threadId, { selectedTools: currentThread.tools });
                userHasModifiedToolsRef.current = true;
            }
            // Apply toolsCompactView if available
            if (currentThread?.toolsCompactView !== undefined && currentThread?.toolsCompactView !== null) {
                appliedPersistedToolsForThreadRef.current = threadId;
                setToolsCompactView(currentThread.toolsCompactView);
            }
        }
    }, [threadId, currentThread?.id, currentThread?.tools, currentThread?.toolsCompactView, saveThreadState]);

    // Separate effect to apply persisted reasoning effort when currentThread loads for the first time
    useEffect(() => {
        if (threadId && currentThread?.id === threadId && appliedPersistedReasoningForThreadRef.current !== threadId) {
            const persistedEffort = currentThread?.reasoningEffort as ReasoningEffort | undefined;
            if (persistedEffort !== undefined && persistedEffort !== null) {
                appliedPersistedReasoningForThreadRef.current = threadId;
                setReasoningEffort(persistedEffort);
                saveThreadState(threadId, { reasoningEffort: persistedEffort });
            }
        }
    }, [threadId, currentThread?.id, currentThread?.reasoningEffort, saveThreadState]);

    // Reset ref guards when switching to a new thread
    useEffect(() => {
        if (threadId !== appliedPersistedToolsForThreadRef.current) {
            appliedPersistedToolsForThreadRef.current = null;
        }
        if (threadId !== appliedPersistedReasoningForThreadRef.current) {
            appliedPersistedReasoningForThreadRef.current = null;
        }
    }, [threadId]);

    useEffect(() => {
        setGenerationError(null);
    }, [threadId]);

    // Fetch context usage when thread changes or model changes
    const hasMessages = (currentThread?.messages?.length ?? 0) > 0;
    const contextUsageKey = useMemo(
        () => (threadId && selectedModel && hasMessages ? ['context-usage', threadId, selectedModel] : null),
        [threadId, selectedModel, hasMessages]
    );

    const { data: contextUsageData } = useSWR<{ usagePercent: number; totalTokens: number; contextWindow: number }>(
        contextUsageKey,
        () => chatApiClient.getThreadContextUsage(threadId!, selectedModel),
        { revalidateOnFocus: false, dedupingInterval: 5000 }
    );

    // Update contextUsage state when SWR data changes
    useEffect(() => {
        if (contextUsageData) {
            setContextUsage({
                usagePercent: contextUsageData.usagePercent,
                totalTokens: contextUsageData.totalTokens,
                contextWindow: contextUsageData.contextWindow,
            });
        } else if (!contextUsageKey) {
            setContextUsage(null);
        }
    }, [contextUsageData, contextUsageKey]);

    // Focus input when component mounts
    useEffect(() => {
        if (textAreaRef.current) {
            textAreaRef.current.focus();
        }
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [textAreaRef.current]);

    useEffect(() => {
        // Focus input when currentThread becomes available
        if (currentThread && textAreaRef.current) {
            // Delay focus to wait for thread transition animation to complete
            const timer = setTimeout(() => {
                textAreaRef.current?.focus();
            }, 50);
            return () => clearTimeout(timer);
        }
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [currentThread?.id]);

    // Focus input when fileQuote is set
    useEffect(() => {
        if (fileQuote && textAreaRef.current) {
            textAreaRef.current.focus();
        }
    }, [fileQuote]);

    // Handle input changes and save to thread state
    const handleInputChange = useCallback(
        (value: string) => {
            setInput(value);
            if (threadId) {
                saveThreadState(threadId, { input: value });
            }

            // Detect "/" trigger for prompts picker
            // Only trigger when "/" is at start or after whitespace, and there are prompts, plugin commands, or built-in commands available
            const match = value.match(/(?:^|\s)\/(\S*)$/);
            if (match && (prompts.length > 0 || pluginCommands.length > 0 || builtInCommands.length > 0 || enabledSkills.length > 0)) {
                setPromptsSearchValue(match[1] || '');
                setPromptsPickerOpen(true);
            } else {
                setPromptsPickerOpen(false);
                setPromptsSearchValue('');
            }

            // Detect "@" trigger for workspace files picker
            // Only trigger when "@" is at start or after whitespace, and there's a workspace with files
            const atMatch = value.match(/(?:^|\s)@(\S*)$/);
            if (atMatch && workspaceId && fileTree.length > 0) {
                setFilesSearchValue(atMatch[1] || '');
                setFilesPickerOpen(true);
            } else {
                setFilesPickerOpen(false);
                setFilesSearchValue('');
            }

            syncSlashSelectedSkillsFromInput(value);
        },
        [
            threadId,
            saveThreadState,
            prompts.length,
            pluginCommands.length,
            builtInCommands.length,
            enabledSkills.length,
            workspaceId,
            fileTree.length,
            syncSlashSelectedSkillsFromInput,
        ]
    );

    const handleSkillsChange = useCallback(
        async (skillIds: SkillSelectionMode) => {
            if (threadId) {
                await chatThreadManager.updateThread(threadId, { skillIds });
            }
        },
        [threadId]
    );

    // Handle prompt/command selection from picker
    const handlePromptSelect = useCallback(
        (result: PickerSelectResult) => {
            // Remove the "/" trigger text
            const baseInput = input.replace(/(?:^|\s)\/\S*$/, '').trim();

            if (result.type === 'prompt') {
                // For prompts: replace with content and auto-submit
                const prompt = result.prompt;
                const finalContent = baseInput ? `${baseInput} ${prompt.content}` : prompt.content;

                // Store the content in ref for immediate use by sendMessage
                pendingPromptContentRef.current = finalContent;
                setInput(finalContent);
                setPromptsPickerOpen(false);
                setPromptsSearchValue('');

                // Auto-submit after a short delay to ensure UI updates
                setTimeout(() => {
                    const form = document.querySelector('form[data-slot="prompt-input"]');
                    if (form) {
                        form.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }));
                    }
                }, 50);
            } else if (result.type === 'acp-command') {
                // For ACP commands: insert command text
                const command = result.command;
                const commandText = `/${command.name}`;

                // If command expects input, add trailing space and don't auto-submit
                // If command has no input, auto-submit immediately
                const hasInputHint = Boolean(command.input?.hint);
                const finalContent = baseInput ? `${baseInput} ${commandText}${hasInputHint ? ' ' : ''}` : `${commandText}${hasInputHint ? ' ' : ''}`;

                setInput(finalContent);
                setPromptsPickerOpen(false);
                setPromptsSearchValue('');

                if (!hasInputHint) {
                    // Auto-submit commands that don't require input
                    pendingPromptContentRef.current = finalContent;
                    setTimeout(() => {
                        const form = document.querySelector('form[data-slot="prompt-input"]');
                        if (form) {
                            form.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }));
                        }
                    }, 50);
                }
                // If has input hint, user will type the input and submit manually
            } else if (result.type === 'plugin-command') {
                // For plugin commands: execute immediately
                const command = result.command;
                setInput(baseInput); // Clear the /command text
                setPromptsPickerOpen(false);
                setPromptsSearchValue('');

                // Execute the plugin command silently (no loading toast for interactive commands)
                const commandName = command.title || command.id;
                executePluginCommand(command.id).catch(err => {
                    toast.error(`${commandName} failed: ${err?.message || 'Unknown error'}`);
                });
            } else if (result.type === 'built-in-command') {
                // For built-in commands: insert command text and auto-submit
                const command = result.command;
                const commandText = `/${command.id}`;
                const finalContent = baseInput ? `${baseInput} ${commandText}` : commandText;

                pendingPromptContentRef.current = finalContent;
                setInput(finalContent);
                setPromptsPickerOpen(false);
                setPromptsSearchValue('');

                // Auto-submit after a short delay
                setTimeout(() => {
                    const form = document.querySelector('form[data-slot="prompt-input"]');
                    if (form) {
                        form.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }));
                    }
                }, 50);
            } else if (result.type === 'skill') {
                // For skills: toggle token in input, and keep thread-level skill selection in sync
                const skill = result.skill;
                const currentSkillIds = currentThread?.skillIds;
                const isAutoMode = currentSkillIds === AUTO_SKILL_SELECTION || currentSkillIds == null;
                const skillTokenText = `<${skill.name}>`;
                const skillTokenWithBoundary = new RegExp(`(?:^|\\s)${escapeRegExp(skillTokenText)}(?=\\s|$)`);
                const hasTokenInInput = skillTokenWithBoundary.test(baseInput);

                let updatedIds: SkillSelectionMode;
                let enabled: boolean;

                if (hasTokenInInput) {
                    // Token already exists in input: toggle off (remove token and disable skill)
                    enabled = false;
                    if (isAutoMode) {
                        updatedIds = [];
                    } else {
                        const currentIds = currentSkillIds as string[];
                        updatedIds = currentIds.filter(id => id !== skill.id);
                    }
                } else {
                    // Token does not exist: toggle on (insert token and ensure skill is enabled)
                    enabled = true;
                    if (isAutoMode) {
                        // Switch from auto mode to manual with just this skill
                        updatedIds = [skill.id];
                    } else {
                        const currentIds = currentSkillIds as string[];
                        updatedIds = currentIds.includes(skill.id) ? currentIds : [...currentIds, skill.id];
                    }
                }

                handleSkillsChange(updatedIds);

                // Insert/remove skill token inline based on toggle state
                const skillToken = `<${skill.name}>`;
                let finalContent = baseInput;

                if (enabled) {
                    if (!skillTokenWithBoundary.test(baseInput)) {
                        const insertedToken = baseInput ? `${baseInput} ${skillToken}` : skillToken;
                        finalContent = `${insertedToken} `;
                    } else if (baseInput) {
                        finalContent = baseInput.endsWith(' ') ? baseInput : `${baseInput} `;
                    } else {
                        finalContent = `${skillToken} `;
                    }
                } else {
                    const skillTokenGlobalWithBoundary = new RegExp(`(?:^|\\s)${escapeRegExp(skillToken.trim())}(?=\\s|$)`, 'g');
                    const strippedInput = baseInput
                        .replace(skillTokenGlobalWithBoundary, ' ')
                        .replace(/\s{2,}/g, ' ')
                        .trim();
                    finalContent = strippedInput;
                }

                // Use handleInputChange instead of setInput to persist to threadState
                // (prevents state restoration from reverting the skill token text)
                handleInputChange(finalContent);
                setPromptsPickerOpen(false);
                setPromptsSearchValue('');

                // Focus textarea and move cursor to end
                setTimeout(() => {
                    if (textAreaRef.current) {
                        textAreaRef.current.focus();
                        const len = finalContent.length;
                        textAreaRef.current.setSelectionRange(len, len);
                    }
                }, 0);
            }
        },
        [input, executePluginCommand, currentThread?.skillIds, handleSkillsChange, handleInputChange]
    );

    // Handle file selection from workspace files picker
    const handleWorkspaceFileSelect = useCallback(
        (filePath: string) => {
            // Remove the "@" trigger text and insert file reference
            const baseInput = input.replace(/(?:^|\s)@\S*$/, '').trim();
            const fileRef = `@${filePath}`;
            const finalContent = baseInput ? `${baseInput} ${fileRef} ` : `${fileRef} `;

            setInput(finalContent);
            setFilesPickerOpen(false);
            setFilesSearchValue('');

            // Save to thread state
            if (threadId) {
                saveThreadState(threadId, { input: finalContent });
            }
        },
        [input, threadId, saveThreadState]
    );

    const handleBranchRequest = useCallback(
        async (messageId: string) => {
            if (!currentThread) return;
            try {
                const newThread = await chatThreadManager.branchThreadFromMessage(currentThread, messageId);
                if (newThread) {
                    navigate(`/chat/${newThread.id}`);
                }
            } catch (error) {
                console.error('Failed to create branch:', error);
            }
        },
        [currentThread, navigate]
    );

    // Handle rollback request from message menu
    const handleRollbackRequest = useCallback(async (messageId: string, mode: 'files-only' | 'files-and-messages') => {
        try {
            const result = await chatApiClient.rollbackMessage(messageId, mode);
            if (!result.success) {
                console.error('Rollback failed:', result.error);
            }
            // If mode is 'files-and-messages', the messages will be updated via WebSocket broadcast
        } catch (error) {
            console.error('Failed to rollback:', error);
        }
    }, []);

    // Handle file upload
    const handleFileSelect = useCallback(
        (file: File, dataUrl?: string, mediaType?: string, filePath?: string) => {
            const actualMediaType = mediaType || file.type || 'application/octet-stream';
            const newAttachment = { file, dataUrl, mediaType: actualMediaType, filePath };
            setAttachedFiles(prev => {
                const newFiles = [...prev, newAttachment];
                if (threadId) {
                    saveThreadState(threadId, { attachedFiles: newFiles });
                }
                return newFiles;
            });
        },
        [threadId, saveThreadState]
    );

    // Handle image paste from textarea - stable callback to avoid re-renders
    const handleImagePaste = useCallback(
        (file: File, dataUrl: string) => {
            handleFileSelect(file, dataUrl, file.type || 'image/png');
        },
        [handleFileSelect]
    );

    // Pending Appshot: when the user fires the double-modifier hotkey,
    // useAppshotShortcut() pushes the capture into pendingAppshotAtom. We
    // attach the screenshot as a normal composer attachment and stash the
    // AX text in a hidden map keyed by imagePath — the user only ever sees
    // the image chip. At submit time sendMessage() reads the context back
    // and injects it as an <appshot>...</appshot> block, then clears it.
    useEffect(() => {
        if (!pendingAppshot) return;
        if (consumedAppshotTokenRef.current === pendingAppshot.token) return;
        consumedAppshotTokenRef.current = pendingAppshot.token;

        const shot = pendingAppshot;
        (async () => {
            try {
                const fileUrl = 'file://' + shot.imagePath;
                const r = await window.systemFile?.readAsDataUrl?.(fileUrl);
                if (!r?.success || !r.dataUrl) return;
                const safeApp = (shot.app.name || 'app').replace(/[^A-Za-z0-9_-]+/g, '_');
                const fname = `appshot-${safeApp}-${shot.requestId}.jpg`;
                let file: File;
                try {
                    const bytes = await (await fetch(r.dataUrl)).blob();
                    file = new File([bytes], fname, { type: 'image/jpeg' });
                } catch {
                    file = new File([], fname, { type: 'image/jpeg' });
                }
                handleFileSelect(file, r.dataUrl, 'image/jpeg', shot.imagePath);
                // Focus the composer so the user can start typing the
                // prompt immediately as the shot lands — saves a click.
                textAreaRef.current?.focus();

                // Stash the context always (icon for badging + axText for
                // the invisible hidden block). axText may be empty if AX
                // didn't yield anything, but we still want the chip badge.
                setAppshotHiddenContexts(prev => ({
                    ...prev,
                    [shot.imagePath]: {
                        requestId: shot.requestId,
                        axText: shot.axText,
                        appName: shot.app.name,
                        bundleId: shot.app.bundleIdentifier,
                        windowTitle: shot.app.windowTitle,
                        iconDataUrl: shot.app.iconDataURL ?? null,
                    },
                }));
            } finally {
                setPendingAppshot(null);
            }
        })();
    }, [pendingAppshot, setPendingAppshot, handleFileSelect, setAppshotHiddenContexts]);

    // Handle file removal
    const handleRemoveFile = useCallback(
        (index: number) => {
            const removed = attachedFiles[index];
            const newFiles = attachedFiles.filter((_, i) => i !== index);
            setAttachedFiles(newFiles);
            if (threadId) {
                saveThreadState(threadId, { attachedFiles: newFiles });
            }
            // Drop any appshot context bound to that attachment so the next
            // submit doesn't carry a stale AX payload.
            const path = removed?.filePath;
            if (path) {
                setAppshotHiddenContexts(prev => {
                    if (!(path in prev)) return prev;
                    const next = { ...prev };
                    delete next[path];
                    return next;
                });
            }
        },
        [attachedFiles, threadId, saveThreadState, setAppshotHiddenContexts]
    );

    const handleSelectedToolsChange = useCallback(
        (tools: ExtendedToolSelectionMode) => {
            userHasModifiedToolsRef.current = true;
            // Mark that we've handled tools for this thread to prevent persisted tools from overwriting
            if (threadId) {
                appliedPersistedToolsForThreadRef.current = threadId;
            }
            const toolsToSave =
                tools === AUTO_TOOL_SELECTION
                    ? AUTO_TOOL_SELECTION
                    : (() => {
                          // Sort built-in tools, keep MCP tools at the end
                          const builtInTools = tools.filter(t => !t.includes('__')) as ToolKey[];
                          const mcpTools = tools.filter(t => t.includes('__'));
                          return [...sortToolKeys(builtInTools), ...mcpTools];
                      })();

            setSelectedTools(toolsToSave);
            if (threadId) {
                saveThreadState(threadId, { selectedTools: toolsToSave });
                // Persist to database
                chatThreadManager.updateThread(threadId, { tools: toolsToSave });
                // Update SWR cache to ensure the tools are persisted across thread switches
                globalMutate(
                    `thread-${threadId}`,
                    (currentData: ChatThreadWithMessages | undefined) => {
                        if (!currentData) return currentData;
                        return { ...currentData, tools: toolsToSave };
                    },
                    { revalidate: false }
                );
            }
        },
        [threadId, saveThreadState, globalMutate]
    );

    const handleToolsCompactViewChange = useCallback(
        (value: boolean) => {
            setToolsCompactView(value);
            if (threadId) {
                // Persist to database
                chatThreadManager.updateThread(threadId, { toolsCompactView: value });
                // Update SWR cache
                globalMutate(
                    `thread-${threadId}`,
                    (currentData: ChatThreadWithMessages | undefined) => {
                        if (!currentData) return currentData;
                        return { ...currentData, toolsCompactView: value };
                    },
                    { revalidate: false }
                );
            }
        },
        [threadId, globalMutate]
    );

    const handleSelectedMCPServersChange = useCallback(
        (serverIds: string[]) => {
            setSelectedMCPServers(serverIds);
            if (threadId) {
                saveThreadState(threadId, { selectedMCPServers: serverIds });
            }

            // Clean up selectedTools to remove MCP tools from disabled servers
            if (selectedTools !== AUTO_TOOL_SELECTION && Array.isArray(selectedTools)) {
                const serverIdSet = new Set(serverIds);
                const cleanedTools = selectedTools.filter(tool => {
                    // Keep built-in tools (no __ in the name)
                    if (!tool.includes('__')) return true;
                    // For MCP tools (serverName__toolName), check if server is enabled
                    const serverName = tool.split('__')[0];
                    return serverIdSet.has(serverName);
                });

                if (cleanedTools.length !== selectedTools.length) {
                    setSelectedTools(cleanedTools);
                    if (threadId) {
                        saveThreadState(threadId, { selectedTools: cleanedTools });
                    }
                }
            }
        },
        [threadId, saveThreadState, selectedTools]
    );

    // Auto-enable auto tool selection when switching to a model that supports tools
    // But only if the user's default setting is not 'none'
    useEffect(() => {
        const justGainedToolSupport = selectedModelSupportsTools && !prevModelSupportedToolsRef.current;
        prevModelSupportedToolsRef.current = selectedModelSupportsTools;

        // Skip auto-enable if user's default setting is 'none' (they explicitly want no tools)
        const defaultSetting = settings?.chat?.defaultToolSelection ?? 'auto';
        if (defaultSetting === 'none') {
            return;
        }

        // Auto-enable if: model supports tools AND (user hasn't modified OR just switched from non-tool model)
        // AND current selection is empty array
        if (selectedModelSupportsTools && Array.isArray(selectedTools) && selectedTools.length === 0) {
            if (!userHasModifiedToolsRef.current || justGainedToolSupport) {
                setSelectedTools(AUTO_TOOL_SELECTION);
                if (threadId) {
                    saveThreadState(threadId, { selectedTools: AUTO_TOOL_SELECTION });
                }
            }
        }
    }, [selectedModelSupportsTools, selectedTools, threadId, saveThreadState, settings?.chat?.defaultToolSelection]);

    const handleReasoningEffortChange = useCallback(
        (effort: ReasoningEffort) => {
            setReasoningEffort(effort);
            // Mark as applied so the persisted-effort effect won't override this user choice
            if (threadId) {
                appliedPersistedReasoningForThreadRef.current = threadId;
                saveThreadState(threadId, { reasoningEffort: effort });
                // Persist to database
                chatThreadManager.updateThread(threadId, { reasoningEffort: effort });
            }
        },
        [threadId, saveThreadState]
    );

    const handleIncognitoChange = useCallback(
        async (value: boolean) => {
            if (threadId) {
                await chatThreadManager.updateThread(threadId, { isIncognito: value });
            }
        },
        [threadId]
    );

    const handleArtifactsChange = useCallback(
        async (value: boolean) => {
            if (threadId) {
                await chatThreadManager.updateThread(threadId, { enableArtifacts: value });
            }
        },
        [threadId]
    );

    const handleWorkspaceChange = useCallback(
        async (workspaceId: string | null) => {
            if (threadId) {
                await chatThreadManager.updateThread(threadId, { workspaceId });
            }
        },
        [threadId]
    );

    // Handle loading state changes and save to thread state
    const handleIsLoadingChange = useCallback(
        (loading: boolean) => {
            setLocalIsLoading(loading);
            setIsLoading(loading);
            if (threadId) {
                saveThreadState(threadId, { isLoading: loading });
            }
        },
        [threadId, setIsLoading, saveThreadState]
    );

    // Handle edit request from message card
    const handleEditRequest = useCallback(
        ({ text, messageId, fileParts }: { text: string; messageId: string; fileParts?: FileUIPart[] }) => {
            handleInputChange(text);
            setEditingTargetId(messageId);

            const restoredAttachments = filePartsToAttachments(fileParts ?? []);
            setAttachedFiles(restoredAttachments);
            if (threadId) {
                saveThreadState(threadId, { attachedFiles: restoredAttachments });
            }

            // Focus input for editing and adjust height to content
            setTimeout(() => {
                textAreaRef.current?.focus();
                // Move caret to end
                const el = textAreaRef.current;
                if (el) {
                    const len = el.value.length;
                    el.setSelectionRange(len, len);
                    // Adjust height to fit the message content
                    el.adjustToContent?.();
                }
            }, 0);
        },
        [handleInputChange, threadId, saveThreadState]
    );

    // Handle retry start from message card
    const handleRetryStart = useCallback(
        (messageId: string) => {
            setRetryingMessageId(messageId);
            handleIsLoadingChange(true);
        },
        [handleIsLoadingChange]
    );

    // eslint-disable-next-line @typescript-eslint/no-unused-vars
    const handleViewExtractedSkill = useCallback((_skillId: string) => {
        // Open the settings window to the skills tab
        if (window.settingsWindow) {
            window.settingsWindow.open('skills').catch(console.error);
        }
    }, []);

    useEffect(() => {
        const inputContainer = inputContainerRef.current;
        if (!inputContainer) return;

        const height = inputContainer.getBoundingClientRect().height;
        setInputHeight(height);
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [inputContainerRef.current]);

    // Monitor input container height
    useEffect(() => {
        const inputContainer = inputContainerRef.current;
        if (!inputContainer) return;

        const resizeObserver = new ResizeObserver(() => {
            // Use getBoundingClientRect for accurate border-box height
            const height = inputContainer.getBoundingClientRect().height;
            setInputHeight(height);
        });

        resizeObserver.observe(inputContainer);
        return () => resizeObserver.disconnect();
    }, []);

    // Handle textarea height changes (from drag resize)
    const handleTextareaHeightChange = useCallback(() => {
        // Defer to next frame to ensure DOM has updated
        requestAnimationFrame(() => {
            const inputContainer = inputContainerRef.current;
            if (inputContainer) {
                setInputHeight(inputContainer.getBoundingClientRect().height);
            }
        });
    }, []);

    // Note: Scroll handling is now done via VirtualizedMessageList's onScroll callback
    // which calls handleVirtualizedScroll

    useEffect(() => {
        if (!threadId) return;

        const unsubscribeThreads = chatThreadManager.addListener((message: BroadcastMessage) => {
            if (message.type === 'thread_generating') {
                const threadData = message.data as ChatThread;
                // Always update threadStates for any thread's generation status
                // This ensures we have accurate state when switching back to that thread
                saveThreadState(threadData.id, { isLoading: threadData.isGenerating });
                // Clear the image placeholder for whichever thread finished generating,
                // even if it's not the currently viewed one — otherwise switching away
                // during image generation leaves the placeholder stuck forever.
                if (!threadData.isGenerating) {
                    setImageGeneratingThreadId(prev => (prev === threadData.id ? null : prev));
                }

                if (threadData.id !== threadId) return;
                handleIsLoadingChange(threadData.isGenerating);
                // Clear only stage/message indicators when generation ends
                // Keep selectedTools/selectedSkills and retrievedMemories until metadata is updated
                // (they will be reset when next generation starts via progress events)
                if (!threadData.isGenerating) {
                    setToolAnalysisStage(null);
                    setToolAnalysisMessage(null);
                    setSkillAnalysisStage(null);
                    setSkillAnalysisMessage(null);
                    setMemoryRetrievalStage(null);
                    setMemoryRetrievalMessage(null);
                    // Clear retryingMessageId when generation completes.
                    // For streaming chat, the message tree branch mechanism normally removes
                    // the retried message, triggering the useEffect clear. But for non-streaming
                    // flows (e.g., image generation), the message stays in the active path,
                    // so we must clear it here to avoid permanently hiding the new response.
                    setRetryingMessageId(null);
                }
            } else if (message.type === 'generation_error' || message.type === 'error') {
                const errorData = message.data as { threadId?: string; error: string };
                // Always update threadStates for any thread's generation error
                if (errorData.threadId) {
                    saveThreadState(errorData.threadId, { isLoading: false });
                    // Clear the image placeholder for the failed thread even when
                    // it's not the currently viewed one
                    setImageGeneratingThreadId(prev => (prev === errorData.threadId ? null : prev));
                }
                if (errorData.threadId && errorData.threadId !== threadId) return;
                const errorText = errorData.error?.trim() ? errorData.error : t('errors.generationError');
                console.error('Generation error:', errorText);
                setGenerationError(errorText);
                handleIsLoadingChange(false);
                // Clear retryingMessageId on error to avoid hiding all messages permanently
                setRetryingMessageId(null);
                // Clear tool analysis, skill analysis and memory retrieval state on error
                setToolAnalysisStage(null);
                setToolAnalysisMessage(null);
                setToolAnalysisSelectedTools([]);
                setSkillAnalysisStage(null);
                setSkillAnalysisMessage(null);
                setSkillAnalysisSelectedSkills([]);
                setMemoryRetrievalStage(null);
                setMemoryRetrievalMessage(null);
                setRetrievedMemories([]);
            } else if (message.type === 'image_generating') {
                // Record which thread is generating regardless of the current view,
                // so the placeholder follows the correct thread on switches
                const imgData = message.data as { threadId: string };
                setImageGeneratingThreadId(imgData.threadId);
            } else if (message.type === 'tool_analysis_progress') {
                const progressData = message.data as ToolAnalysisProgressData;
                if (progressData.threadId !== threadId) return;
                setToolAnalysisStage(progressData.stage);
                setToolAnalysisMessage(progressData.message);
                setToolAnalysisSelectedTools(progressData.selectedTools ?? []);
            } else if (message.type === 'skill_analysis_progress') {
                const progressData = message.data as SkillAnalysisProgressData;
                if (progressData.threadId !== threadId) return;
                setSkillAnalysisStage(progressData.stage);
                setSkillAnalysisMessage(progressData.message);
                setSkillAnalysisSelectedSkills(progressData.selectedSkills ?? []);
            } else if (message.type === 'memory_retrieval_progress') {
                const progressData = message.data as MemoryRetrievalProgressData;
                if (progressData.threadId !== threadId) return;
                setMemoryRetrievalStage(progressData.stage);
                setMemoryRetrievalMessage(progressData.message);
                setRetrievedMemories(progressData.retrievedMemories ?? []);
            } else if (message.type === 'skill_extraction_progress') {
                const progressData = message.data as SkillExtractionProgressData;
                if (progressData.threadId !== threadId) return;
                setSkillExtractionByMessageId(prev => {
                    const next = new Map(prev);
                    next.set(progressData.messageId, {
                        stage: progressData.stage,
                        message: progressData.message,
                        extractedSkill: progressData.extractedSkill,
                    });
                    return next;
                });
            } else if (message.type === 'context_compaction_started') {
                // Handle context compaction started
                const startData = message.data as { threadId: string; messageCount: number };
                if (startData.threadId !== threadId) return;
                setIsCompacting(true);
                setCompactionInfo(null);
            } else if (message.type === 'context_compacted') {
                // Handle context compaction completed
                const compactionData = message.data as {
                    threadId: string;
                    originalTokens: number;
                    compactedTokens: number;
                    compactedMessageCount: number;
                    success: boolean;
                };
                if (compactionData.threadId !== threadId) return;
                setIsCompacting(false);
                if (compactionData.success && compactionData.compactedMessageCount > 0) {
                    setCompactionInfo({
                        compactedCount: compactionData.compactedMessageCount,
                        savedTokens: compactionData.originalTokens - compactionData.compactedTokens,
                    });
                    // Refresh context usage to reflect the compaction
                    globalMutate(['context-usage', threadId, selectedModel]);
                    // Auto-hide compaction info after 5 seconds
                    setTimeout(() => setCompactionInfo(null), 5000);
                }
            } else if (message.type === 'context_usage_update') {
                // Handle context usage update
                const usageData = message.data as {
                    threadId: string;
                    usagePercent: number;
                    totalTokens: number;
                    contextWindow: number;
                };
                if (usageData.threadId !== threadId) return;
                setContextUsage({
                    usagePercent: usageData.usagePercent,
                    totalTokens: usageData.totalTokens,
                    contextWindow: usageData.contextWindow,
                });
            } else if (message.type === 'generation_completed') {
                // Safety net: if thread_generating with isGenerating=false was missed,
                // use generation_completed as a fallback to reset loading state
                const completedData = message.data as { threadId: string };
                if (completedData.threadId !== threadId) return;
                // Small delay to let the primary thread_generating event arrive first
                setTimeout(() => {
                    const cachedState = getThreadState(threadId);
                    if (cachedState?.isLoading) {
                        console.warn('[Chat] generation_completed safety net: resetting loading state');
                        handleIsLoadingChange(false);
                        saveThreadState(threadId, { isLoading: false });
                    }
                }, 500);
            } else if (message.type === 'todo_update') {
                // Handle todo list update
                const todoData = message.data as {
                    threadId: string | null;
                    todos: Array<{ content: string; activeForm?: string; status: 'pending' | 'in_progress' | 'completed'; updatedAt: string }>;
                };
                if (todoData.threadId !== threadId) return;
                updateTodos(todoData.todos);
            }
        });

        return () => {
            unsubscribeThreads();
        };
    }, [threadId, handleIsLoadingChange, saveThreadState, getThreadState, t, updateTodos, globalMutate, selectedModel]);

    // Clear retryingMessageId when the message is no longer in the thread (replaced by new response)
    useEffect(() => {
        if (!retryingMessageId || !currentThread) return;
        const messageStillExists = currentThread.messages.some(m => m.id === retryingMessageId);
        if (!messageStillExists) {
            setRetryingMessageId(null);
        }
    }, [retryingMessageId, currentThread]);

    // Listen for live coding share code event
    useEffect(() => {
        if (!window.liveCodingWindow?.onShareCodeReceived) return;
        const unsubscribe = window.liveCodingWindow.onShareCodeReceived((code: string) => {
            // Insert the code as a strudel code block
            const codeBlock = '```strudel\n' + code + '\n```';
            setInput(prev => (prev ? prev + '\n\n' + codeBlock : codeBlock));
        });
        return unsubscribe;
    }, []);

    // Track streaming files from Write tool calls during generation
    // This effect watches for Write tool parts with streaming input and updates the artifact workspace
    // Throttled to reduce re-renders during rapid streaming updates
    const lastAutoSelectedFileRef = useRef<string | null>(null);
    const lastStreamingUpdateRef = useRef<{ [toolCallId: string]: { contentLength: number; time: number } }>({});
    const STREAMING_UPDATE_THROTTLE_MS = 50; // Throttle updates to max 20 per second for smooth streaming
    const STREAMING_UPDATE_MIN_CHARS = 30; // Update frequently for real-time feel

    // Reset streaming file tracking when thread changes to prevent stale auto-selection
    useEffect(() => {
        lastAutoSelectedFileRef.current = null;
        lastStreamingUpdateRef.current = {};
    }, [currentThread?.id]);

    useEffect(() => {
        // Enable streaming file detection for any thread with a workspace (artifact or regular)
        if (!workspaceId) {
            return;
        }

        const messages = currentThread?.messages;
        if (!messages || messages.length === 0) {
            return;
        }

        // Get the last assistant message
        const lastAssistantMessage = [...messages].reverse().find(m => m.message.role === 'assistant');
        if (!lastAssistantMessage) {
            return;
        }

        const parts = lastAssistantMessage.message.parts;
        if (!parts) {
            return;
        }

        const now = Date.now();

        // Find Write tool parts
        for (const part of parts) {
            if (!isToolUIPart(part)) continue;

            const toolPart = part as ToolUIPart;
            // Check if this is a Write tool - the type is formatted as 'tool-{toolName}'
            const toolName = toolPart.type.replace(/^tool-/, '');
            if (toolName !== 'Write') continue;

            // Parse the input to get file_path and content
            const input = toolPart.input as { file_path?: string; content?: string } | undefined;
            if (!input || typeof input.file_path !== 'string') continue;

            const filePath = input.file_path;
            const content = typeof input.content === 'string' ? input.content : '';
            const state = toolPart.state;

            // Skip if content is empty - file_path may still be incomplete during streaming
            // (JSON fields stream in order: file_path first, then content)
            if (!content) continue;

            if (state === 'input-streaming' || state === 'input-available') {
                // Auto-select the file being written during active generation, but never auto-open
                // the sidebar — opening is user-driven only.
                if (lastAutoSelectedFileRef.current !== filePath && localIsLoading) {
                    lastAutoSelectedFileRef.current = filePath;
                    selectFile(filePath);
                }

                // Throttle content updates during streaming to reduce re-renders
                const lastUpdate = lastStreamingUpdateRef.current[toolPart.toolCallId];
                const timeSinceLastUpdate = lastUpdate ? now - lastUpdate.time : Infinity;
                const charsSinceLastUpdate = lastUpdate ? content.length - lastUpdate.contentLength : Infinity;

                // Update if: state changed to input-available, OR enough time passed, OR enough chars added
                const shouldUpdate =
                    state === 'input-available' ||
                    timeSinceLastUpdate >= STREAMING_UPDATE_THROTTLE_MS ||
                    charsSinceLastUpdate >= STREAMING_UPDATE_MIN_CHARS ||
                    !lastUpdate;

                if (shouldUpdate) {
                    updateStreamingFile(toolPart.toolCallId, filePath, content, state === 'input-streaming');
                    lastStreamingUpdateRef.current[toolPart.toolCallId] = { contentLength: content.length, time: now };
                }
            } else if (state === 'output-available' || state === 'output-error') {
                // Tool has completed, remove from streaming files
                removeStreamingFile(toolPart.toolCallId);
                delete lastStreamingUpdateRef.current[toolPart.toolCallId];
            }
        }

        // Clear streaming files for tool calls that are no longer in the message
        // This handles cases where the message was replaced
        if (!localIsLoading) {
            clearStreamingFiles();
            lastAutoSelectedFileRef.current = null;
            lastStreamingUpdateRef.current = {};
        }
    }, [currentThread?.messages, workspaceId, localIsLoading, updateStreamingFile, removeStreamingFile, clearStreamingFiles, selectFile]);

    const scrollToBottom = useCallback(() => {
        virtualizedListRef.current?.scrollToBottom();
    }, []);

    // Scroll to a specific message (used by ConversationTimeline)
    const scrollToMessage = useCallback(
        (messageId: string) => {
            virtualizedListRef.current?.scrollToMessage(messageId);
            updateFollowBottom(false); // Disable follow-bottom when user navigates manually
            setCurrentVisibleMessageId(messageId); // Immediately highlight the target message
        },
        [updateFollowBottom]
    );

    // Handle virtualized list scroll events — simplified, auto-scroll is now
    // handled inside VirtualizedMessageList (LobeHub-style event-driven approach).
    const handleVirtualizedScroll = useCallback(
        (isNearBottom: boolean, scrollTop: number) => {
            const previousScrollTop = lastVirtualizedScrollTopRef.current;
            lastVirtualizedScrollTopRef.current = scrollTop;

            if (isNearBottom && !followBottomRef.current) {
                // Reached bottom → re-enable follow
                updateFollowBottom(true);
            } else if (!isNearBottom && followBottomRef.current) {
                // Only disable follow when user explicitly scrolled up
                const scrolledUp = scrollTop + 1 < previousScrollTop;
                if (scrolledUp) {
                    updateFollowBottom(false);
                }
            }

            onShowShadowChange?.(scrollTop > 10);
        },
        [onShowShadowChange, updateFollowBottom]
    );

    // Handle visible message change from virtualized list
    const handleVisibleMessageChange = useCallback((messageId: string) => {
        setCurrentVisibleMessageId(messageId);
    }, []);

    // Auto-show timeline when there are enough messages
    useEffect(() => {
        // Show timeline when there are more than 5 messages (user or assistant)
        const timelineMessages = visibleMessages.filter(m => m.message.role === 'user' || m.message.role === 'assistant');
        setShowTimeline(timelineMessages.length > 5);
    }, [visibleMessages]);

    // Set initial visible message when thread loads
    useEffect(() => {
        if (visibleMessages.length === 0) return;

        // Filter to get only user/assistant messages for timeline
        const timelineMessages = visibleMessages.filter(m => m.message.role === 'user' || m.message.role === 'assistant');
        if (timelineMessages.length === 0) return;

        // Set last message as initially visible
        setCurrentVisibleMessageId(timelineMessages[timelineMessages.length - 1].id);
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [currentThread?.id]); // Only run when thread changes, not when messages update

    // Note: Auto-scroll to bottom on content changes is now handled by VirtualizedMessageList

    // Function to stop the current generation
    const stopCurrentGeneration = async () => {
        if (!currentThread) return;
        try {
            await chatThreadManager.stopGeneration(currentThread.id);
            // Wait a short time to ensure stop completes
            await new Promise(resolve => setTimeout(resolve, 100));
        } catch (error) {
            console.error('Failed to stop generation:', error);
        }
    };

    // Function to remove a queued message
    const removeQueuedMessage = useCallback((id: string) => {
        setQueuedMessages(prev => prev.filter(m => m.id !== id));
    }, []);

    // Function to send queued messages (called when generation completes)
    const sendQueuedMessages = useCallback(async () => {
        if (queuedMessages.length === 0 || !currentThread || !selectedModel) return;

        // Get all queued messages and clear the queue
        const messagesToSend = [...queuedMessages];
        setQueuedMessages([]);

        // Combine all queued messages into a single user message
        const combinedContent = messagesToSend
            .map(m => m.content)
            .filter(c => c.trim())
            .join('\n\n');
        const combinedFiles = messagesToSend.flatMap(m => m.attachedFiles);

        // Create content parts for text and files
        const contentParts: Array<TextUIPart | FileUIPart> = [];

        if (combinedContent.trim()) {
            contentParts.push({
                type: 'text',
                text: combinedContent.trim(),
            });
        }

        // Add file parts: images as FileUIPart, non-images with filePath as text
        for (const attachment of combinedFiles) {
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
                contentParts.push(filePart);
            } else if (!isImage && attachment.filePath) {
                // Non-images with file path: send filepath as text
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
                contentParts.push(filePart);
            }
        }

        if (contentParts.length === 0) return;

        const userMessage = {
            role: 'user' as const,
            parts: contentParts,
        };

        handleIsLoadingChange(true);

        // Optimistic UI update
        const optimisticMessageId = `optimistic-${Date.now()}`;
        const optimisticTimestamp = new Date().toISOString();
        const activeThreadId = currentThread.id;

        if (updateThread) {
            updateThread(thread => {
                if (thread.id !== activeThreadId) return thread;
                const lastMetadata = thread.messages.length > 0 ? (thread.messages[thread.messages.length - 1].metadata ?? {}) : {};
                const optimisticUiMessage: ChatMessage['message'] = {
                    id: optimisticMessageId,
                    role: userMessage.role,
                    parts: userMessage.parts,
                };
                const optimisticMessage: ChatMessage = {
                    id: optimisticMessageId,
                    threadId: thread.id,
                    message: optimisticUiMessage,
                    timestamp: optimisticTimestamp,
                    createdAt: optimisticTimestamp,
                    updatedAt: optimisticTimestamp,
                    metadata: {
                        ...lastMetadata,
                        depth: thread.messages.length,
                        slotId: optimisticMessageId,
                        versionIndex: 0,
                        versionCount: 1,
                    },
                };
                return { ...thread, messages: [...thread.messages, optimisticMessage] };
            });
        }

        const rollbackOptimistic = () => {
            if (!updateThread) return;
            updateThread(thread => {
                if (thread.id !== activeThreadId) return thread;
                const remaining = thread.messages.filter(m => m.id !== optimisticMessageId);
                if (remaining.length === thread.messages.length) return thread;
                return { ...thread, messages: remaining };
            });
        };

        try {
            updateFollowBottom(true);
            const toolsForApi = selectedTools === AUTO_TOOL_SELECTION ? [AUTO_TOOL_SELECTION] : selectedTools;
            // In Auto mode, use all enabled MCP servers; otherwise use manually selected ones
            const mcpServerIdsForApi = selectedTools === AUTO_TOOL_SELECTION ? allEnabledMCPServerIds : selectedMCPServers;

            await chatThreadManager.generateResponse(currentThread.id, selectedModel, userMessage, {
                tools: toolsForApi,
                reasoningEffort: selectedModelSupportsReasoning ? reasoningEffort : undefined,
                enabledMCPServerIds: mcpServerIdsForApi,
            });
        } catch (error) {
            console.error('Chat error sending queued messages:', error);
            rollbackOptimistic();
            handleIsLoadingChange(false);
        }
    }, [
        queuedMessages,
        currentThread,
        selectedModel,
        selectedTools,
        selectedModelSupportsReasoning,
        reasoningEffort,
        selectedMCPServers,
        allEnabledMCPServerIds,
        updateThread,
        handleIsLoadingChange,
        updateFollowBottom,
    ]);

    // Track previous loading state to detect when generation completes
    const prevIsLoadingRef = useRef(localIsLoading);

    // Send queued messages when generation completes
    useEffect(() => {
        const wasLoading = prevIsLoadingRef.current;
        prevIsLoadingRef.current = localIsLoading;

        // If generation just completed (was loading, now not loading) and we have queued messages
        if (wasLoading && !localIsLoading && queuedMessages.length > 0) {
            // Small delay to ensure the UI has updated before sending next message
            const timer = setTimeout(() => {
                sendQueuedMessages();
            }, 100);
            return () => clearTimeout(timer);
        }
    }, [localIsLoading, queuedMessages.length, sendQueuedMessages]);

    const sendMessage = async () => {
        if (!currentThread) return;
        setGenerationError(null);

        // Use pending prompt content if available (from prompt picker), otherwise use input state
        const rawMessageContent = pendingPromptContentRef.current ?? input;
        pendingPromptContentRef.current = null; // Clear the ref after use
        // Same handshake for attachments — set by the new-chat hero before
        // calling sendMessageRef so we don't race React state.
        const effectiveAttachments = pendingAttachmentsRef.current ?? attachedFiles;
        pendingAttachmentsRef.current = null;

        // Format message content with quote if present
        let messageContent = fileQuote ? formatQuoteForSubmission(fileQuote, rawMessageContent.trim()) : rawMessageContent;

        // Inject any hidden Appshot context blocks tied to the attachments
        // we're about to send. Mirrors Codex: the user only ever sees the
        // image chip in the composer; the AX text outline rides invisibly
        // in the submitted message so the LLM gets the full window context
        // (including scrolled-offscreen content).
        const appshotXml = serialiseAppshotContexts(
            appshotHiddenContexts,
            effectiveAttachments.map(a => a.filePath)
        );
        if (appshotXml) {
            messageContent = appshotXml + (messageContent.trim() ? '\n\n' + messageContent : '');
        }

        // Handle /compact command
        if (messageContent.trim().toLowerCase() === '/compact') {
            handleInputChange('');
            if (!threadId) {
                toast.error(t('chat.compact.error'));
                return;
            }
            // Set compacting state immediately for responsive UI
            // WebSocket events will also update the state, and handle the completion
            setIsCompacting(true);
            updateFollowBottom(true);
            // Delay scroll to ensure compacting UI is rendered first
            requestAnimationFrame(() => {
                requestAnimationFrame(() => {
                    scrollToBottom();
                });
            });
            chatApiClient
                .compactThread(threadId)
                .then(result => {
                    if (!result.success) {
                        setIsCompacting(false);
                        toast.error(result.error || t('chat.compact.error'));
                    }
                    // On success, isCompacting will be cleared by WebSocket 'context_compacted' event
                })
                .catch(err => {
                    setIsCompacting(false);
                    console.error('[Chat] /compact error:', err);
                    toast.error(err.message || t('chat.compact.error'));
                });
            return;
        }

        if ((!messageContent.trim() && effectiveAttachments.length === 0 && !fileQuote) || !selectedModel) return;

        // If currently generating, queue the message instead of sending
        if (localIsLoading && !editingTargetId) {
            const queuedMessage: QueuedMessage = {
                id: `queued-${Date.now()}-${Math.random().toString(36).substr(2, 9)}`,
                content: messageContent.trim(),
                attachedFiles: effectiveAttachments.map(f => ({
                    file: f.file,
                    dataUrl: f.dataUrl,
                    mediaType: f.mediaType,
                })),
                timestamp: new Date().toISOString(),
            };
            setQueuedMessages(prev => [...prev, queuedMessage]);
            handleInputChange('');
            setAttachedFiles([]);
            if (Object.keys(appshotHiddenContexts).length > 0) {
                setAppshotHiddenContexts({});
            }
            if (threadId) {
                saveThreadState(threadId, { attachedFiles: [] });
            }
            // Keep input focused
            setTimeout(() => {
                if (textAreaRef.current) {
                    textAreaRef.current.focus();
                }
            }, 0);
            return;
        }

        // Create content parts for text and images
        const contentParts: Array<TextUIPart | FileUIPart> = [];

        if (messageContent.trim()) {
            contentParts.push({
                type: 'text',
                text: messageContent.trim(),
            });
        }

        // Add file parts: images as FileUIPart, non-images with filePath as text
        for (const attachment of effectiveAttachments) {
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
                contentParts.push(filePart);
            } else if (!isImage && attachment.filePath) {
                // Non-images with file path: send filepath as text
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
                contentParts.push(filePart);
            }
        }

        const userMessage = {
            role: 'user' as const,
            parts: contentParts,
        };

        handleInputChange('');
        setAttachedFiles([]);
        // Clear hidden appshot contexts now that they've been injected
        // into the outgoing message — they're one-shot like the input.
        if (Object.keys(appshotHiddenContexts).length > 0) {
            setAppshotHiddenContexts({});
        }
        // Strip the injected <appshot> blocks before they leak into skill
        // token detection — they look like skill tags (`<appshot ...>`) but
        // aren't, and the slash-skills matcher mustn't pick them up.
        const skillTokenNames = Array.from(messageContent.replace(/<appshot\b[^>]*>[\s\S]*?<\/appshot>/g, '').matchAll(/<([^>\n]+)>/g), match =>
            match[1].trim()
        ).filter(Boolean);
        const skillTokenNameSet = new Set(skillTokenNames);
        const skillsSnapshot =
            skillTokenNameSet.size > 0
                ? (() => {
                      const nextSkills: Array<{ id: string; name: string }> = [];
                      const seenNames = new Set<string>();

                      for (const skill of slashSelectedSkills) {
                          if (skillTokenNameSet.has(skill.name) && !seenNames.has(skill.name)) {
                              nextSkills.push(skill);
                              seenNames.add(skill.name);
                          }
                      }

                      for (const skillName of skillTokenNames) {
                          if (seenNames.has(skillName)) continue;
                          const matchedSkill = enabledSkillsByName.get(skillName);
                          if (!matchedSkill) continue;
                          nextSkills.push(matchedSkill);
                          seenNames.add(skillName);
                      }

                      return nextSkills.length > 0 ? nextSkills : undefined;
                  })()
                : undefined;
        setSlashSelectedSkills([]);
        setFileQuote(null); // Clear quote after sending
        if (threadId) {
            saveThreadState(threadId, { attachedFiles: [] });
        }
        handleIsLoadingChange(true);

        // Keep input focused
        setTimeout(() => {
            if (textAreaRef.current) {
                textAreaRef.current.focus();
            }
        }, 0);

        // Optimistically reflect the outgoing message in the UI.
        // For the new-chat handshake from src/pages/Main.tsx, an optimistic
        // user message has already been injected into the per-thread cache —
        // detect it and reuse its id rather than adding a duplicate. That id
        // is then used for the rollback path too, so a failed send removes
        // the right optimistic.
        const wasEditing = Boolean(editingTargetId);
        const editingTargetIdSnapshot = editingTargetId;
        const preexistingOptimistic = !wasEditing
            ? currentThread.messages.find(m => m.id.startsWith('optimistic-') && m.message.role === 'user' && m.metadata?.depth === 0)
            : undefined;
        const optimisticMessageId = editingTargetIdSnapshot ?? preexistingOptimistic?.id ?? `optimistic-${Date.now()}`;
        const optimisticTimestamp = new Date().toISOString();
        const activeThreadId = currentThread.id;
        let rollbackMessage: ChatMessage | undefined;

        if (updateThread) {
            updateThread(thread => {
                if (thread.id !== activeThreadId) return thread;
                if (wasEditing && editingTargetIdSnapshot) {
                    const idx = thread.messages.findIndex(m => m.id === editingTargetIdSnapshot);
                    if (idx === -1) return thread;
                    const targetMessage = thread.messages[idx];
                    rollbackMessage = targetMessage;
                    const updatedMessages = [...thread.messages];
                    updatedMessages[idx] = {
                        ...targetMessage,
                        message: {
                            ...targetMessage.message,
                            role: userMessage.role,
                            parts: userMessage.parts,
                        },
                        timestamp: optimisticTimestamp,
                        updatedAt: optimisticTimestamp,
                    };
                    return { ...thread, messages: updatedMessages };
                }

                if (!wasEditing) {
                    // Skip duplicate add when Main.tsx (new-chat handshake) has
                    // already injected an optimistic user message at depth 0.
                    if (preexistingOptimistic && thread.messages.some(m => m.id === preexistingOptimistic.id)) {
                        return thread;
                    }
                    const lastMetadata = thread.messages.length > 0 ? (thread.messages[thread.messages.length - 1].metadata ?? {}) : {};
                    const optimisticUiMessage: ChatMessage['message'] = {
                        id: optimisticMessageId,
                        role: userMessage.role,
                        parts: userMessage.parts,
                    };
                    const optimisticMessage: ChatMessage = {
                        id: optimisticMessageId,
                        threadId: thread.id,
                        message: optimisticUiMessage,
                        timestamp: optimisticTimestamp,
                        createdAt: optimisticTimestamp,
                        updatedAt: optimisticTimestamp,
                        metadata: {
                            ...lastMetadata,
                            depth: thread.messages.length,
                            slotId: optimisticMessageId,
                            versionIndex: 0,
                            versionCount: 1,
                            ...(skillsSnapshot ? { slashSelectedSkills: skillsSnapshot } : {}),
                        },
                    };
                    return { ...thread, messages: [...thread.messages, optimisticMessage] };
                }

                return thread;
            });
        }

        const rollbackOptimistic = () => {
            if (!updateThread) return;
            updateThread(thread => {
                if (thread.id !== activeThreadId) return thread;
                if (wasEditing && editingTargetIdSnapshot && rollbackMessage) {
                    const idx = thread.messages.findIndex(m => m.id === editingTargetIdSnapshot);
                    if (idx === -1) return thread;
                    const restoredMessages = [...thread.messages];
                    restoredMessages[idx] = rollbackMessage;
                    return { ...thread, messages: restoredMessages };
                }
                if (!wasEditing) {
                    const remaining = thread.messages.filter(m => m.id !== optimisticMessageId);
                    if (remaining.length === thread.messages.length) return thread;
                    return { ...thread, messages: remaining };
                }
                return thread;
            });
        };

        let shouldRollbackOptimistic = true;

        try {
            // Ensure we follow bottom when sending and streaming
            updateFollowBottom(true);

            // Convert ToolSelectionMode to array for API
            const toolsForApi = selectedTools === AUTO_TOOL_SELECTION ? [AUTO_TOOL_SELECTION] : selectedTools;
            // In Auto mode, use all enabled MCP servers; otherwise use manually selected ones
            const mcpServerIdsForApi = selectedTools === AUTO_TOOL_SELECTION ? allEnabledMCPServerIds : selectedMCPServers;

            setEditingTargetId(null);
            // Reset input height if exiting edit mode
            if (wasEditing) {
                textAreaRef.current?.resetHeight?.();
            }

            // Send user message and trigger response generation in a single WebSocket request
            // Backend will save the message and broadcast message_added event
            await chatThreadManager.generateResponse(currentThread.id, selectedModel, userMessage, {
                replaceMessageId: editingTargetIdSnapshot ?? undefined,
                tools: toolsForApi,
                reasoningEffort: selectedModelSupportsReasoning ? reasoningEffort : undefined,
                enabledMCPServerIds: mcpServerIdsForApi,
                ...(skillsSnapshot ? { userMessageMetadata: { slashSelectedSkills: skillsSnapshot } } : {}),
            });

            shouldRollbackOptimistic = false;
        } catch (error) {
            console.error('Chat error:', error);
            if (shouldRollbackOptimistic) {
                rollbackOptimistic();
            }
            handleIsLoadingChange(false);
        }

        // Ensure input is refocused after completion
        setTimeout(() => {
            if (textAreaRef.current) {
                textAreaRef.current.focus();
            }
        }, 100);
    };

    // Keep sendMessageRef up to date with the latest sendMessage function
    sendMessageRef.current = sendMessage;

    // Provide sendMessage to context for child components (e.g., GitPRSection)
    useEffect(() => {
        const contextSendMessage = (message: string) => {
            pendingPromptContentRef.current = message;
            setTimeout(() => {
                sendMessageRef.current();
            }, 0);
        };
        setSendMessage(contextSendMessage);
        return () => {
            setSendMessage(null);
        };
    }, [setSendMessage]);

    // Sync localIsLoading with context's isGenerating
    useEffect(() => {
        setIsGenerating(localIsLoading);
    }, [localIsLoading, setIsGenerating]);

    // Handle quick reply suggestion click
    const handleSuggestionClick = useCallback((suggestion: string) => {
        // Set the suggestion as pending content and trigger send directly
        pendingPromptContentRef.current = suggestion;
        // Use setTimeout to ensure the ref is set before sendMessage reads it
        setTimeout(() => {
            sendMessageRef.current();
        }, 0);
    }, []);

    // Auto-submit handshake from the new-chat hero (src/pages/Main.tsx).
    // Main.tsx creates a thread, stores `{ threadId, content, attachments,
    // reasoningEffort }` on `window.__pendingNewChatSubmit`, then navigates
    // here. We fire sendMessage once the model + thread are ready, then clear
    // the flag.
    const autoSubmittedForThreadRef = useRef<string | null>(null);
    useEffect(() => {
        if (!threadId || !selectedModel || !currentThread || currentThread.id !== threadId) return;
        if (autoSubmittedForThreadRef.current === threadId) return;
        const pending = window.__pendingNewChatSubmit;
        if (!pending || pending.threadId !== threadId || (!pending.content && !pending.attachments?.length)) return;
        autoSubmittedForThreadRef.current = threadId;
        delete window.__pendingNewChatSubmit;
        pendingPromptContentRef.current = pending.content ?? '';
        pendingAttachmentsRef.current = pending.attachments ?? [];
        if (pending.reasoningEffort) {
            setReasoningEffort(pending.reasoningEffort);
        }
        // Defer two RAFs so React commits the reasoningEffort state and
        // useCallback re-creates sendMessage with the fresh closure before we
        // fire it via sendMessageRef.
        requestAnimationFrame(() => {
            requestAnimationFrame(() => {
                sendMessageRef.current();
            });
        });
    }, [threadId, selectedModel, currentThread]);

    if (!threadId) {
        return (
            <div className="flex items-center justify-center h-full">
                <div className="text-center text-gray-500">
                    <p className="text-lg mb-2">{t('app.name')}</p>
                    <p className="text-sm">{t('chat.newChat')}</p>
                </div>
            </div>
        );
    }

    if (!currentThread) {
        return (
            <div className="flex items-center justify-center h-full">
                <div className="text-center text-gray-500">
                    <p>{t('common.loading')}</p>
                </div>
            </div>
        );
    }

    const isThreadContentVisible = messagesVisible && threadContentReady && threadContentReadyThreadId === threadId;

    return (
        <div className="flex flex-col h-full pl-3 pb-3 pt-0 min-w-0 relative">
            {isThreadContentVisible && (currentThread.messages.length > 0 || currentThread.isGenerating) && (
                <div className="relative z-20 flex shrink-0 justify-end pb-2 pt-3 pr-16">
                    <AgentCrewPanel threadId={currentThread.id} />
                </div>
            )}

            {/* Virtualized message list */}
            <div
                ref={messagesContainerRef}
                className="flex-1 min-w-0 min-h-0 pr-16"
                style={{
                    opacity: isThreadContentVisible ? 1 : 0,
                    visibility: isThreadContentVisible ? 'visible' : 'hidden',
                    // Floating artifact bar is always rendered, so pr-16 is fixed
                    // and never animates — preventing the rightward "jump" the
                    // user-message entry would otherwise show when the sidebar
                    // auto-opens on new-chat arrival.
                    transition: isThreadContentVisible ? 'opacity 120ms cubic-bezier(0.25, 0.1, 0.25, 1)' : 'none',
                }}
            >
                <VirtualizedMessageList
                    ref={virtualizedListRef}
                    messages={visibleMessages}
                    threadId={currentThread.id}
                    threadModel={currentThread.model}
                    enableArtifacts={currentThread.enableArtifacts}
                    isLoading={localIsLoading}
                    selectedModel={selectedModel}
                    selectedTools={selectedTools}
                    selectedMCPServers={selectedMCPServers}
                    reasoningEffort={selectedModelSupportsReasoning ? reasoningEffort : undefined}
                    toolAnalysisSelectedTools={toolAnalysisSelectedTools}
                    skillAnalysisSelectedSkills={skillAnalysisSelectedSkills}
                    retrievedMemories={retrievedMemories}
                    skillExtractionByMessageId={skillExtractionByMessageId}
                    onViewExtractedSkill={handleViewExtractedSkill}
                    subagentMessages={subagentMessages}
                    deletingMessageIds={deletingMessageIds}
                    onEditRequest={handleEditRequest}
                    onBranchRequest={handleBranchRequest}
                    onRetryStart={handleRetryStart}
                    onRollbackRequest={handleRollbackRequest}
                    onScroll={handleVirtualizedScroll}
                    onVisibleMessageChange={handleVisibleMessageChange}
                    scrollKey={threadId}
                    onInitialScrollComplete={handleInitialScrollComplete}
                    footerContent={
                        <>
                            {/* Standalone approval cards for pending approvals without matching tool parts */}
                            <PendingApprovalCards threadId={threadId} messages={visibleMessages} />
                            {/* Typing indicator */}
                            {((localIsLoading || retryingMessageId) &&
                                visibleMessages.length > 0 &&
                                (retryingMessageId || visibleMessages[visibleMessages.length - 1].message.role === 'user')) ||
                            isCompacting ||
                            compactionInfo ? (
                                <>
                                    {isImageGenerating && (
                                        <div className="flex items-start justify-start">
                                            <div className="px-4 py-2">
                                                <div className="relative w-[280px] h-[280px] rounded-2xl overflow-hidden border border-border/40 bg-gradient-to-br from-muted/40 to-muted/20">
                                                    <div
                                                        className="absolute inset-0"
                                                        style={{
                                                            background:
                                                                'linear-gradient(135deg, transparent 30%, hsl(var(--primary) / 0.07) 50%, transparent 70%)',
                                                            backgroundSize: '400% 400%',
                                                            animation: 'img-gen-shimmer 2.5s ease-in-out infinite',
                                                        }}
                                                    />
                                                    <div
                                                        className="absolute inset-0 flex items-center justify-center"
                                                        style={{ animation: 'img-gen-breathe 2.8s ease-in-out infinite' }}
                                                    >
                                                        <div className="flex flex-col items-center gap-3 text-muted-foreground/50">
                                                            <svg
                                                                className="w-7 h-7"
                                                                style={{ animation: 'img-gen-icon 2.8s ease-in-out infinite' }}
                                                                viewBox="0 0 24 24"
                                                                fill="none"
                                                                stroke="currentColor"
                                                                strokeWidth="1.5"
                                                                strokeLinecap="round"
                                                                strokeLinejoin="round"
                                                            >
                                                                <path d="M18.37 2.63 14 7l-1.59-1.59a2 2 0 0 0-2.82 0L8 7l9 9 1.59-1.59a2 2 0 0 0 0-2.82L17 10l4.37-4.37a2.12 2.12 0 1 0-3-3Z" />
                                                                <path d="M9 8c-2 3-4 3.5-7 4l8 10c2-1 6-5 6-7" />
                                                                <path d="M14.5 17.5 4.5 15" />
                                                            </svg>
                                                            <span className="text-xs font-medium tracking-wide">Generating image...</span>
                                                        </div>
                                                    </div>
                                                    <style>{`
                                                        @keyframes img-gen-shimmer {
                                                            0% { background-position: 200% 200%; }
                                                            100% { background-position: -200% -200%; }
                                                        }
                                                        @keyframes img-gen-breathe {
                                                            0%, 100% { opacity: 0.5; }
                                                            50% { opacity: 1; }
                                                        }
                                                        @keyframes img-gen-icon {
                                                            0%, 100% { transform: scale(1) rotate(0deg); opacity: 0.5; }
                                                            50% { transform: scale(1.1) rotate(3deg); opacity: 1; }
                                                        }
                                                    `}</style>
                                                </div>
                                            </div>
                                        </div>
                                    )}
                                    {!isImageGenerating && (
                                        <TypingIndicator
                                            toolAnalysisStage={toolAnalysisStage}
                                            toolAnalysisMessage={toolAnalysisMessage}
                                            selectedTools={toolAnalysisSelectedTools}
                                            skillAnalysisStage={skillAnalysisStage}
                                            skillAnalysisMessage={skillAnalysisMessage}
                                            selectedSkills={skillAnalysisSelectedSkills}
                                            memoryRetrievalStage={memoryRetrievalStage}
                                            memoryRetrievalMessage={memoryRetrievalMessage}
                                            retrievedMemories={retrievedMemories}
                                            isCompacting={isCompacting}
                                            compactionInfo={compactionInfo}
                                        />
                                    )}
                                </>
                            ) : null}
                        </>
                    }
                />
            </div>

            {!followBottom && inputHeight > 0 && (
                <Button
                    onClick={() => {
                        updateFollowBottom(true);
                        scrollToBottom();
                    }}
                    title={t('chat.followBottom')}
                    size="icon"
                    variant="outline"
                    className="scroll-to-bottom-button absolute w-10 h-10 rounded-full left-1/2 -translate-x-1/2 z-10 border border-border/60 bg-background/70 text-foreground/80 shadow-2xl transition-transform duration-200 hover:scale-110 hover:text-foreground supports-[backdrop-filter]:backdrop-blur-lg dark:border-white/10 dark:bg-background/30 dark:text-white/80"
                    style={{ bottom: `${inputHeight + 16 + 10}px` }}
                >
                    <ArrowDown />
                </Button>
            )}

            {/* Share button - temporarily hidden until feature is complete */}
            {/* {currentThread && currentThread.messages.length > 0 && (
                <Tooltip>
                    <TooltipTrigger asChild>
                        <Button
                            onClick={() => {
                                window.ipcRenderer.invoke('share-window-open', {
                                    messages: currentThread.messages,
                                    title: currentThread.title,
                                    threadId: currentThread.id,
                                });
                            }}
                            size="icon"
                            variant="outline"
                            className="absolute w-9 h-9 rounded-full right-4 z-10 border border-border/60 bg-background/70 text-foreground/80 shadow-lg transition-transform duration-200 hover:scale-110 hover:text-foreground supports-[backdrop-filter]:backdrop-blur-lg dark:border-white/10 dark:bg-background/30 dark:text-white/80"
                            style={{ bottom: `${inputHeight + 16 + 10}px` }}
                        >
                            <Share2 className="h-4 w-4" />
                        </Button>
                    </TooltipTrigger>
                    <TooltipContent side="left">{t('share.title')}</TooltipContent>
                </Tooltip>
            )} */}

            <div
                ref={inputContainerRef}
                className="relative w-full transition-opacity ease-out pr-2.5"
                style={{
                    opacity: inputVisible ? 1 : 0,
                    transitionDuration: immediate ? '0ms' : `${fadeDuration}ms`,
                }}
            >
                {sanitizedGenerationError && (
                    <div className="mb-4 flex items-start gap-2 rounded-lg border border-destructive/40 bg-destructive/10 px-3 py-2 text-sm text-destructive">
                        <AlertTriangle className="mt-0.5 h-4 w-4 flex-shrink-0" />
                        <div className="flex-1">
                            <p className="font-medium">{t('errors.generationError')}</p>
                            <p className="text-xs text-destructive/90 whitespace-pre-wrap break-words">{sanitizedGenerationError}</p>
                        </div>
                        <button
                            type="button"
                            aria-label={t('common.close')}
                            className="rounded-full p-1 text-destructive transition-colors hover:bg-destructive/10"
                            onClick={() => setGenerationError(null)}
                        >
                            <XIcon className="h-3.5 w-3.5" />
                        </button>
                    </div>
                )}

                {/* Todo list indicator */}
                {todos.length > 0 && <TodoListIndicator todos={todos} className="mb-2" isGenerating={localIsLoading} onClear={clearTodos} />}

                {/* Edit mode indicator */}
                {editingTargetId && (
                    <div className="mb-2 flex items-center justify-between rounded-lg border border-border/50 bg-muted/30 px-3 py-2">
                        <div className="flex items-center gap-2 text-sm text-foreground">
                            <Pencil className="h-4 w-4" />
                            <span>{t('chat.editMode')}</span>
                        </div>
                        <button
                            type="button"
                            aria-label={t('common.cancel')}
                            className="rounded-full p-1 text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
                            onClick={() => {
                                setEditingTargetId(null);
                                handleInputChange('');
                                setAttachedFiles([]);
                                textAreaRef.current?.resetHeight?.();
                                if (threadId) {
                                    saveThreadState(threadId, { input: '', attachedFiles: [] });
                                }
                            }}
                        >
                            <XIcon className="h-4 w-4" />
                        </button>
                    </div>
                )}

                {/* Queued messages indicator */}
                {queuedMessages.length > 0 && (
                    <div className="mb-2 rounded-lg border border-border/50 bg-muted/30 overflow-hidden">
                        {/* Header */}
                        <div className="flex items-center justify-between px-3 py-2 border-b border-border/30">
                            <div className="flex items-center gap-2 text-sm text-muted-foreground">
                                <Clock className="h-4 w-4" />
                                <span>{t('chat.queuedMessages.count', { count: queuedMessages.length })}</span>
                            </div>
                            <Button
                                type="button"
                                size="icon"
                                variant="ghost"
                                className="h-7 w-7 rounded-full hover:bg-primary/10"
                                onClick={() => {
                                    // Stop current generation and send queued messages
                                    stopCurrentGeneration().then(() => {
                                        sendQueuedMessages();
                                    });
                                }}
                                title={t('chat.queuedMessages.sendNow')}
                            >
                                <ArrowUpIcon className="h-4 w-4" />
                            </Button>
                        </div>
                        {/* Queued message list */}
                        <div className="max-h-32 overflow-y-auto">
                            {queuedMessages.map((msg, index) => (
                                <div
                                    key={msg.id}
                                    className={cn(
                                        'flex items-start justify-between gap-2 px-3 py-2',
                                        index !== queuedMessages.length - 1 && 'border-b border-border/20'
                                    )}
                                >
                                    <p className="flex-1 text-sm text-foreground line-clamp-2 break-words">
                                        {msg.content || (msg.attachedFiles.length > 0 ? `[${msg.attachedFiles.length} ${t('chat.queuedMessages.files')}]` : '')}
                                    </p>
                                    <button
                                        type="button"
                                        aria-label={t('common.delete')}
                                        className="shrink-0 rounded-full p-1 text-muted-foreground transition-colors hover:bg-destructive/10 hover:text-destructive"
                                        onClick={() => removeQueuedMessage(msg.id)}
                                    >
                                        <Trash2 className="h-3.5 w-3.5" />
                                    </button>
                                </div>
                            ))}
                        </div>
                    </div>
                )}

                {/* Quick reply suggestions */}
                {quickReplySuggestions.length > 0 && !editingTargetId && (settings?.chat?.autoSuggestions?.enabled ?? true) && (
                    <div className="mb-2">
                        <Suggestions className="py-1">
                            {quickReplySuggestions.map((suggestion, index) => (
                                <Suggestion key={index} suggestion={suggestion} onClick={handleSuggestionClick} disabled={localIsLoading} />
                            ))}
                        </Suggestions>
                    </div>
                )}

                {/* Quote display above input */}
                <QuoteDisplay />

                <ChatComposer
                    input={input}
                    onInputChange={handleInputChange}
                    attachments={attachedFiles}
                    onFileSelect={handleFileSelect}
                    onImagePaste={handleImagePaste}
                    onRemoveAttachment={handleRemoveFile}
                    selectedModel={selectedModel}
                    onModelChange={handleModelChange}
                    selectedTools={selectedTools}
                    onToolsChange={handleSelectedToolsChange}
                    selectedMCPServers={selectedMCPServers}
                    onMCPServersChange={handleSelectedMCPServersChange}
                    toolsCompactView={toolsCompactView}
                    onToolsCompactViewChange={handleToolsCompactViewChange}
                    selectedSkillIds={currentThread?.skillIds ?? getDefaultSkillSelection()}
                    onSkillsChange={handleSkillsChange}
                    reasoningEffort={reasoningEffort}
                    onReasoningEffortChange={handleReasoningEffortChange}
                    workspaceId={currentThread?.workspaceId}
                    onWorkspaceChange={handleWorkspaceChange}
                    enableArtifacts={currentThread?.enableArtifacts ?? false}
                    onArtifactsChange={handleArtifactsChange}
                    isIncognito={currentThread?.isIncognito ?? false}
                    onIncognitoChange={handleIncognitoChange}
                    models={models}
                    threadHasMessages={(currentThread?.messages?.length ?? 0) > 0}
                    onSubmit={sendMessage}
                    isStreaming={localIsLoading}
                    onStop={stopCurrentGeneration}
                    errorMode={!!generationError}
                    textareaRef={textAreaRef}
                    textareaSkillTokens={slashSelectedSkills}
                    onTextareaHeightChange={handleTextareaHeightChange}
                    overlay={
                        <div className="absolute z-50 pointer-events-none" style={{ top: '-14px', left: '-4px', right: '-4px', height: '42px' }}>
                            <SnowAccumulation variant="piling-rounded" borderRadius={12} />
                        </div>
                    }
                    toolsExtras={
                        <>
                            {contextUsage && (
                                <Tooltip>
                                    <TooltipTrigger asChild>
                                        <div
                                            className={cn(
                                                'flex items-center gap-1 px-1.5 py-0.5 rounded text-xs font-medium cursor-help transition-colors',
                                                contextUsage.usagePercent < 50 && 'text-muted-foreground/60',
                                                contextUsage.usagePercent >= 50 && contextUsage.usagePercent < 75 && 'text-yellow-600 dark:text-yellow-500',
                                                contextUsage.usagePercent >= 75 && 'text-orange-600 dark:text-orange-500'
                                            )}
                                        >
                                            <Gauge className="size-3" />
                                            <span>{Math.round(contextUsage.usagePercent)}%</span>
                                        </div>
                                    </TooltipTrigger>
                                    <TooltipContent side="top">
                                        <div className="text-xs">
                                            <p className="font-medium">{t('chat.contextUsage.title')}</p>
                                            <p className="text-muted-foreground">
                                                {t('chat.contextUsage.tokens', {
                                                    used: contextUsage.totalTokens.toLocaleString(),
                                                    total: contextUsage.contextWindow.toLocaleString(),
                                                })}
                                            </p>
                                        </div>
                                    </TooltipContent>
                                </Tooltip>
                            )}
                            <PluginStatusBarInline />
                        </>
                    }
                    rightExtras={<DebugPanelToggle />}
                >
                    <PromptsPicker
                        open={promptsPickerOpen}
                        onOpenChange={setPromptsPickerOpen}
                        onSelect={handlePromptSelect}
                        searchValue={promptsSearchValue}
                        acpCommands={acpCommands}
                        pluginCommands={pluginCommands}
                        builtInCommands={builtInCommands}
                        skills={enabledSkills}
                    />
                    <WorkspaceFilesPicker
                        open={filesPickerOpen}
                        onOpenChange={setFilesPickerOpen}
                        onSelect={handleWorkspaceFileSelect}
                        searchValue={filesSearchValue}
                        files={fileTree}
                    />
                </ChatComposer>
            </div>

            {/* Conversation Timeline - pinned to viewport right, vertically
                centered in the space between the floating artifact bar's
                actual rendered bottom and the composer's top. The bar
                publishes its viewport-bottom into --floating-artifact-bar-
                bottom via a ResizeObserver in ArtifactSidebar, so this
                positioning auto-adjusts to badge changes, theme tweaks,
                future tabs, etc. — no magic numbers. Hidden when the
                sidebar is open since right-3 in viewport falls inside the
                sidebar's territory there. */}
            {showTimeline && !isArtifactSidebarOpen && (
                <ConversationTimeline
                    messages={visibleMessages}
                    currentMessageId={currentVisibleMessageId ?? undefined}
                    onMessageClick={scrollToMessage}
                    className="fixed right-3 -translate-y-1/2 z-30"
                    style={{
                        top: `calc((var(--floating-artifact-bar-bottom, 256px) + 16px + 100vh - ${inputHeight}px - 12px) / 2)`,
                    }}
                />
            )}

            {/* Unified Debug Panel — portals to document.body */}
            <DebugPanelWrapper />
        </div>
    );
}
