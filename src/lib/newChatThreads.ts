import { UIMessage } from 'ai';
import { chatApiClient, ChatThread, ChatMessage, ChatThreadWithMessages, BroadcastMessage, GenerationCompletedData } from '@/services';
import { settingsApiService } from '@/services/settingsApiService';
import type { ReasoningEffort } from '@/components/ReasoningEffortAction';
import { getLastReasoningEffort } from '@/lib/lastReasoningEffort';
import posthog from 'posthog-js';
import { AnalyticsEvents } from '@/hooks/useAnalytics';

export type { ChatThread, ChatMessage, ChatThreadWithMessages };

class NewChatThreadManager {
    private listeners: ((message: BroadcastMessage) => void)[] = [];

    constructor() {
        this.initialize();
    }

    private async initialize() {
        await chatApiClient.initialize();

        // Listen for thread changes
        chatApiClient.addThreadListener(message => {
            // Handle generation_completed event for analytics
            if (message.type === 'generation_completed') {
                const data = message.data as GenerationCompletedData;
                posthog.capture(AnalyticsEvents.GENERATION_COMPLETED, {
                    thread_id: data.threadId,
                    provider_name: data.providerId,
                    model_name: data.model,
                    input_tokens: data.usage?.inputTokens,
                    output_tokens: data.usage?.outputTokens,
                    total_tokens: data.usage?.totalTokens,
                    reasoning_tokens: data.usage?.reasoningTokens,
                    cached_input_tokens: data.usage?.cachedInputTokens,
                    tool_calls_count: data.toolCallsCount,
                    duration_ms: data.durationMs,
                });
            }
            this.notifyListeners(message);
        });
    }

    // Thread management
    async getThreads(showExternal?: boolean): Promise<ChatThread[]> {
        try {
            const threads = await chatApiClient.getAllThreads(showExternal);
            // Sort:
            // 1) Favorites first
            // 2) Pinned favorites first (manual order)
            // 3) Within pinned favorites: manual order desc, then recency
            // 4) Otherwise: recency
            // Use id as secondary key for stability
            const sortedThreads = threads.sort((a, b) => {
                const aIsFav = a.isFavorited ? 1 : 0;
                const bIsFav = b.isFavorited ? 1 : 0;
                if (aIsFav !== bIsFav) return bIsFav - aIsFav;

                const aPinned = a.isFavoritePinned ? 1 : 0;
                const bPinned = b.isFavoritePinned ? 1 : 0;
                if (aPinned !== bPinned) return bPinned - aPinned;

                const aOrder = a.favoritePinnedOrder ?? 0;
                const bOrder = b.favoritePinnedOrder ?? 0;
                if (aPinned && bPinned && aOrder !== bOrder) return bOrder - aOrder;

                const timeDiff = new Date(b.updatedAt).getTime() - new Date(a.updatedAt).getTime();
                if (timeDiff !== 0) return timeDiff;

                return a.id.localeCompare(b.id);
            });

            // No "empty chat on top" hoist: it went by title alone, so any old
            // thread whose title was never generated ('New Chat', with messages)
            // sat above everything, and deleting it promoted the next one.
            return sortedThreads;
        } catch (error) {
            // Rethrow instead of answering []: SWR caches a resolved [] as the
            // real list and never retries, so a fetch that raced a server
            // still starting (first launch after an update) left every
            // project empty until a restart. An error keeps the last list and
            // lets SWR retry.
            console.error('Failed to get threads:', error);
            throw error;
        }
    }

    async getThread(id: string): Promise<ChatThreadWithMessages | undefined> {
        try {
            const thread = await chatApiClient.getThread(id);
            return thread;
        } catch (error) {
            console.error('Failed to get thread:', error);
            return undefined;
        }
    }

    async createThread(title?: string, model?: string, enableArtifacts?: boolean, workspaceId?: string): Promise<ChatThread> {
        try {
            const thread = await chatApiClient.createThread(title || 'New Chat', model, enableArtifacts, workspaceId, getLastReasoningEffort());
            // Track thread creation
            posthog.capture(AnalyticsEvents.THREAD_CREATED, {
                thread_id: thread.id,
                has_model: !!model,
                enable_artifacts: !!enableArtifacts,
            });
            return thread;
        } catch (error) {
            console.error('Failed to create thread:', error);
            throw error;
        }
    }

