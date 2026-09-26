import { ModelWithProvider, ProviderModel, ProviderConfig, ChatCompletionRequest, APIServerInfo, ModelWithCapabilities, ProviderAccountInfo } from '@/types';
import type { ACPCommandsResponse } from '@/types/acp';
import { fetchWithTimeout } from './fetchWithTimeout';
import { HANDOFF_APPROVAL_PATH, type HandoffApprovalRequest, type HandoffApprovalResponse } from '@/lib/handoffApprovals';
import { HANDOFF_QUESTION_PATH, type HandoffQuestionRequest, type HandoffQuestionResponse } from '@/lib/handoffQuestions';

export class APIClient {
    private baseURL: string | null = null;
    getHandoffUserQuestions(): Promise<HandoffQuestionRequest[]> {
        return this.request(HANDOFF_QUESTION_PATH);
    }
    respondToHandoffUserQuestion(requestId: string, response: HandoffQuestionResponse): Promise<{ ok: boolean }> {
        return this.request(HANDOFF_QUESTION_PATH, { method: 'POST', body: JSON.stringify({ requestId, response }) });
    }

    getHandoffToolApprovals(): Promise<HandoffApprovalRequest[]> {
        return this.request(HANDOFF_APPROVAL_PATH);
    }

    respondToHandoffToolApproval(requestId: string, response: HandoffApprovalResponse): Promise<{ ok: boolean }> {
        return this.request(HANDOFF_APPROVAL_PATH, { method: 'POST', body: JSON.stringify({ requestId, response }) });
    }

    async initialize(): Promise<void> {
        if (typeof window !== 'undefined' && window.apiServer) {
            const info: APIServerInfo = await window.apiServer.getInfo();
            this.baseURL = info.baseURL;
        }
    }

