import type { Prompt, CreatePromptInput, UpdatePromptInput } from '@/types/prompt';
import type { APIServerInfo } from '@/types';
import { fetchWithTimeout } from './fetchWithTimeout';

class PromptsAPIClient {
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
        const response = await fetchWithTimeout(url, {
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

        const contentType = response.headers.get('content-type');
        if (response.status === 204 || !contentType?.includes('application/json')) {
            return null as T;
        }

        return response.json();
    }

    // Prompts CRUD
    async getPrompts(): Promise<Prompt[]> {
        return this.request<Prompt[]>('/api/prompts');
    }

    async getPrompt(id: string): Promise<Prompt> {
        return this.request<Prompt>(`/api/prompts/${id}`);
    }

    async createPrompt(data: CreatePromptInput): Promise<Prompt> {
        return this.request<Prompt>('/api/prompts', {
            method: 'POST',
            body: JSON.stringify(data),
        });
    }

    async updatePrompt(id: string, data: UpdatePromptInput): Promise<Prompt> {
        return this.request<Prompt>(`/api/prompts/${id}`, {
            method: 'PUT',
            body: JSON.stringify(data),
        });
    }

    async deletePrompt(id: string): Promise<void> {
        await this.request(`/api/prompts/${id}`, {
            method: 'DELETE',
        });
    }

    async reorderPrompts(orderedIds: string[]): Promise<void> {
        await this.request('/api/prompts/reorder', {
            method: 'PUT',
            body: JSON.stringify({ orderedIds }),
        });
    }
}

export const promptsApiClient = new PromptsAPIClient();
