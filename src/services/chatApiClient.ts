import {
    BroadcastMessage,
    ChatMessage,
    ChatThread,
    ChatThreadWithMessages,
    ThreadSearchResult,
    ThreadFileChange,
    AgentCrewTimeline,
    APIServerInfo,
    UIMessage,
} from '@/types';
import type { ReasoningEffort } from '@/components/ReasoningEffortAction';
import type { ToolGroupSummaryText } from '@/lib/toolGroupSummary';

// --- Agent operation tracing (first-class execution snapshots) ---
export interface AgentOpTrace {
    id: string;
    messageId: string;
    threadId: string;
    surface: string;
    model: string | null;
    providerId: string | null;
    status: 'running' | 'completed' | 'aborted' | 'error';
    turnEndReason: string;
    turnEndReasonNormalized: string | null;
    turnEndReasonSource: 'pending' | 'step' | 'finish' | 'abort' | 'error' | 'unrecorded';
    stepCount: number;
    inputTokens: number;
    outputTokens: number;
    cachedInputTokens: number;
    cacheWriteInputTokens: number;
    reasoningTokens: number;
    totalTokens: number;
    contextTokens: number;
    durationMs: number;
    errorName: string | null;
    errorMessage: string | null;
    providerResponseId: string | null;
    startedAt: string;
    endedAt: string | null;
}
export interface AgentOpTraceStep {
    id: string;
    opId: string;
    seq: number;
    stepNumber: number;
    stepType: string;
    rawFinishReason: string | null;
    finishReason: string | null;
    inputTokens: number;
    outputTokens: number;
    cachedInputTokens: number;
    cacheWriteInputTokens: number;
    reasoningTokens: number;
    totalTokens: number;
    toolCallCount: number;
    toolNames: string[] | null;
    textPreview: string | null;
    warnings: string[] | null;
    providerResponseId: string | null;
    durationMs: number;
}
export interface AgentOpTraceResult {
    op: AgentOpTrace;
    steps: AgentOpTraceStep[];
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
            // Try to quickly peek at message type to determine priority
            // High priority messages need immediate handling for UI state updates
            const rawData = event.data;

            const isHighPriority =
                typeof rawData === 'string' &&
                (rawData.includes('"type":"generation_stopped"') ||
                    rawData.includes('"type":"generation_error"') ||
                    rawData.includes('"type":"thread_generating"') ||
                    rawData.includes('"type":"todo_update"') ||
                    rawData.includes('"type":"message_added"') ||
                    rawData.includes('"type":"message_deleted"') ||
                    rawData.includes('"type":"message_rollback"') ||
                    rawData.includes('"type":"message_delta"'));

            const processMessage = () => {
                try {
                    const message = JSON.parse(rawData);
                    this.handleThreadSyncMessage(message);
                } catch (error) {
                    console.error('Thread sync message error:', error);
                }
            };

