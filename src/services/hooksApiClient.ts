import type { APIServerInfo } from '@/types';
import { fetchWithTimeout } from './fetchWithTimeout';

// Types matching the backend
export interface HookCommandConfig {
    type: 'command';
    command: string;
    timeout?: number;
    enabled?: boolean;
}

export interface HookRuleConfig {
    matcher?: string;
    hooks: HookCommandConfig[];
}

export interface HooksConfig {
    hooks: Record<string, HookRuleConfig[]>;
}

export interface HooksConfigResponse {
    config: HooksConfig;
    configPath: string;
}

class HooksAPIClient {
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

    async getHooksConfig(): Promise<HooksConfigResponse> {
        return this.request<HooksConfigResponse>('/api/hooks');
    }

    async updateHooksConfig(config: HooksConfig): Promise<{ config: HooksConfig }> {
        return this.request<{ config: HooksConfig }>('/api/hooks', {
            method: 'PUT',
            body: JSON.stringify({ config }),
        });
    }

    async getHooksConfigPath(): Promise<string> {
        const resp = await this.request<{ path: string }>('/api/hooks/path');
        return resp.path;
    }

    async reloadHooks(): Promise<{ config: HooksConfig }> {
        return this.request<{ config: HooksConfig }>('/api/hooks/reload', {
            method: 'POST',
        });
    }
}

export const hooksApiClient = new HooksAPIClient();
