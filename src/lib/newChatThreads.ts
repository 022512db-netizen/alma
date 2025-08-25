import { FileUIPart, TextUIPart, UIMessage } from 'ai';
import { chatApiClient, ChatThread, ChatMessage, ChatThreadWithMessages, BroadcastMessage } from '@/services';

export type { ChatThread, ChatMessage, ChatThreadWithMessages };

class NewChatThreadManager {
    private listeners: ((message: BroadcastMessage) => void)[] = [];

    constructor() {
        this.initialize();
    }

    private async initialize() {
        await chatApiClient.initialize();

        // Listen for thread changes
        chatApiClient.addThreadListener(threads => {
            this.notifyListeners(threads);
        });
    }

    // Thread management
    async getThreads(): Promise<ChatThread[]> {
        try {
            const threads = await chatApiClient.getAllThreads();
            const sortedThreads = threads.sort((a, b) => new Date(b.updatedAt).getTime() - new Date(a.updatedAt).getTime());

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

    async createThread(title?: string, model?: string): Promise<ChatThread> {
        try {
            const thread = await chatApiClient.createThread(title || 'New Chat', model);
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

    async updateThreadTitle(id: string, title: string): Promise<ChatThread | undefined> {
        try {
            const thread = await chatApiClient.updateThread(id, { title });
            return thread;
        } catch (error) {
            console.error('Failed to update thread title:', error);
            return undefined;
        }
    }

    async updateThread(id: string, updates: Partial<Omit<ChatThread, 'id' | 'created_at'>>): Promise<ChatThread | undefined> {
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
        message: { role: 'user'; parts: Array<TextUIPart | FileUIPart> },
        options?: { replaceMessageId?: string }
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

            // Auto-generate title for first user message
            if (message.role === 'user') {
                const thread = await chatApiClient.getThread(threadId);
                if (thread.title === 'New Chat' && thread.messages.filter(m => m.message.role === 'user').length === 1) {
                    // Extract text content for title generation
                    let textContent = '';
                    const textPart = message.parts.find(part => part.type === 'text');
                    textContent = textPart ? textPart.text : 'Image message';
                    const title = textContent.length > 30 ? textContent.substring(0, 30) + '...' : textContent;
                    await this.updateThreadTitle(threadId, title);
                }
            }

            return newMessage;
        } catch (error) {
            console.error('Failed to add message:', error);
            return undefined;
        }
    }

    async deleteMessage(messageId: string): Promise<boolean> {
        try {
            await chatApiClient.deleteMessage(messageId);
            // Notify listeners so UI can update immediately
            this.notifyListeners({
                type: 'message_deleted',
                data: { id: messageId },
                timestamp: new Date().toISOString(),
            });
            return true;
        } catch (error) {
            console.error('Failed to delete message:', error);
            return false;
        }
    }

    // Chat generation
    async generateResponse(threadId: string, model: string, messages: Array<UIMessage>, options?: { retryOfMessageId?: string }): Promise<void> {
        try {
            await chatApiClient.generateResponse(threadId, model, messages, options);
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