    async focusEmptyChat(): Promise<ChatThread | undefined> {
        try {
            const threads = await chatApiClient.getAllThreads();

            // Find empty chats by checking messages
            const emptyChats: ChatThread[] = [];
            for (const thread of threads) {
                if (thread.title === 'New Chat') {
                    try {
                        const messages = await chatApiClient.getMessages(thread.id);
                        if (messages.length === 0) {
                            emptyChats.push(thread);
                        }
                    } catch (error) {
                        console.error(`Failed to get messages for thread ${thread.id}:`, error);
                    }
                }
            }

            let targetChat: ChatThread;

            if (emptyChats.length === 0) {
                // Create a new empty chat if none exists
                targetChat = await this.createThread();
            } else {
                // Use the first empty chat and update its timestamp to move it to top
                targetChat = emptyChats[0];

                // Get default workspace from settings
                let defaultWorkspaceId: string | undefined;
                try {
                    const settings = await settingsApiService.loadSettings();
                    defaultWorkspaceId = settings?.general?.defaultWorkspaceId;
                } catch {
                    // Ignore settings load errors
                }

                // Update the thread to move it to the top of the list
                // Also update workspaceId if there's a default workspace configured
                const updatePayload: { updatedAt: string; workspaceId?: string; reasoningEffort: ReasoningEffort } = {
                    updatedAt: new Date().toISOString(),
                    // A reused empty chat is still a "new chat": same starting effort as a fresh one
                    reasoningEffort: getLastReasoningEffort(),
                };
                if (defaultWorkspaceId && targetChat.workspaceId !== defaultWorkspaceId) {
                    updatePayload.workspaceId = defaultWorkspaceId;
                }

                const updatedThread = await this.updateThread(targetChat.id, updatePayload);

                if (updatedThread) {
                    targetChat = updatedThread;
                }

                // Clean up extra empty chats in background
                if (emptyChats.length > 1) {
                    const oldEmptyChats = emptyChats.slice(1);
                    // Delete in background without awaiting to avoid blocking
                    setTimeout(async () => {
                        for (const oldEmpty of oldEmptyChats) {
                            try {
                                await this.deleteThread(oldEmpty.id);
                            } catch (error) {
                                console.error('Failed to cleanup old empty chat:', error);
                            }
                        }
                    }, 100);
                }
            }

            // Notify listeners about focusing the chat
            this.notifyListeners({
                type: 'thread_focus',
                data: {
                    threadId: targetChat.id,
                },
                timestamp: new Date().toISOString(),
            });

            return targetChat;
        } catch (error) {
            console.error('Failed to focus empty chat:', error);
            return undefined;
        }
    }

    async updateThreadTitle(id: string, title: string, options?: { skipUpdatedAt?: boolean }): Promise<ChatThread | undefined> {
        try {
            const thread = await chatApiClient.updateThread(id, { title, skipUpdatedAt: options?.skipUpdatedAt });
            return thread;
        } catch (error) {
            console.error('Failed to update thread title:', error);
            return undefined;
        }
    }

    async updateThread(id: string, updates: Partial<Omit<ChatThread, 'id' | 'created_at'>> & { skipUpdatedAt?: boolean }): Promise<ChatThread | undefined> {
        try {
            const thread = await chatApiClient.updateThread(id, updates);
            return thread;
        } catch (error) {
            console.error('Failed to update thread:', error);
            return undefined;
        }
    }

    async deleteThread(id: string): Promise<boolean> {
        try {
            await chatApiClient.deleteThread(id);
            return true;
        } catch (error) {
            console.error('Failed to delete thread:', error);
            return false;
        }
    }

    async branchThreadFromMessage(
        sourceThread: ChatThreadWithMessages,
        targetMessageId: string,
        options?: { title?: string }
    ): Promise<ChatThreadWithMessages | undefined> {
        try {
            if (!sourceThread) {
                throw new Error('Source thread is required to branch');
            }

            // Use backend API to branch thread in a single request
            const hydratedBranch = await chatApiClient.branchThread(sourceThread.id, targetMessageId, options?.title);

            this.notifyListeners({
                type: 'thread_focus',
                data: { threadId: hydratedBranch.id },
                timestamp: new Date().toISOString(),
            });

            return hydratedBranch;
        } catch (error) {
            console.error('Failed to branch thread:', error);
            throw error;
        }
    }

