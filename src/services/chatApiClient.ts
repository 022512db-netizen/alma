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
import { fetchWithTimeout } from './fetchWithTimeout';

/** Manual compaction is a long-running LLM call; see compactThread(). */
const COMPACT_REQUEST_TIMEOUT_MS = 10 * 60_000;
import type { ReasoningEffort } from '@/components/ReasoningEffortAction';
import type { ToolGroupSummaryText } from '@/lib/toolGroupSummary';
import type { LiveSubagentSnapshot } from '@/lib/subagentAccumulator';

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

export class ChatAPIClient {
    private baseURL: string | null = null;
    private threadSyncWs: WebSocket | null = null;
    private threadListeners = new Set<(message: BroadcastMessage) => void>();
    private initializePromise: Promise<void> | null = null;
    private reconnectTimeout: ReturnType<typeof setTimeout> | null = null;
    private intentionallyDisconnected = false;
    private lowPriorityMessages: string[] = [];
    private lowPriorityDrainScheduled = false;

    private static readonly MAX_LOW_PRIORITY_MESSAGES = 32;

    // Last full body of each opened thread with its ETag, so re-entering a
    // thread asks the server "changed since?" instead of downloading it again.
    // A long thread is megabytes, and through the E2E tunnel of a client-only
    // window there is no HTTP cache to do this for us. Map order is LRU order.
    private threadBodies = new Map<string, { etag: string; text: string }>();
    private threadBodiesSize = 0;
    private static readonly THREAD_BODY_CACHE_CHARS = 32 * 1024 * 1024;

    async initialize(): Promise<void> {
        this.intentionallyDisconnected = false;
        if (this.baseURL) {
            this.connectThreadSync();
            return;
        }
        if (this.initializePromise) return this.initializePromise;

        this.initializePromise = (async () => {
            if (typeof window === 'undefined' || !window.apiServer) return;
            const info: APIServerInfo = await window.apiServer.getInfo();
            this.baseURL = info.baseURL;
            if (this.baseURL) this.connectThreadSync();
        })().finally(() => {
            this.initializePromise = null;
        });

        return this.initializePromise;
    }

    private async send(endpoint: string, options: RequestInit = {}, timeoutMs?: number): Promise<Response> {
        if (!this.baseURL) {
            await this.initialize();
        }

        if (!this.baseURL) {
            throw new Error('API server not available');
        }

        const url = `${this.baseURL}${endpoint}`;
        return fetchWithTimeout(
            url,
            {
                headers: {
                    'Content-Type': 'application/json',
                    ...options.headers,
                },
                ...options,
            },
            timeoutMs
        );
    }

    private static async throwForStatus(response: Response): Promise<never> {
        const error = await response.json().catch(() => ({ error: 'Network error' }));
        throw new Error(error.error || `HTTP ${response.status}`);
    }

    private async request<T>(endpoint: string, options: RequestInit = {}, timeoutMs?: number): Promise<T> {
        const response = await this.send(endpoint, options, timeoutMs);
        if (!response.ok) return ChatAPIClient.throwForStatus(response);
        return response.json();
    }

    private forgetThreadBody(id: string): void {
        const entry = this.threadBodies.get(id);
        if (!entry) return;
        this.threadBodies.delete(id);
        this.threadBodiesSize -= entry.text.length;
    }

    private rememberThreadBody(id: string, etag: string, text: string): void {
        this.forgetThreadBody(id);
        if (text.length > ChatAPIClient.THREAD_BODY_CACHE_CHARS) return;
        this.threadBodies.set(id, { etag, text });
        this.threadBodiesSize += text.length;
        for (const [oldest] of this.threadBodies) {
            if (this.threadBodiesSize <= ChatAPIClient.THREAD_BODY_CACHE_CHARS) break;
            this.forgetThreadBody(oldest);
        }
    }