            if (isHighPriority) {
                // Process high-priority messages immediately for responsive UI
                processMessage();
            } else {
                // Use requestIdleCallback for low-priority messages to avoid UI blocking
                // For large messages (like Write tool with big content), JSON.parse can be slow
                const scheduleCallback = window.requestIdleCallback || ((cb: () => void) => setTimeout(cb, 0));
                scheduleCallback(processMessage);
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
    async getAllThreads(showExternal?: boolean): Promise<ChatThread[]> {
        const query = showExternal ? '?showExternal=true' : '';
        return this.request<ChatThread[]>(`/api/threads${query}`);
    }

    async getThread(id: string): Promise<ChatThreadWithMessages> {
        return this.request<ChatThreadWithMessages>(`/api/threads/${id}`);
    }

    async createThread(title: string, model?: string, enableArtifacts?: boolean): Promise<ChatThread> {
        return this.request<ChatThread>('/api/threads', {
            method: 'POST',
            body: JSON.stringify({ title, model, enableArtifacts }),
        });
    }

    async updateThread(id: string, updates: Partial<Omit<ChatThread, 'id' | 'created_at'>> & { skipUpdatedAt?: boolean }): Promise<ChatThread> {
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

    async batchDeleteThreads(params: { threadIds?: string[]; titlePattern?: string }): Promise<{ deletedCount: number; deleted: string[]; skipped: string[] }> {
        return this.request(`/api/threads/batch-delete`, {
            method: 'POST',
            body: JSON.stringify(params),
        });
    }

    async clearInactiveTelegramSessions(dryRun?: boolean): Promise<{ count?: number; deletedCount?: number; threadIds?: string[]; deleted?: string[] }> {
        return this.request(`/api/channels/telegram/clear-inactive${dryRun ? '?dryRun=1' : ''}`, {
            method: 'POST',
        });
    }

    async branchThread(sourceThreadId: string, targetMessageId: string, title?: string): Promise<ChatThreadWithMessages> {
        return this.request<ChatThreadWithMessages>(`/api/threads/${sourceThreadId}/branch`, {
            method: 'POST',
            body: JSON.stringify({ targetMessageId, title }),
        });
    }

    async activateThread(threadId: string): Promise<void> {
        await this.request(`/api/threads/${threadId}/activate`, {
            method: 'POST',
        });
    }

    async compactThread(threadId: string): Promise<{
        success: boolean;
        compactedCount?: number;
        savedTokens?: number;
        error?: string;
    }> {
        return this.request(`/api/threads/${threadId}/compact`, {
            method: 'POST',
        });
    }

    async searchThreads(query: string, options?: { limit?: number; signal?: AbortSignal }): Promise<ThreadSearchResult[]> {
        const trimmed = query.trim();
        if (!trimmed) {
            return [];
        }

        const params = new URLSearchParams({ q: trimmed });
        if (options?.limit && Number.isFinite(options.limit)) {
            params.set('limit', String(options.limit));
        }

        return this.request<ThreadSearchResult[]>(`/api/search/threads?${params.toString()}`, {
            signal: options?.signal,
        });
    }

    // Message CRUD operations
    async getMessages(threadId: string): Promise<ChatMessage[]> {
        return this.request<ChatMessage[]>(`/api/threads/${threadId}/messages`);
    }

    // Agent operation trace (Execution Snapshot) for a single assistant message.
    // Returns null when no trace exists (e.g. message predates the tracing infra).
    async getMessageTrace(messageId: string): Promise<AgentOpTraceResult | null> {
        try {
            return await this.request<AgentOpTraceResult>(`/api/messages/${encodeURIComponent(messageId)}/trace`);
        } catch {
            return null;
        }
    }

    async getSubagentMessages(threadId: string): Promise<ChatMessage[]> {
        return this.request<ChatMessage[]>(`/api/threads/${threadId}/subagent-messages`);
    }

    // Get-or-generate a localized title for a group of tool calls. Returns the
    // cached summaries immediately when present, otherwise triggers generation
    // (result arrives via the 'tool_group_summary' thread-sync broadcast).
    async ensureToolGroupSummary(
        messageId: string,
        toolCallIds: string[],
        segmentKey: string
    ): Promise<{ segmentKey: string; summaries: ToolGroupSummaryText | null }> {
        return this.request(`/api/tool-group-summary`, {
            method: 'POST',
            body: JSON.stringify({ messageId, toolCallIds, segmentKey }),
        });
    }

    async getThreadAgentCrew(threadId: string): Promise<AgentCrewTimeline> {
        return this.request<AgentCrewTimeline>(`/api/threads/${threadId}/agent-crew`);
    }

    async getMissionHarnessTimeline(
        threadId: string,
        missionId: string
    ): Promise<{
        missionId: string;
        harnessMode: string | null;
        currentPhase: string | null;
        currentSprintId: string | null;
        maxIterations: number | null;
        specArtifactPath: string | null;
        status: string;
        sprints: import('@/lib/agentCrew').MissionSprintRecord[];
        contracts: import('@/lib/agentCrew').SprintContractRecord[];
        evaluations: import('@/lib/agentCrew').SprintEvaluationRecord[];
    }> {
        return this.request(`/api/threads/${threadId}/missions/${missionId}/harness`);
    }

    async resumeAgentTask(taskId: string): Promise<{
        task: {
            id: string;
            description: string;
            type: string;
            model?: string;
            status: string;
            result?: unknown;
            createdAt: string;
            updatedAt: string;
            resumeFrom?: string;
        };
    }> {
        return this.request(`/api/agents/tasks/${taskId}/resume`, {
            method: 'POST',
        });
    }

    async getAgentTaskDetail(taskId: string): Promise<{
        task: {
            id: string;
            description: string;
            prompt?: string;
            type?: string;
            model?: string;
            status: string;
            result?: { success?: boolean; result?: string; error?: string } | null;
            createdAt: string;
            updatedAt: string;
        };
        messages: Array<{ role: string; content: string; createdAt?: string }>;
    }> {
        return this.request(`/api/agents/tasks/${taskId}`);
    }

    async getThreadFileWrites(threadId: string): Promise<{ fileWrites: ThreadFileChange[] }> {
        return this.request<{ fileWrites: ThreadFileChange[] }>(`/api/threads/${threadId}/file-writes`);
    }

    async getThreadDiffStats(threadId: string): Promise<{ additions: number; deletions: number; filesChanged: number }> {
        return this.request<{ additions: number; deletions: number; filesChanged: number }>(`/api/threads/${threadId}/diff-stats`);
    }

    async deleteMessage(messageId: string): Promise<void> {
        await this.request(`/api/messages/${messageId}`, {
            method: 'DELETE',
        });
    }

    // Chat generation via WebSocket
    // Two modes:
    // 1. Send new message: pass userMessage, backend saves it and generates response
    // 2. Retry mode: pass retryOfMessageId without userMessage, backend reads from DB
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
            userMessageMetadata?: Record<string, unknown>;
            fromQuickChat?: boolean;
            hummingbirdContext?: {
                frontApp: unknown;
                traversal: unknown;
            };
        }
    ) {
        const ws = this.threadSyncWs;
        if (ws && ws.readyState === WebSocket.OPEN) {
            ws.send(
                JSON.stringify({
                    type: 'generate_response',
                    data: {
                        threadId,
                        model,
                        userMessage,
                        retryOfMessageId: options?.retryOfMessageId,
                        replaceMessageId: options?.replaceMessageId,
                        tools: options?.tools,
                        reasoningEffort: options?.reasoningEffort,
                        enabledMCPServerIds: options?.enabledMCPServerIds,
                        userMessageMetadata: options?.userMessageMetadata,
                        fromQuickChat: options?.fromQuickChat,
                        hummingbirdContext: options?.hummingbirdContext,
                    },
                })
            );
        } else {
            throw new Error('WebSocket connection not available');
        }
    }