    async deleteMessage(messageId: string, threadId?: string): Promise<boolean> {
        try {
            await chatApiClient.deleteMessage(messageId);
            // Notify listeners so UI can update immediately
            this.notifyListeners({
                type: 'message_deleted',
                data: { id: messageId, threadId },
                timestamp: new Date().toISOString(),
            });
            return true;
        } catch (error) {
            console.error('Failed to delete message:', error);
            return false;
        }
    }

    // Chat generation - two modes:
    // 1. Send new message: pass userMessage, backend saves it and generates response
    // 2. Retry mode: pass null userMessage with retryOfMessageId, backend reads from DB
    async generateResponse(
        threadId: string,
        model: string,
        userMessage: { role: UIMessage['role']; parts: UIMessage['parts'] } | null,
        options?: {
            retryOfMessageId?: string;
            tools?: string[];
            reasoningEffort?: ReasoningEffort;
            fastMode?: boolean;
            enabledMCPServerIds?: string[];
            replaceMessageId?: string;
            regenerate?: boolean;
            fromQuickChat?: boolean;
            userMessageMetadata?: Record<string, unknown>;
            hummingbirdContext?: {
                frontApp: unknown;
                traversal: unknown;
            };
        }
    ): Promise<void> {
        try {
            // Track message sent analytics (only for new user messages, not retries)
            if (userMessage && userMessage.role === 'user') {
                const textLength = userMessage.parts.filter(p => p.type === 'text').reduce((sum, p) => sum + ((p as { text?: string }).text?.length ?? 0), 0);
                // Parse model string format: "providerId:modelId"
                const [providerName, modelName] = model?.split(':') ?? [undefined, undefined];
                posthog.capture(AnalyticsEvents.MESSAGE_SENT, {
                    thread_id: threadId,
                    has_attachments: userMessage.parts.some(p => p.type !== 'text'),
                    text_length: textLength,
                    enabled_tools_count: options?.tools?.length ?? 0,
                    reasoning_effort: options?.reasoningEffort,
                    from_quickchat: options?.fromQuickChat ?? false,
                    provider_name: providerName,
                    model_name: modelName,
                });
            }

            await chatApiClient.generateResponse(threadId, model, userMessage, options);
        } catch (error) {
            console.error('Failed to generate response:', error);
            throw error;
        }
    }

    // Steering: send a user message into a running generation. The server folds it
    // into the turn at the next step boundary (or starts a normal turn if the
    // generation just finished).
    async steerGeneration(
        threadId: string,
        model: string,
        userMessage: { role: UIMessage['role']; parts: UIMessage['parts'] },
        options?: {
            tools?: string[];
            reasoningEffort?: ReasoningEffort;
            fastMode?: boolean;
            enabledMCPServerIds?: string[];
            userMessageMetadata?: Record<string, unknown>;
        }
    ): Promise<void> {
        try {
            await chatApiClient.steerGeneration(threadId, model, userMessage, options);
        } catch (error) {
            console.error('Failed to steer generation:', error);
            throw error;
        }
    }

    async switchMessageVersion(messageId: string, direction: 'prev' | 'next'): Promise<void> {
        try {
            await chatApiClient.switchMessageVersion(messageId, direction);
        } catch (error) {
            console.error('Failed to switch message version:', error);
            throw error;
        }
    }

    // Stop generation
    async stopGeneration(threadId: string): Promise<void> {
        try {
            await chatApiClient.stopGeneration(threadId);
        } catch (error) {
            console.error('Failed to stop generation:', error);
            throw error;
        }
    }

    // Event listeners for thread changes
    addListener(callback: (message: BroadcastMessage) => void): () => void {
        this.listeners.push(callback);
        return () => {
            const index = this.listeners.indexOf(callback);
            if (index !== -1) {
                this.listeners.splice(index, 1);
            }
        };
    }

    private notifyListeners(message: BroadcastMessage): void {
        this.listeners.forEach(callback => {
            try {
                callback(message);
            } catch (error) {
                console.error('Chat thread listener error:', error);
            }
        });
    }

    // Public method to trigger thread focus highlight animation
    focusThread(threadId: string): void {
        this.notifyListeners({
            type: 'thread_focus',
            data: { threadId },
            timestamp: new Date().toISOString(),
        });
    }

    // Utility methods for compatibility with existing code
    clearAllThreads(): void {
        // This would require a backend endpoint to clear all data
        console.warn('clearAllThreads not implemented - data is now persistent');
    }

    // Clean up resources
    disconnect(): void {
        chatApiClient.disconnect();
        this.listeners = [];
    }
}

export const newChatThreadManager = new NewChatThreadManager();
