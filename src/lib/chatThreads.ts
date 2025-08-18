/* eslint-disable @typescript-eslint/no-explicit-any */
export interface ChatMessage {
    id: string;
    role: 'user' | 'assistant' | 'system';
    content: string;
    timestamp: Date;
}

export interface ChatThread {
    id: string;
    title: string;
    messages: ChatMessage[];
    createdAt: Date;
    updatedAt: Date;
    model?: string;
}

class ChatThreadManager {
    private static readonly STORAGE_KEY = 'chat-threads';
    private threads: ChatThread[] = [];
    private listeners: ((threads: ChatThread[]) => void)[] = [];

    constructor() {
        this.loadThreads();
    }

    // Load chat history
    private loadThreads(): void {
        try {
            const stored = localStorage.getItem(ChatThreadManager.STORAGE_KEY);
            if (stored) {
                const parsed = JSON.parse(stored);
                this.threads = parsed.map((thread: any) => ({
                    ...thread,
                    createdAt: new Date(thread.createdAt),
                    updatedAt: new Date(thread.updatedAt),
                    messages: thread.messages.map((msg: any) => ({
                        ...msg,
                        timestamp: new Date(msg.timestamp),
                    })),
                }));
            }
        } catch (error) {
            console.error('Failed to load chat threads:', error);
            this.threads = [];
        }
    }

    // Save chat history
    private saveThreads(): void {
        try {
            localStorage.setItem(ChatThreadManager.STORAGE_KEY, JSON.stringify(this.threads));
            this.notifyListeners();
        } catch (error) {
            console.error('Failed to save chat threads:', error);
        }
    }

    // Get all chat history
    getThreads(): ChatThread[] {
        return [...this.threads].sort((a, b) => b.updatedAt.getTime() - a.updatedAt.getTime());
    }

    // Get specific chat history
    getThread(id: string): ChatThread | undefined {
        const thread = this.threads.find(thread => thread.id === id);
        if (!thread) return undefined;

        // Return deep copy object to ensure React can detect state changes
        return {
            ...thread,
            messages: thread.messages.map(msg => ({
                ...msg,
                timestamp: new Date(msg.timestamp),
            })),
            createdAt: new Date(thread.createdAt),
            updatedAt: new Date(thread.updatedAt),
        };
    }

    // Create new chat history
    createThread(title?: string, model?: string): ChatThread {
        const now = new Date();
        const thread: ChatThread = {
            id: this.generateId(),
            title: title || 'New Chat',
            messages: [],
            createdAt: now,
            updatedAt: now,
            model,
        };

        this.threads.unshift(thread);
        this.saveThreads();
        return thread;
    }

    // Update chat history title
    updateThreadTitle(id: string, title: string): ChatThread | undefined {
        const thread = this.threads.find(t => t.id === id);
        if (thread) {
            thread.title = title;
            thread.updatedAt = new Date();
            this.saveThreads();
            return thread;
        }
        return undefined;
    }

    // Add message to chat history
    addMessage(threadId: string, message: Omit<ChatMessage, 'id' | 'timestamp'>): ChatMessage | undefined {
        const thread = this.threads.find(t => t.id === threadId);
        if (thread) {
            const fullMessage: ChatMessage = {
                ...message,
                id: this.generateId(),
                timestamp: new Date(),
            };
            thread.messages.push(fullMessage);
            thread.updatedAt = new Date();

            // If it's the first user message and title is default, auto-generate title
            if (thread.title === 'New Chat' && message.role === 'user' && thread.messages.length === 1) {
                thread.title = message.content.length > 30 ? message.content.substring(0, 30) + '...' : message.content;
            }

            this.saveThreads();
            return fullMessage;
        }
        return undefined;
    }

    // Update message content (for streaming responses)
    updateMessage(threadId: string, messageId: string, content: string): ChatMessage | undefined {
        const thread = this.threads.find(t => t.id === threadId);
        if (!thread) return undefined;
        const msg = thread?.messages.find(m => m.id === messageId);
        if (!msg) return undefined;
        msg.content = content;
        thread.updatedAt = new Date();
        this.saveThreads();

        // Return deep copy object to ensure React can detect state changes
        return {
            ...msg,
            timestamp: new Date(msg.timestamp),
        };
    }

    // Update entire chat history
    updateThread(id: string, updates: Partial<ChatThread>): ChatThread | undefined {
        const thread = this.threads.find(t => t.id === id);
        if (thread) {
            Object.assign(thread, updates);
            thread.updatedAt = new Date();
            this.saveThreads();
            return thread;
        }
        return undefined;
    }

    // Delete chat history
    deleteThread(id: string): boolean {
        const index = this.threads.findIndex(t => t.id === id);
        if (index !== -1) {
            this.threads.splice(index, 1);
            this.saveThreads();
            return true;
        }
        return false;
    }

    // Clear all chat history
    clearAllThreads(): void {
        this.threads = [];
        this.saveThreads();
    }

    // Generate unique ID
    private generateId(): string {
        return Date.now().toString(36) + Math.random().toString(36).substr(2);
    }

    // Add listener
    addListener(callback: (threads: ChatThread[]) => void): () => void {
        this.listeners.push(callback);
        return () => {
            const index = this.listeners.indexOf(callback);
            if (index !== -1) {
                this.listeners.splice(index, 1);
            }
        };
    }

    // Notify all listeners
    private notifyListeners(): void {
        this.listeners.forEach(callback => {
            try {
                callback(this.getThreads());
            } catch (error) {
                console.error('Chat thread listener error:', error);
            }
        });
    }
}

export const chatThreadManager = new ChatThreadManager();
