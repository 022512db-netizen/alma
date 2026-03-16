import type { APIServerInfo } from '@/types';

// ---------------------------------------------------------------------------
// Types
// ---------------------------------------------------------------------------

export interface RtkSummary {
    totalCommands: number;
    totalInputTokens: number;
    totalOutputTokens: number;
    totalSavedTokens: number;
    avgSavingsPct: number;
    totalTimeMs: number;
    avgTimeMs: number;
}

export interface RtkDayStats {
    date: string;
    commands: number;
    inputTokens: number;
    outputTokens: number;
    savedTokens: number;
    savingsPct: number;
    totalTimeMs: number;
}

export interface RtkCommandStats {
    command: string;
    count: number;
    savedTokens: number;
    avgSavingsPct: number;
    avgTimeMs: number;
}

export interface RtkRecentCommand {
    timestamp: string;
    originalCmd: string;
    rtkCmd: string;
    inputTokens: number;
    outputTokens: number;
    savedTokens: number;
    savingsPct: number;
    execTimeMs: number;
}

export interface RtkStatsResponse {
    available: boolean;
    summary: RtkSummary;
    daily: RtkDayStats[];
    byCommand: RtkCommandStats[];
    recent: RtkRecentCommand[];
}

// ---------------------------------------------------------------------------
// Client
// ---------------------------------------------------------------------------

class RtkApiClient {
    private baseURL: string | null = null;

    private async ensureBaseURL(): Promise<string> {
        if (this.baseURL) return this.baseURL;
        if (typeof window !== 'undefined' && window.apiServer) {
            const info: APIServerInfo = await window.apiServer.getInfo();
            if (!info.baseURL) throw new Error('API server not available');
            this.baseURL = info.baseURL;
            return this.baseURL;
        }
        throw new Error('API server not available');
    }

    async getStats(): Promise<RtkStatsResponse> {
        const base = await this.ensureBaseURL();
        const resp = await fetch(`${base}/api/rtk/stats`);
        if (!resp.ok) throw new Error(`HTTP ${resp.status}`);
        return resp.json();
    }
}

export const rtkApiClient = new RtkApiClient();