    private async request<T>(endpoint: string, options: RequestInit = {}, timeoutMs?: number): Promise<T> {
        if (!this.baseURL) {
            await this.initialize();
        }

        if (!this.baseURL) {
            throw new Error('API server not available');
        }

        const url = `${this.baseURL}${endpoint}`;
        const response = await fetchWithTimeout(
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

        if (!response.ok) {
            const errorData = await response.json().catch(() => ({ error: 'Network error' }));
            const errorMessage = errorData.error || `HTTP ${response.status}`;
            const error = new Error(errorMessage) as Error & { details?: string };
            if (errorData.details) {
                error.details = errorData.details;
            }
            throw error;
        }

        // Handle empty response body (like HTTP 204 No Content)
        const contentType = response.headers.get('content-type');
        if (response.status === 204 || !contentType?.includes('application/json')) {
            return null as T;
        }

        return response.json();
    }

    // Provider management
    async getProviders(): Promise<ProviderConfig[]> {
        return this.request<ProviderConfig[]>('/api/providers');
    }

    async createProvider(provider: Omit<ProviderConfig, 'id' | 'createdAt' | 'updatedAt'> & { id?: string }): Promise<ProviderConfig> {
        return this.request<ProviderConfig>('/api/providers', {
            method: 'POST',
            body: JSON.stringify(provider),
        });
    }

    async updateProvider(id: string, updates: Partial<ProviderConfig>): Promise<ProviderConfig> {
        return this.request<ProviderConfig>(`/api/providers/${id}`, {
            method: 'PUT',
            body: JSON.stringify(updates),
        });
    }

    async deleteProvider(id: string): Promise<void> {
        await this.request(`/api/providers/${id}`, {
            method: 'DELETE',
        });
    }

    async testProvider(id: string, modelId?: string): Promise<ProviderTestResult> {
        return this.request<ProviderTestResult>(`/api/providers/${id}/test`, {
            method: 'POST',
            body: JSON.stringify({ modelId }),
        });
    }

    // Plugin provider authentication
    async authenticatePluginProvider(id: string): Promise<{ success: boolean; error?: string; cancelled?: boolean }> {
        // Signing in waits on the user in a browser (plugins time out after 5 minutes).
        return this.request<{ success: boolean; error?: string; cancelled?: boolean }>(
            `/api/providers/${encodeURIComponent(id)}/authenticate`,
            { method: 'POST' },
            6 * 60_000
        );
    }

    // Sign-in links and OAuth callbacks a plugin could not open itself (alma-server)
    async getPluginSignInPrompts(): Promise<{ prompts: PluginSignInPrompt[] }> {
        return this.request<{ prompts: PluginSignInPrompt[] }>('/api/plugin-sign-in/prompts');
    }

    async completePluginSignIn(promptId: string, callbackUrl: string): Promise<{ ok: boolean; error?: string }> {
        return this.request<{ ok: boolean; error?: string }>(`/api/plugin-sign-in/prompts/${encodeURIComponent(promptId)}/complete`, {
            method: 'POST',
            body: JSON.stringify({ callbackUrl }),
        });
    }

    async cancelPluginSignIn(promptId: string): Promise<{ ok: boolean }> {
        return this.request<{ ok: boolean }>(`/api/plugin-sign-in/prompts/${encodeURIComponent(promptId)}/cancel`, {
            method: 'POST',
        });
    }

    async logoutPluginProvider(id: string): Promise<{ success: boolean }> {
        return this.request<{ success: boolean }>(`/api/providers/${encodeURIComponent(id)}/logout`, {
            method: 'POST',
        });
    }

    // Multi-account provider management
    async getProviderAccounts(id: string): Promise<{ accounts: ProviderAccountInfo[] }> {
        return this.request<{ accounts: ProviderAccountInfo[] }>(`/api/providers/${encodeURIComponent(id)}/accounts`);
    }

    async removeProviderAccount(providerId: string, accountId: string): Promise<{ success: boolean }> {
        return this.request<{ success: boolean }>(`/api/providers/${encodeURIComponent(providerId)}/accounts/${encodeURIComponent(accountId)}`, {
            method: 'DELETE',
        });
    }

    async refreshProviderQuotas(providerId: string): Promise<{ success: boolean }> {
        return this.request<{ success: boolean }>(`/api/providers/${encodeURIComponent(providerId)}/refresh-quotas`, {
            method: 'POST',
        });
    }

    // Models
    async getModels(): Promise<{ data: Array<ModelWithProvider> }> {
        return this.request<{ data: Array<ModelWithProvider> }>('/api/models');
    }

    // Get stored available models from database
    async getProviderModels(providerId: string): Promise<{ data: string[]; models?: ModelWithCapabilities[] }> {
        return this.request<{ data: string[]; models?: ModelWithCapabilities[] }>(`/api/providers/${providerId}/models`);
    }

    // Fetch models from provider API and store in database
    async fetchProviderModels(providerId: string): Promise<{ data: string[]; models?: ModelWithCapabilities[]; warning?: string }> {
        return this.request<{ data: string[]; models?: ModelWithCapabilities[]; warning?: string }>(`/api/providers/${providerId}/models/fetch`, {
            method: 'POST',
        });
    }

    async updateProviderModels(providerId: string, models: string[], availableModels?: ProviderModel[]): Promise<ProviderConfig> {
        return this.request<ProviderConfig>(`/api/providers/${providerId}/models`, {
            method: 'PUT',
            body: JSON.stringify({ models, availableModels }),
        });
    }

    // ACP commands
    async getACPCommands(threadId: string, providerId: string): Promise<ACPCommandsResponse> {
        return this.request<ACPCommandsResponse>(`/api/threads/${threadId}/providers/${providerId}/acp-commands`);
    }

    // Chat completions
    async *chatCompletion(request: ChatCompletionRequest): AsyncGenerator<string, void, unknown> {
        if (!this.baseURL) {
            await this.initialize();
        }

        if (!this.baseURL) {
            throw new Error('API server not available');
        }

        const url = `${this.baseURL}/api/chat/completions`;
        const response = await fetchWithTimeout(
            url,
            {
                method: 'POST',
                headers: {
                    'Content-Type': 'application/json',
                },
                body: JSON.stringify({ ...request, stream: true }),
            },
            5 * 60_000
        );

        if (!response.ok) {
            const error = await response.json().catch(() => ({ error: 'Network error' }));
            throw new Error(error.error || `HTTP ${response.status}`);
        }

        const reader = response.body?.getReader();
        if (!reader) {
            throw new Error('No response body');
        }

        const decoder = new TextDecoder();
        let buffer = '';

        try {
            while (true) {
                const { done, value } = await reader.read();
                if (done) break;

                buffer += decoder.decode(value, { stream: true });
                const lines = buffer.split('\n');
                buffer = lines.pop() || '';

                for (const line of lines) {
                    const trimmed = line.trim();
                    if (!trimmed) continue;
                    if (trimmed === 'data: [DONE]') return;

                    if (trimmed.startsWith('data: ')) {
                        try {
                            const data = JSON.parse(trimmed.slice(6));
                            if (data.error) {
                                throw new Error(data.error.message || 'Streaming error');
                            }
                            if (data.choices?.[0]?.delta?.content) {
                                yield data.choices[0].delta.content;
                            }
                        } catch (parseError) {
                            console.warn('Failed to parse SSE data:', trimmed);
                        }
                    }
                }
            }
        } finally {
            reader.releaseLock();
        }
    }

    // Non-streaming chat completion
    async chatCompletionSync(request: ChatCompletionRequest): Promise<{ choices: Array<{ message: { role: string; content: string } }> }> {
        return this.request<{ choices: Array<{ message: { role: string; content: string } }> }>('/api/chat/completions', {
            method: 'POST',
            body: JSON.stringify({ ...request, stream: false }),
        });
    }

    // Health check
    async health(): Promise<{ status: string; timestamp: string }> {
        return this.request<{ status: string; timestamp: string }>('/api/health');
    }

    // Tool model
    async getToolModel(): Promise<{ model: string | null; isAutoDetected: boolean }> {
        return this.request<{ model: string | null; isAutoDetected: boolean }>('/api/tool-model');
    }

    async getMemoryToolModel(): Promise<{ model: string | null; isAutoDetected: boolean }> {
        return this.request<{ model: string | null; isAutoDetected: boolean }>('/api/tool-model/memory');
    }

    async testToolModel(model?: string, signal?: AbortSignal): Promise<ToolModelTestResult> {
        return this.request<ToolModelTestResult>('/api/tool-model/test', {
            method: 'POST',
            body: JSON.stringify({ model }),
            signal,
        });
    }

    // Settings
    async updateSettings(settings: Record<string, unknown>): Promise<Record<string, unknown> & { needsEmbeddingRebuild?: boolean }> {
        return this.request<Record<string, unknown> & { needsEmbeddingRebuild?: boolean }>('/api/settings', {
            method: 'PUT',
            body: JSON.stringify(settings),
        });
    }

    // Memory embedding management
    async getStoredEmbeddingModel(): Promise<{ model: string | null }> {
        return this.request<{ model: string | null }>('/api/memories/embedding-model');
    }

    async getRebuildProgress(): Promise<RebuildProgress> {
        return this.request<RebuildProgress>('/api/memories/rebuild-progress');
    }

    async rebuildMemoryEmbeddings(): Promise<{ success: boolean; error?: string }> {
        return this.request<{ success: boolean; error?: string }>('/api/memories/rebuild', {
            method: 'POST',
        });
    }

    async cancelRebuild(): Promise<{ success: boolean }> {
        return this.request<{ success: boolean }>('/api/memories/cancel-rebuild', {
            method: 'POST',
        });
    }

    // Memory Sleep System
    async getMemorySleepStatus(): Promise<MemorySleepStatusResponse> {
        return this.request<MemorySleepStatusResponse>('/api/memories/sleep/status');
    }

    async getMemorySleepRuns(limit = 20): Promise<{ runs: MemorySleepRun[] }> {
        return this.request<{ runs: MemorySleepRun[] }>(`/api/memories/sleep/runs?limit=${limit}`);
    }

    async runMemorySleepCycle(): Promise<{ success: boolean; run: MemorySleepRun; error?: string }> {
        return this.request('/api/memories/sleep/run', { method: 'POST' });
    }

    async previewMemorySleepCycle(): Promise<{ success: boolean; report?: MemorySleepDryRunReport; error?: string }> {
        return this.request('/api/memories/sleep/preview', { method: 'POST' });
    }

    async cancelMemorySleepCycle(): Promise<{ success: boolean }> {
        return this.request('/api/memories/sleep/cancel', { method: 'POST' });
    }

    async listMemoryArchive(opts?: { limit?: number; offset?: number; runId?: string }): Promise<{ items: MemoryArchiveEntry[]; total: number }> {
        const params = new URLSearchParams();
        if (opts?.limit != null) params.set('limit', String(opts.limit));
        if (opts?.offset != null) params.set('offset', String(opts.offset));
        if (opts?.runId) params.set('runId', opts.runId);
        const qs = params.toString();
        return this.request(`/api/memories/archive${qs ? `?${qs}` : ''}`);
    }

    async restoreMemoryArchive(
        id: string
    ): Promise<{ success: boolean; memory?: unknown; mergedTarget?: { id: string; content: string } | null; error?: string }> {
        return this.request(`/api/memories/archive/${encodeURIComponent(id)}/restore`, { method: 'POST' });
    }

    // WebSocket URL helper
    getWebSocketURL(path: string): string | null {
        if (!this.baseURL) return null;
        return this.baseURL.replace(/^http/, 'ws') + path;
    }

    // Returns the resolved HTTP base URL (e.g. http://127.0.0.1:23001)
    // once the client has been initialized. Use this when you need to
    // build a fetch URL for an endpoint that the typed methods don't
    // wrap (e.g. blob downloads). Returns null pre-init.
    getBaseURL(): string | null {
        return this.baseURL;
    }

    async ensureInitialized(): Promise<void> {
        if (!this.baseURL) {
            await this.initialize();
        }
    }

    // Uploads a single image attachment as raw bytes; the server stores it under
    // gallery_cache/ (content-hashed) and returns a static HTTP URL we can drop
    // straight into FileUIPart.url. Keeps the renderer from ever holding a
    // multi-MB base64 string for the picked image.
    async uploadAttachmentImage(blob: Blob): Promise<{ url: string; filename: string; mediaType: string; width?: number; height?: number }> {
        await this.ensureInitialized();
        if (!this.baseURL) {
            throw new Error('API server not available');
        }
        const response = await fetchWithTimeout(`${this.baseURL}/api/attachments/image`, {
            method: 'POST',
            headers: { 'Content-Type': blob.type || 'application/octet-stream' },
            body: blob,
        });
        if (!response.ok) {
            const errorData = await response.json().catch(() => ({ error: `HTTP ${response.status}` }));
            throw new Error(errorData.error || `HTTP ${response.status}`);
        }
        return response.json();
    }

    /**
     * Persist a binary document through the local API and return its native
     * path. This is the no-base64 fallback when Electron webUtils cannot
     * recover a selected file's path (observed with PPTX on Windows).
     */
    async uploadAttachmentFile(file: File): Promise<{ filePath: string; filename: string; size: number }> {
        await this.ensureInitialized();
        if (!this.baseURL) {
            throw new Error('API server not available');
        }
        const response = await fetchWithTimeout(`${this.baseURL}/api/attachments/file`, {
            method: 'POST',
            headers: {
                'Content-Type': file.type || 'application/octet-stream',
                'X-Alma-Filename': encodeURIComponent(file.name),
            },
            body: file,
        });
        if (!response.ok) {
            const errorData = await response.json().catch(() => ({ error: `HTTP ${response.status}` }));
            throw new Error(errorData.error || `HTTP ${response.status}`);
        }
        return response.json();
    }

    async getImageModels(): Promise<{
        models: Array<{ value: string; label: string; provider: string }>;
        best: string | null;
        hasGoogle?: boolean;
        error?: string;
    }> {
        await this.ensureInitialized();
        if (!this.baseURL) {
            throw new Error('API server not available');
        }
        const response = await fetchWithTimeout(`${this.baseURL}/api/image/models`);
        if (!response.ok) {
            throw new Error(`HTTP ${response.status}`);
        }
        return response.json();
    }
}

export interface PluginSignInPrompt {
    id: string;
    pluginId: string;
    kind: 'link' | 'callback';
    url: string;
    callbackUrl?: string;
    createdAt: number;
}

export interface RebuildProgress {
    status: 'idle' | 'rebuilding' | 'completed' | 'error';
    total: number;
    current: number;
    error?: string;
}

export interface ToolModelTestResult {
    success: boolean;
    selectedTools?: string[];
    testMessage?: string;
    expectedTool?: string;
    reasoning?: string;
    error?: string;
    metrics: {
        totalTimeMs: number;
        promptTokens?: number;
        completionTokens?: number;
        totalTokens?: number;
    };
    /** Model pricing - costs per million tokens in USD */
    pricing?: {
        input?: number;
        output?: number;
    };
    model?: string;
}

export interface ProviderTestResult {
    success: boolean;
    error?: string;
    latencyMs?: number;
    modelId?: string;
}

// ── Local Embedding Models ────────────────────────────────────────────

export interface LocalModelInfo {
    id: string;
    name: string;
    huggingfaceId: string;
    dimensions: number;
    sizeLabel: string;
    description: string;
    downloaded: boolean;
}

export interface LocalEmbeddingProgress {
    status: 'idle' | 'downloading' | 'loading' | 'ready' | 'error';
    modelId: string | null;
    progress: number;
    file?: string;
    error?: string;
    loadedBytes?: number;
    totalBytes?: number;
    /** Download speed in bytes per second */
    speed?: number;
}

// ── Memory Sleep System ───────────────────────────────────────────────

export interface MemorySleepRun {
    id: string;
    startedAt: string;
    endedAt: string | null;
    status: 'running' | 'completed' | 'failed' | 'cancelled';
    trigger: 'manual' | 'idle' | 'count' | 'scheduled';
    examined: number;
    archivedExact: number;
    archivedExpired: number;
    archivedOrphan: number;
    archivedSimilarity: number;
    archivedLlm: number;
    inputTokens: number;
    outputTokens: number;
    error: string | null;
}

export interface MemorySleepSettings {
    enabled: boolean;
    dailyTime: string;
    temporaryTtlDays: number;
    archiveRetentionDays: number;
    similarityMergeThreshold: number;
    llmMergeLow: number;
    llmEnabled: boolean;
    llmBatchSize: number;
    dedupAcrossUserIds: boolean;
}

export interface MemorySleepStatusResponse {
    sleeping: boolean;
    currentRunId: string | null;
    lastRun: MemorySleepRun | null;
    /** Local-time YYYY-MM-DD of the next expected cycle. */
    nextRunDate: string;
    settings: MemorySleepSettings;
    archiveCount: number;
}

export interface MemorySleepDryRunReport {
    archiveProposed: Array<{
        id: string;
        content: string;
        reason: 'exact_dup' | 'expired' | 'orphan' | 'similarity_merge' | 'llm_merge';
        mergedInto?: string;
    }>;
    synthesisProposed: Array<{
        content: string;
        durability: 'permanent' | 'temporary';
        sourceIds: string[];
    }>;
    examined: number;
    inputTokens: number;
    outputTokens: number;
    skipped?: string;
}

export interface MemoryArchiveEntry {
    id: string;
    originalId: string;
    content: string;
    metadata: {
        source?: string;
        tags?: string[];
        importance?: number;
        durability?: 'permanent' | 'temporary';
        accessCount?: number;
        [k: string]: unknown;
    };
    threadId: string | null;
    messageId: string | null;
    userId: string | null;
    originalCreatedAt: string;
    originalUpdatedAt: string;
    archivedAt: string;
    archivedReason: 'exact_dup' | 'expired' | 'orphan' | 'similarity_merge' | 'llm_merge' | 'manual';
    archivedBy: string;
    mergedInto: string | null;
}

// Standalone helper for non-class API calls
async function resolveBaseURL(): Promise<string> {
    if (typeof window !== 'undefined' && window.apiServer) {
        const info: APIServerInfo = await window.apiServer.getInfo();
        if (!info.baseURL) throw new Error('API server not available');
        return info.baseURL;
    }
    throw new Error('API server not available');
}

export async function getLocalEmbeddingModels(): Promise<LocalModelInfo[]> {
    const base = await resolveBaseURL();
    const resp = await fetchWithTimeout(`${base}/api/local-embeddings/models`);
    if (!resp.ok) throw new Error('Failed to fetch local embedding models');
    const data = await resp.json();
    return data.models;
}

export async function downloadLocalEmbeddingModel(modelId: string): Promise<void> {
    const base = await resolveBaseURL();
    const resp = await fetchWithTimeout(
        `${base}/api/local-embeddings/download`,
        {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ modelId }),
        },
        10 * 60_000
    );
    if (!resp.ok) throw new Error('Failed to start download');
}

export async function deleteLocalEmbeddingModel(modelId: string): Promise<void> {
    const base = await resolveBaseURL();
    const resp = await fetchWithTimeout(`${base}/api/local-embeddings/models/${encodeURIComponent(modelId)}`, {
        method: 'DELETE',
    });
    if (!resp.ok) throw new Error('Failed to delete model');
}

export const apiClient = new APIClient();