    // Thread sync WebSocket
    private connectThreadSync() {
        if (!this.baseURL || this.intentionallyDisconnected) return;
        if (this.threadSyncWs && (this.threadSyncWs.readyState === WebSocket.CONNECTING || this.threadSyncWs.readyState === WebSocket.OPEN)) return;

        const wsURL = this.baseURL.replace('http://', 'ws://').replace('https://', 'wss://');
        const socket = new WebSocket(`${wsURL}/ws/threads`);
        this.threadSyncWs = socket;

        socket.onopen = () => {
            if (this.threadSyncWs !== socket) return;
            if (this.reconnectTimeout) {
                clearTimeout(this.reconnectTimeout);
                this.reconnectTimeout = null;
            }
            console.log('Thread sync WebSocket connected');
            this.handleThreadSyncMessage({ type: 'sync_connected', data: {}, timestamp: new Date().toISOString() });
        };

        socket.onmessage = event => {
            if (this.threadSyncWs !== socket) return;
            // Try to quickly peek at message type to determine priority
            // High priority messages need immediate handling for UI state updates
            const rawData = event.data;

            const isHighPriority =
                typeof rawData === 'string' &&
                (rawData.includes('"type":"cron_state_changed"') ||
                    rawData.includes('"type":"generation_stopped"') ||
                    rawData.includes('"type":"generation_error"') ||
                    rawData.includes('"type":"thread_generating"') ||
                    // Same queue as thread_generating, or a connect-time snapshot
                    // drained late clears a spinner a newer event just set.
                    rawData.includes('"type":"generating_snapshot"') ||
                    rawData.includes('"type":"todo_update"') ||
                    rawData.includes('"type":"message_added"') ||
                    rawData.includes('"type":"message_deleted"') ||
                    rawData.includes('"type":"message_rollback"') ||
                    rawData.includes('"type":"message_delta"'));

            if (isHighPriority) {
                // Process high-priority messages immediately for responsive UI
                this.processThreadSyncRawMessage(rawData);
            } else {
                this.enqueueLowPriorityMessage(rawData);
            }
        };

        socket.onclose = () => {
            if (this.threadSyncWs !== socket) return;
            this.threadSyncWs = null;
            console.log('Thread sync WebSocket disconnected');
            this.scheduleReconnect();
        };

        socket.onerror = error => {
            if (this.threadSyncWs !== socket) return;
            console.error('Thread sync WebSocket error:', error);
        };
    }

    private scheduleReconnect(): void {
        if (this.intentionallyDisconnected || this.reconnectTimeout) return;
        this.reconnectTimeout = setTimeout(() => {
            this.reconnectTimeout = null;
            this.connectThreadSync();
        }, 3000);
    }

    private enqueueLowPriorityMessage(rawData: string): void {
        // Never retain an unbounded number of closures and multi-MB payloads
        // while Chromium is too busy to grant an idle callback. If saturated,
        // synchronously drain the oldest item to preserve message ordering.
        if (this.lowPriorityMessages.length >= ChatAPIClient.MAX_LOW_PRIORITY_MESSAGES) {
            const oldest = this.lowPriorityMessages.shift();
            if (oldest !== undefined) this.processThreadSyncRawMessage(oldest);
        }
        this.lowPriorityMessages.push(rawData);
        this.scheduleLowPriorityDrain();
    }

    private scheduleLowPriorityDrain(): void {
        if (this.lowPriorityDrainScheduled || this.lowPriorityMessages.length === 0) return;
        this.lowPriorityDrainScheduled = true;
        const drain = (deadline: { didTimeout: boolean; timeRemaining: () => number }) => {
            this.lowPriorityDrainScheduled = false;
            let processed = 0;
            while (this.lowPriorityMessages.length > 0 && processed < 8 && (deadline.didTimeout || deadline.timeRemaining() > 2)) {
                const rawData = this.lowPriorityMessages.shift();
                if (rawData !== undefined) this.processThreadSyncRawMessage(rawData);
                processed += 1;
            }
            this.scheduleLowPriorityDrain();
        };
        if (window.requestIdleCallback) {
            window.requestIdleCallback(drain, { timeout: 500 });
        } else {
            setTimeout(() => drain({ didTimeout: true, timeRemaining: () => 0 }), 0);
        }
    }

