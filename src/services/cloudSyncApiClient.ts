import type { APIServerInfo } from '@/types';
import { fetchWithTimeout } from './fetchWithTimeout';

export interface CloudSyncState {
    enabled: boolean;
    syncDir: string;
    lastSnapshotAt: string | null;
}

let baseURL: string | null = null;

async function getBaseURL(): Promise<string> {
    if (baseURL) return baseURL;
    if (typeof window !== 'undefined' && window.apiServer) {
        const info: APIServerInfo = await window.apiServer.getInfo();
        if (!info.baseURL) throw new Error('API server base URL not available');
        baseURL = info.baseURL;
        return baseURL;
    }
    throw new Error('API server not available');
}

async function request<T>(endpoint: string, options: RequestInit = {}): Promise<T> {
    const base = await getBaseURL();
    const url = `${base}${endpoint}`;
    const response = await fetchWithTimeout(
        url,
        {
            headers: {
                'Content-Type': 'application/json',
                ...options.headers,
            },
            ...options,
        },
        120_000
    );

    if (!response.ok) {
        const error = await response.json().catch(() => ({ error: 'Network error' }));
        throw new Error(error.error || `HTTP ${response.status}`);
    }

    return response.json();
}

export async function getCloudSyncState(): Promise<CloudSyncState> {
    return request<CloudSyncState>('/api/cloud-sync/state');
}

export async function enableCloudSync(syncDir?: string): Promise<CloudSyncState> {
    return request<CloudSyncState>('/api/cloud-sync/enable', {
        method: 'POST',
        body: JSON.stringify(syncDir ? { syncDir } : {}),
    });
}

export async function disableCloudSync(): Promise<CloudSyncState> {
    return request<CloudSyncState>('/api/cloud-sync/disable', {
        method: 'POST',
    });
}

export async function pushCloudSyncSnapshot(): Promise<{ success: boolean }> {
    return request<{ success: boolean }>('/api/cloud-sync/push-snapshot', {
        method: 'POST',
    });
}
