export interface ModelWithProvider {
    providerId: string;
    providerName: string;
    id: string;
    name: string;
}

export interface ProviderModel {
    id: string;
    name: string;
}

export interface ProviderConfig {
    id: string;
    name: string;
    type: 'openai' | 'anthropic' | 'google' | 'openrouter' | 'custom';
    apiKey: string;
    baseURL?: string;
    models: ProviderModel[];
    enabled: boolean;
    createdAt: string;
    updatedAt: string;
}

export interface ChatMessage {
    role: 'system' | 'user' | 'assistant';
    content: string;
}

export interface ChatCompletionRequest {
    messages: ChatMessage[];
    model: string;
    stream?: boolean;
    temperature?: number;
    max_tokens?: number;
}

export interface APIServerInfo {
    port: number | null;
    baseURL: string | null;
}

class APIClient {
    private baseURL: string | null = null;

    async initialize(): Promise<void> {
        if (typeof window !== 'undefined' && window.apiServer) {
            const info: APIServerInfo = await window.apiServer.getInfo();
            this.baseURL = info.baseURL;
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

    async createProvider(provider: Omit<ProviderConfig, 'id' | 'createdAt' | 'updatedAt'>): Promise<ProviderConfig> {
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

    // Models
    async getModels(): Promise<{ data: Array<ModelWithProvider> }> {
        return this.request<{ data: Array<ModelWithProvider> }>('/api/models');
    }

    async getProviderModels(providerId: string): Promise<{ data: string[] }> {
        return this.request<{ data: string[] }>(`/api/providers/${providerId}/models`);
    }

    async updateProviderModels(providerId: string, models: ProviderModel[]): Promise<ProviderConfig> {
        return this.request<ProviderConfig>(`/api/providers/${providerId}/models`, {
            method: 'PUT',
            body: JSON.stringify({ models }),
        });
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
        const response = await fetch(url, {
            method: 'POST',
            headers: {
                'Content-Type': 'application/json',
            },
            body: JSON.stringify({ ...request, stream: true }),
        });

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
}

export const apiClient = new APIClient();

// Global types for window extensions