    private processThreadSyncRawMessage(rawData: string): void {
        try {
            this.handleThreadSyncMessage(JSON.parse(rawData) as BroadcastMessage);
        } catch (error) {
            console.error('Thread sync message error:', error);
        }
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
    /**
     * The thread list. Its metadata leaves out per-message bookkeeping
     * (activePath, savedTails) — read those from getThread.
     */
    async getAllThreads(showExternal?: boolean): Promise<ChatThread[]> {
        const query = showExternal ? '?fields=list&showExternal=true' : '?fields=list';
        return this.request<ChatThread[]>(`/api/threads${query}`);
    }

    /** Goals and loops: the two things that keep a thread working unattended. */
    // (types declared below the class)
    async getThreadGoal(id: string): Promise<{ goal: ThreadGoal | null; active: boolean }> {
        return this.request(`/api/threads/${id}/goal`);
    }

    async setThreadGoal(id: string, condition: string, model?: string): Promise<{ goal: ThreadGoal; started: boolean }> {
        return this.request(`/api/threads/${id}/goal`, { method: 'PUT', body: JSON.stringify({ condition, model }) });
    }

    /** Pause keeps the goal and its history; only clearThreadGoal discards it. */
    async setThreadGoalPaused(id: string, paused: boolean): Promise<{ goal: ThreadGoal }> {
        return this.request(`/api/threads/${id}/goal`, { method: 'PUT', body: JSON.stringify({ condition: 'x', paused }) });
    }

    async editThreadGoal(id: string, condition: string): Promise<{ goal: ThreadGoal }> {
        return this.request(`/api/threads/${id}/goal`, { method: 'PUT', body: JSON.stringify({ condition, edit: true }) });
    }

    async clearThreadGoal(id: string): Promise<{ cleared: string | null }> {
        return this.request(`/api/threads/${id}/goal`, { method: 'DELETE' });
    }

    async getThreadLoop(id: string): Promise<{ loop: ThreadLoop | null; active: boolean }> {
        return this.request(`/api/threads/${id}/loop`);
    }

    async setThreadLoop(id: string, prompt: string, model?: string): Promise<{ loop: ThreadLoop; interval: string }> {
        return this.request(`/api/threads/${id}/loop`, { method: 'PUT', body: JSON.stringify({ prompt, model }) });
    }

    async stopThreadLoop(id: string): Promise<{ stopped: string | null }> {
        return this.request(`/api/threads/${id}/loop`, { method: 'DELETE' });
    }

    // Every call is a real server round trip — the ETag only spares the body.
    // Express's ETag is a hash of the body, so a 304 proves the server would
    // have sent exactly the cached bytes now; the result is as fresh as a full
    // GET and safe to stamp as a server snapshot. Each call parses its own
    // object, since callers stamp and patch what they get.
    async getThread(id: string): Promise<ChatThreadWithMessages> {
        const cached = this.threadBodies.get(id);
        // A fetch that carries If-None-Match also adds `Cache-Control: no-cache`
        // unless one is given, and Express answers no-cache with the full body.
        const response = await this.send(`/api/threads/${id}`, cached ? { headers: { 'If-None-Match': cached.etag, 'Cache-Control': 'max-age=0' } } : {});
        if (response.status === 304 && cached) {
            this.threadBodies.delete(id);
            this.threadBodies.set(id, cached);
            return JSON.parse(cached.text);
        }
        if (!response.ok) {
            this.forgetThreadBody(id);
            return ChatAPIClient.throwForStatus(response);
        }
        const text = await response.text();
        const thread = JSON.parse(text) as ChatThreadWithMessages;
        const etag = response.headers.get('etag');
        if (etag) this.rememberThreadBody(id, etag, text);
        else this.forgetThreadBody(id);
        return thread;
    }

    async createThread(title: string, model?: string, enableArtifacts?: boolean, workspaceId?: string, reasoningEffort?: string): Promise<ChatThread> {
        return this.request<ChatThread>('/api/threads', {
            method: 'POST',
            body: JSON.stringify({ title, model, enableArtifacts, reasoningEffort, ...(workspaceId ? { workspaceId } : {}) }),
        });
    }

    async updateThread(id: string, updates: Partial<Omit<ChatThread, 'id' | 'created_at'>> & { skipUpdatedAt?: boolean }): Promise<ChatThread> {
        return this.request<ChatThread>(`/api/threads/${id}`, {
            method: 'PUT',
            body: JSON.stringify(updates),
        });
    }

    async setThreadSidebarPin(id: string, slot: number | null): Promise<{ thread: ChatThread; replacedThreadId: string | null }> {
        return this.request<{ thread: ChatThread; replacedThreadId: string | null }>(`/api/threads/${id}/sidebar-pin`, {
            method: 'PUT',
            body: JSON.stringify({ slot }),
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

    /**
     * @param model the composer's current `providerId:modelId` — the window the
     * compaction budgets against (same one the context gauge measures with).
     */
    async compactThread(
        threadId: string,
        model?: string
    ): Promise<{
        success: boolean;
        compactedCount?: number;
        savedTokens?: number;
        /** `nothing_to_compact`: the history is already as short as it gets. */
        code?: string;
        error?: string;
    }> {
        // Summarizing a full context window with the conversation model routinely
        // takes minutes; the default 30s header timeout aborted the request while
        // the server carried on, so the gauge showed "timed out" next to a
        // finished compaction.
        return this.request(`/api/threads/${threadId}/compact`, { method: 'POST', body: JSON.stringify(model ? { model } : {}) }, COMPACT_REQUEST_TIMEOUT_MS);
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

    // In-flight subagent transcripts straight from the server's streaming
    // accumulators (message + lastSeq), so a renderer that joins mid-stream can
    // apply subsequent deltas to the right base. The DB row is throttled and
    // carries no seq, so it cannot serve that purpose.
    async getLiveSubagentSnapshots(threadId: string): Promise<LiveSubagentSnapshot[]> {
        return this.request<LiveSubagentSnapshot[]>(`/api/threads/${threadId}/subagents/live`);
    }

    // Legacy cache-only lookup. Current renderers use deterministic local
    // summaries; this endpoint never triggers a model request.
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

    /**
     * Every tool the model could be handed right now (built-ins, plugins, MCP
     * as `server__tool`), without a thread's project boundary applied — the
     * catalog a project's allow-list is picked from.
     */
    async getToolCatalog(): Promise<{ tools: Array<{ name: string; description: string }> }> {
        return this.request<{ tools: Array<{ name: string; description: string }> }>('/api/tools/list');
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

    /** Add or remove one emoji reaction; every client gets the row back as message_updated. */
    async setMessageReaction(messageId: string, emoji: string, op: 'add' | 'remove'): Promise<ChatMessage> {
        return this.request<ChatMessage>(`/api/messages/${messageId}/reactions`, {
            method: 'POST',
            body: JSON.stringify({ emoji, op }),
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
            /** Priority service tier for this turn; omitted = the thread's choice */
            fastMode?: boolean;
            enabledMCPServerIds?: string[];
            replaceMessageId?: string;
            /** Regenerate from the conversation end; the server supersedes a live turn */
            regenerate?: boolean;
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
                        regenerate: options?.regenerate,
                        tools: options?.tools,
                        reasoningEffort: options?.reasoningEffort,
                        fastMode: options?.fastMode,
                        enabledMCPServerIds: options?.enabledMCPServerIds,
                        userMessageMetadata: { ...options?.userMessageMetadata, sentAtTimeZone: Intl.DateTimeFormat().resolvedOptions().timeZone },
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
            /** Priority service tier for this turn; omitted = the thread's choice */
            fastMode?: boolean;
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
                        fastMode: options?.fastMode,
                        enabledMCPServerIds: options?.enabledMCPServerIds,
                        userMessageMetadata: { ...options?.userMessageMetadata, sentAtTimeZone: Intl.DateTimeFormat().resolvedOptions().timeZone },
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
        this.intentionallyDisconnected = true;
        if (this.reconnectTimeout) {
            clearTimeout(this.reconnectTimeout);
            this.reconnectTimeout = null;
        }
        this.lowPriorityMessages = [];

        // Close thread sync WebSocket
        const socket = this.threadSyncWs;
        this.threadSyncWs = null;
        if (socket) {
            socket.close();
        }

        // Clear listeners
        this.threadListeners.clear();
    }
}

export type ThreadGoal = {
    condition: string;
    pausedAt?: number;
    setAt: number;
    turnsEvaluated: number;
    lastReason?: string;
    achievedAt?: number;
    tokensSpent?: number;
};

export type ThreadLoop = {
    prompt: string;
    intervalMs: number;
    startedAt: number;
    lastFiredAt?: number;
    iterations: number;
    stoppedAt?: number;
    stoppedReason?: string;
};

export const chatApiClient = new ChatAPIClient();
