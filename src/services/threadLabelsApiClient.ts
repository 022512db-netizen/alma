import type { ThreadLabel, CreateThreadLabelInput, UpdateThreadLabelInput } from '@/types/threadLabel';
import type { APIServerInfo } from '@/types';
import { fetchWithTimeout } from './fetchWithTimeout';

class ThreadLabelsAPIClient {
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

    // Thread Labels CRUD
    async getThreadLabels(): Promise<ThreadLabel[]> {
        return this.request<ThreadLabel[]>('/api/thread-labels');
    }

    async getThreadLabel(id: string): Promise<ThreadLabel> {
        return this.request<ThreadLabel>(`/api/thread-labels/${id}`);
    }

    async createThreadLabel(data: CreateThreadLabelInput): Promise<ThreadLabel> {
        return this.request<ThreadLabel>('/api/thread-labels', {
            method: 'POST',
            body: JSON.stringify(data),
        });
    }

    async updateThreadLabel(id: string, data: UpdateThreadLabelInput): Promise<ThreadLabel> {
        return this.request<ThreadLabel>(`/api/thread-labels/${id}`, {
            method: 'PUT',
            body: JSON.stringify(data),
        });
    }

    async deleteThreadLabel(id: string): Promise<void> {
        await this.request(`/api/thread-labels/${id}`, {
            method: 'DELETE',
        });
    }

    async reorderThreadLabels(orderedIds: string[]): Promise<void> {
        await this.request('/api/thread-labels/reorder', {
            method: 'PUT',
            body: JSON.stringify({ orderedIds }),
        });
    }
}

export const threadLabelsApiClient = new ThreadLabelsAPIClient();
