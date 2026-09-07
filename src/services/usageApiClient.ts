import type { APIServerInfo } from '@/types';
import { fetchWithTimeout } from './fetchWithTimeout';

export interface UsageSummary {
    totalInputTokens: number;
    totalOutputTokens: number;
    totalCachedTokens: number; // Cache read tokens
    totalCacheWriteTokens: number; // Cache write tokens
    totalReasoningTokens: number;
    totalTokens: number;
    totalCost: number;
    messageCount: number;
}

export interface UsageByProvider {
    providerId: string;
    providerName: string;
    providerType: string;
    inputTokens: number;
    outputTokens: number;
    cachedTokens: number; // Cache read tokens
    cacheWriteTokens: number; // Cache write tokens
    reasoningTokens: number;
    totalTokens: number;
    cost: number;
    messageCount: number;
}

export interface UsageByModel {
    modelId: string;
    providerId: string;
    providerName: string;
    inputTokens: number;
    outputTokens: number;
    cachedTokens: number; // Cache read tokens
    cacheWriteTokens: number; // Cache write tokens
    reasoningTokens: number;
    totalTokens: number;
    cost: number;
    messageCount: number;
}

export interface UsageByDate {
    date: string;
    inputTokens: number;
    outputTokens: number;
    cachedTokens: number; // Cache read tokens
    cacheWriteTokens: number; // Cache write tokens
    reasoningTokens: number;
    totalTokens: number;
    cost: number;
    messageCount: number;
}

export interface ActivityData {
    date: string;
    count: number;
    level: number;
}

export interface UsageStatsResponse {
    summary: UsageSummary;
    byProvider: UsageByProvider[];
    byModel: UsageByModel[];
    byDate: UsageByDate[];
    activityData: ActivityData[];
}

export interface UsageStatsParams {
    period?: 'day' | 'week' | 'month' | 'year' | 'all';
    startDate?: string;
    endDate?: string;
    providerId?: string;
    modelId?: string;
}

export interface UsageMigrationStatus {
    status: 'pending' | 'running' | 'completed' | 'failed';
    progress: number;
    total: number;
    percentage: number;
    startedAt?: string;
    completedAt?: string;
    error?: string;
}

class UsageAPIClient {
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

        return response.json();
    }

    async getUsageStats(params?: UsageStatsParams): Promise<UsageStatsResponse> {
        const searchParams = new URLSearchParams();

        if (params?.period) {
            searchParams.set('period', params.period);
        }
        if (params?.startDate) {
            searchParams.set('startDate', params.startDate);
        }
        if (params?.endDate) {
            searchParams.set('endDate', params.endDate);
        }
        if (params?.providerId) {
            searchParams.set('providerId', params.providerId);
        }
        if (params?.modelId) {
            searchParams.set('modelId', params.modelId);
        }

        const queryString = searchParams.toString();
        const endpoint = `/api/usage/stats${queryString ? `?${queryString}` : ''}`;

        return this.request<UsageStatsResponse>(endpoint);
    }

    async getMigrationStatus(): Promise<UsageMigrationStatus> {
        return this.request<UsageMigrationStatus>('/api/usage/migration-status');
    }

    async startMigration(): Promise<{ success: boolean; message: string }> {
        return this.request<{ success: boolean; message: string }>('/api/usage/start-migration', {
            method: 'POST',
        });
    }
}

export const usageApiClient = new UsageAPIClient();
