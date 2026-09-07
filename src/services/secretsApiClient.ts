import type { APIServerInfo } from '@/types';
import { fetchWithTimeout } from './fetchWithTimeout';

export interface SecretMeta {
    name: string;
    note: string | null;
    env: boolean;
    createdAt: string;
    updatedAt: string;
    encrypted: boolean;
}

/**
 * Secrets are write-only: the API returns metadata, never values. Consumption
 * happens in the main process (env injection into agent shells; output is
 * redacted). The CLI (`alma secret …`) uses the same routes.
 */
class SecretsAPIClient {
    private baseURL: string | null = null;

    private async initialize(): Promise<void> {
        if (typeof window !== 'undefined' && window.apiServer) {
            const info: APIServerInfo = await window.apiServer.getInfo();
            this.baseURL = info.baseURL;
        }
    }

    private async request<T>(endpoint: string, init?: RequestInit): Promise<T> {
        if (!this.baseURL) await this.initialize();
        if (!this.baseURL) throw new Error('API server not available');
        const response = await fetchWithTimeout(`${this.baseURL}${endpoint}`, {
            ...init,
            headers: { 'Content-Type': 'application/json', ...(init?.headers || {}) },
        });
        if (!response.ok) {
            const error = await response.json().catch(() => ({ error: 'Network error' }));
            throw new Error((error as { error?: string }).error || `HTTP ${response.status}`);
        }
        return response.json();
    }

    async list(): Promise<SecretMeta[]> {
        const r = await this.request<{ secrets: SecretMeta[] }>('/api/secrets');
        return r.secrets;
    }

    async set(name: string, value: string, opts: { note?: string | null; env?: boolean } = {}): Promise<SecretMeta> {
        const r = await this.request<{ secret: SecretMeta }>('/api/secrets', { method: 'POST', body: JSON.stringify({ name, value, ...opts }) });
        return r.secret;
    }

    async updateMeta(name: string, patch: { note?: string | null; env?: boolean }): Promise<SecretMeta> {
        const r = await this.request<{ secret: SecretMeta }>('/api/secrets', { method: 'POST', body: JSON.stringify({ name, ...patch }) });
        return r.secret;
    }

    async remove(name: string): Promise<void> {
        await this.request(`/api/secrets/${encodeURIComponent(name)}`, { method: 'DELETE' });
    }
}

export const secretsApiClient = new SecretsAPIClient();
