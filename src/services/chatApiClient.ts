import { FileUIPart, TextUIPart, UIMessage } from 'ai';
import { ChatMessageMetadata } from 'electron/database-schema';

export interface BroadcastMessage {
    type:
        | 'thread_created'
        | 'thread_updated'
        | 'thread_deleted'
        | 'thread_generating'
        | 'thread_focus'
        | 'message_added'
        | 'message_updated'
        | 'message_streaming'
        | 'generation_error';
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    data: ChatThread | ChatMessage | { id: string } | { threadId: string; error: string } | any;
    timestamp: string;
}

export interface ChatMessage {
    id: string;
    threadId: string;
    message: UIMessage;
    timestamp: string;
    metadata: ChatMessageMetadata;
    createdAt: string;
    updatedAt: string;
}

export interface ChatThread {
    id: string;
    title: string;
    model?: string;
    isGenerating: boolean;
    createdAt: string;
    updatedAt: string;
}

export interface ChatThreadWithMessages extends ChatThread {
    messages: ChatMessage[];
}

export interface APIServerInfo {
    port: number | null;
    baseURL: string | null;
}

class ChatAPIClient {
    private baseURL: string | null = null;
    private threadSyncWs: WebSocket | null = null;
    private threadListeners = new Set<(message: BroadcastMessage) => void>();

    async initialize(): Promise<void> {
        if (typeof window !== 'undefined' && window.apiServer) {
            const info: APIServerInfo = await window.apiServer.getInfo();
            this.baseURL = info.baseURL;

            if (this.baseURL) {
                this.connectThreadSync();
            }
        }
    }

    private async request<T>(endpoint: string, options: RequestInit = {}): Promise<T> {
        if (!this.baseURL) {
            await this.initialize();
        }

        if (!this.baseURL) {
            throw new Error('API server not available');
        }

        const url = `${this.baseURL}${endpoint}`;
        const response = await fetch(url, {
            headers: {
                'Content-Type': 'application/json',
                ...options.headers,
            },
            ...options,
        });

        if (!response.ok) {
            const error = await response.json().catch(() => ({ error: 'Network error' }));
            throw new Error(error.error || `HTTP ${response.status}`);
        }

        return response.json();
    }

    // Thread sync WebSocket
    private connectThreadSync() {
        if (!this.baseURL) return;

        const wsURL = this.baseURL.replace('http://', 'ws://').replace('https://', 'wss://');
        this.threadSyncWs = new WebSocket(`${wsURL}/ws/threads`);

        this.threadSyncWs.onopen = () => {
            console.log('Thread sync WebSocket connected');
        };

        this.threadSyncWs.onmessage = event => {
            try {
                const message = JSON.parse(event.data);
                this.handleThreadSyncMessage(message);
            } catch (error) {
                console.error('Thread sync message error:', error);
            }
        };

        this.threadSyncWs.onclose = () => {
            console.log('Thread sync WebSocket disconnected');
            // Reconnect after 3 seconds
            setTimeout(() => this.connectThreadSync(), 3000);
        };

        this.threadSyncWs.onerror = error => {
            console.error('Thread sync WebSocket error:', error);
        };
    }

    private handleThreadSyncMessage(message: BroadcastMessage) {
        // Notify thread listeners about changes
        this.threadListeners.forEach(listener => {
            try {
                listener(message);
            } catch (error) {
                console.error('Thread listener error:', error);
            }
        });
    }

    // Thread CRUD operations
    async getAllThreads(): Promise<ChatThread[]> {
        return this.request<ChatThread[]>('/api/threads');
    }

    async getThread(id: string): Promise<ChatThreadWithMessages> {
        return this.request<ChatThreadWithMessages>(`/api/threads/${id}`);
    }

    async createThread(title: string, model?: string): Promise<ChatThread> {
        return this.request<ChatThread>('/api/threads', {
            method: 'POST',
            body: JSON.stringify({ title, model }),
        });
    }

    async updateThread(id: string, updates: Partial<Omit<ChatThread, 'id' | 'created_at'>>): Promise<ChatThread> {
        return this.request<ChatThread>(`/api/threads/${id}`, {
            method: 'PUT',
            body: JSON.stringify(updates),
        });
    }

    async deleteThread(id: string): Promise<void> {
        await this.request(`/api/threads/${id}`, {
            method: 'DELETE',
        });
    }

    // Message CRUD operations
    async getMessages(threadId: string): Promise<ChatMessage[]> {
        return this.request<ChatMessage[]>(`/api/threads/${threadId}/messages`);
    }

    async addMessage(threadId: string, role: 'user' | 'assistant' | 'system', parts: Array<TextUIPart | FileUIPart>): Promise<ChatMessage> {
        return this.request<ChatMessage>(`/api/threads/${threadId}/messages`, {
            method: 'POST',
            body: JSON.stringify({ role, parts }),
        });
    }

    async deleteMessage(messageId: string): Promise<void> {
        await this.request(`/api/messages/${messageId}`, {
            method: 'DELETE',
        });
    }

    // Chat generation via WebSocket
    async generateResponse(threadId: string, model: string, messages: Array<UIMessage>) {
        const ws = this.threadSyncWs;
        if (ws && ws.readyState === WebSocket.OPEN) {
            ws.send(
                JSON.stringify({
                    type: 'generate_response',
                    data: { threadId, model, messages },
                })
            );
        } else {
            throw new Error('WebSocket connection not available');
        }
    }

    // Stop generation via WebSocket
    async stopGeneration(threadId: string) {
        const ws = this.threadSyncWs;
        if (ws && ws.readyState === WebSocket.OPEN) {
            ws.send(
                JSON.stringify({
                    type: 'stop_generation',
                    data: { threadId },
                })
            );
        } else {
            throw new Error('WebSocket connection not available');
        }
    }

    // Event listeners
    addThreadListener(callback: (message: BroadcastMessage) => void): () => void {
        this.threadListeners.add(callback);
        return () => {
            this.threadListeners.delete(callback);
        };
    }

    // Cleanup
    disconnect() {
        // Close thread sync WebSocket
        if (this.threadSyncWs) {
            this.threadSyncWs.close();
            this.threadSyncWs = null;
        }

        // Clear listeners
        this.threadListeners.clear();
    }
}

export const chatApiClient = new ChatAPIClient();
