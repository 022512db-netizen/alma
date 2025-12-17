import { TextUIPart, UIMessage } from 'ai';
import { chatApiClient, ChatThread, ChatMessage, ChatThreadWithMessages, BroadcastMessage, GenerationCompletedData } from '@/services';
import type { ReasoningEffort } from '@/components/ReasoningEffortAction';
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
    async getThreads(): Promise<ChatThread[]> {
        try {
            const threads = await chatApiClient.getAllThreads();
            // Sort by updatedAt descending, with id as secondary key for stable sorting
            const sortedThreads = threads.sort((a, b) => {
                const timeDiff = new Date(b.updatedAt).getTime() - new Date(a.updatedAt).getTime();
                if (timeDiff !== 0) return timeDiff;
                // Use id as secondary sort key for stability when timestamps are equal
                return a.id.localeCompare(b.id);
            });

            // Move any empty chat to the top, but don't create or delete here
            // For performance, we'll just check title for now in getThreads
            // The real empty check happens in focusEmptyChat when needed
            const possibleEmptyChats = sortedThreads.filter(thread => thread.title === 'New Chat');

            if (possibleEmptyChats.length > 0) {
                const emptyChat = possibleEmptyChats[0];
                const otherThreads = sortedThreads.filter(t => t.id !== emptyChat.id);
                return [emptyChat, ...otherThreads];
            }

            return sortedThreads;
        } catch (error) {
            console.error('Failed to get threads:', error);
            return [];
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

    async createThread(title?: string, model?: string, enableArtifacts?: boolean): Promise<ChatThread> {
        try {
            const thread = await chatApiClient.createThread(title || 'New Chat', model, enableArtifacts);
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

                // Update the thread to move it to the top of the list
                const updatedThread = await this.updateThread(targetChat.id, {
                    updatedAt: new Date().toISOString(),
                });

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

    // Message management
    async addMessage(
        threadId: string,
        message: { role: UIMessage['role']; parts: UIMessage['parts'] },
        options?: { replaceMessageId?: string; tools?: string[]; reasoningEffort?: ReasoningEffort; fromQuickChat?: boolean; model?: string }
    ): Promise<ChatMessage | undefined> {
        try {
            console.log('=== FRONTEND ADD MESSAGE DEBUG ===');
            console.log('Thread ID:', threadId);
            console.log('Message role:', message.role);
            console.log('Message parts count:', message.parts.length);
            console.log('Message parts:', JSON.stringify(message.parts, null, 2));

            const newMessage = await chatApiClient.addMessage(threadId, message.role, message.parts, {
                replaceMessageId: options?.replaceMessageId,
            });

            // Track message sent (only for user messages to avoid double counting)
            if (message.role === 'user') {
                const textLength = message.parts.filter(p => p.type === 'text').reduce((sum, p) => sum + (p.text?.length ?? 0), 0);
                // Parse model string format: "providerId:modelId"
                const [providerName, modelName] = options?.model?.split(':') ?? [undefined, undefined];
                posthog.capture(AnalyticsEvents.MESSAGE_SENT, {
                    thread_id: threadId,
                    has_attachments: message.parts.some(p => p.type !== 'text'),
                    text_length: textLength,
                    enabled_tools_count: options?.tools?.length ?? 0,
                    reasoning_effort: options?.reasoningEffort,
                    from_quickchat: options?.fromQuickChat ?? false,
                    provider_name: providerName,
                    model_name: modelName,
                });
            }

            // Title generation is now handled by the backend using the tool model
            // after the first assistant response is generated

            return newMessage;
        } catch (error) {
            console.error('Failed to add message:', error);
            return undefined;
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

            const targetIndex = sourceThread.messages.findIndex(m => m.id === targetMessageId);
            if (targetIndex === -1) {
                throw new Error('Target message not found in source thread');
            }

            const anchorMessage = sourceThread.messages[targetIndex];
            const branchTitle = options?.title || this.buildBranchTitle(sourceThread, anchorMessage);

            const branchThread = await this.createThread(branchTitle, sourceThread.model);
            const messagesToCopy = sourceThread.messages.slice(0, targetIndex + 1);

            for (const message of messagesToCopy) {
                const parts = message.message.parts;
                if (!parts || parts.length === 0) {
                    continue;
                }

                // Copy message with metadata (including reasoningDuration) to preserve reasoning state
                await chatApiClient.addMessage(branchThread.id, message.message.role, parts, {
                    metadata: message.metadata as Record<string, unknown>,
                });
            }

            const hydratedBranch = await this.getThread(branchThread.id);

            this.notifyListeners({
                type: 'thread_focus',
                data: { threadId: branchThread.id },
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
            enabledMCPServerIds?: string[];
            replaceMessageId?: string;
            fromQuickChat?: boolean;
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

    async switchMessageVersion(messageId: string, direction: 'prev' | 'next'): Promise<void> {
        try {
            await chatApiClient.switchMessageVersion(messageId, direction);
        } catch (error) {
            console.error('Failed to switch message version:', error);
            throw error;
        }
    }

    // Tool permission decision
    async submitToolPermissionDecision(toolCallId: string, decision: 'approved' | 'approved_all' | 'denied', reason?: string): Promise<void> {
        try {
            await chatApiClient.submitToolPermissionDecision(toolCallId, decision, reason);
        } catch (error) {
            console.error('Failed to submit tool permission decision:', error);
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

    private buildBranchTitle(sourceThread: ChatThreadWithMessages, anchorMessage: ChatMessage): string {
        const sanitizedThreadTitle = sourceThread.title && sourceThread.title !== 'New Chat' ? sourceThread.title : '';
        const snippet = this.extractTextFromMessage(anchorMessage) || this.extractTextFromMessage(sourceThread.messages[0]);
        const baseTitle = sanitizedThreadTitle || snippet || 'New Chat';
        if (baseTitle.toLowerCase().includes('branch')) {
            return baseTitle;
        }
        return `${baseTitle} (Branch)`;
    }

    private extractTextFromMessage(message?: ChatMessage, maxLength = 60): string {
        if (!message?.message?.parts) return '';
        for (const part of message.message.parts) {
            if ((part as TextUIPart).type === 'text' && typeof (part as TextUIPart).text === 'string') {
                const text = (part as TextUIPart).text.trim();
                if (text) {
                    return text.length > maxLength ? `${text.slice(0, maxLength)}…` : text;
                }
            }
        }
        return '';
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
