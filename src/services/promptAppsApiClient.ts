import type {
    PromptApp,
    PromptAppExecution,
    CreatePromptAppInput,
    UpdatePromptAppInput,
    ExecutePromptAppInput,
    ExecutePromptAppResult,
} from '@/types/prompt-app';
import type { APIServerInfo } from '@/types';
import { fetchWithTimeout } from './fetchWithTimeout';

class PromptAppsAPIClient {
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

    // Prompt Apps CRUD
    async getPromptApps(): Promise<PromptApp[]> {
        return this.request<PromptApp[]>('/api/prompt-apps');
    }

    async getPromptApp(id: string): Promise<PromptApp> {
        return this.request<PromptApp>(`/api/prompt-apps/${id}`);
    }

    async createPromptApp(data: CreatePromptAppInput): Promise<PromptApp> {
        return this.request<PromptApp>('/api/prompt-apps', {
            method: 'POST',
            body: JSON.stringify(data),
        });
    }

    async updatePromptApp(id: string, data: UpdatePromptAppInput): Promise<PromptApp> {
        return this.request<PromptApp>(`/api/prompt-apps/${id}`, {
            method: 'PUT',
            body: JSON.stringify(data),
        });
    }

    async deletePromptApp(id: string): Promise<void> {
        await this.request(`/api/prompt-apps/${id}`, {
            method: 'DELETE',
        });
    }

    async reorderPromptApps(orderedIds: string[]): Promise<void> {
        await this.request('/api/prompt-apps/reorder', {
            method: 'PUT',
            body: JSON.stringify({ orderedIds }),
        });
    }

    // Prompt App Executions
    async getPromptAppExecutions(promptAppId: string, limit?: number): Promise<PromptAppExecution[]> {
        const params = limit ? `?limit=${limit}` : '';
        return this.request<PromptAppExecution[]>(`/api/prompt-apps/${promptAppId}/executions${params}`);
    }

    async executePromptApp(id: string, data: ExecutePromptAppInput): Promise<ExecutePromptAppResult> {
        return this.request<ExecutePromptAppResult>(`/api/prompt-apps/${id}/execute`, {
            method: 'POST',
            body: JSON.stringify(data),
        });
    }

    async getPromptAppExecution(id: string): Promise<PromptAppExecution> {
        return this.request<PromptAppExecution>(`/api/prompt-app-executions/${id}`);
    }

    async deletePromptAppExecution(id: string): Promise<void> {
        await this.request(`/api/prompt-app-executions/${id}`, {
            method: 'DELETE',
        });
    }
}

export const promptAppsApiClient = new PromptAppsAPIClient();