    // Steering: send a user message into a thread whose generation is streaming.
    // The server folds it into the running turn at the next step boundary; when the
    // turn already ended it falls back to a normal generate_response server-side.
    async steerGeneration(
        threadId: string,
        model: string,
        userMessage: { role: UIMessage['role']; parts: UIMessage['parts'] },
        options?: {
            tools?: string[];
            reasoningEffort?: ReasoningEffort;
            enabledMCPServerIds?: string[];
            userMessageMetadata?: Record<string, unknown>;
        }
    ) {
        const ws = this.threadSyncWs;
        if (ws && ws.readyState === WebSocket.OPEN) {
            ws.send(
                JSON.stringify({
                    type: 'steer_generation',
                    data: {
                        threadId,
                        model,
                        userMessage,
                        tools: options?.tools,
                        reasoningEffort: options?.reasoningEffort,
                        enabledMCPServerIds: options?.enabledMCPServerIds,
                        userMessageMetadata: options?.userMessageMetadata,
                    },
                })
            );
        } else {
            throw new Error('WebSocket connection not available');
        }
    }

    async switchMessageVersion(messageId: string, direction: 'prev' | 'next'): Promise<{ activePath: string[] }> {
        return this.request<{ activePath: string[] }>(`/api/messages/${messageId}/switch-version`, {
            method: 'POST',
            body: JSON.stringify({ direction }),
        });
    }

    /**
     * Rollback to a message's snapshot.
     * @param messageId - The message ID to rollback to
     * @param mode - 'files-only' to only restore files, 'files-and-messages' to also delete subsequent messages
     */
    async rollbackMessage(
        messageId: string,
        mode: 'files-only' | 'files-and-messages'
    ): Promise<{ success: boolean; restoredFiles?: string[]; deletedMessages?: number; error?: string }> {
        return this.request<{ success: boolean; restoredFiles?: string[]; deletedMessages?: number; error?: string }>(`/api/messages/${messageId}/rollback`, {
            method: 'POST',
            body: JSON.stringify({ mode }),
        });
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

    // Context usage
    async getThreadContextUsage(
        threadId: string,
        model: string
    ): Promise<{ threadId: string; usagePercent: number; totalTokens: number; contextWindow: number }> {
        return this.request(`/api/threads/${threadId}/context-usage?model=${encodeURIComponent(model)}`);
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
