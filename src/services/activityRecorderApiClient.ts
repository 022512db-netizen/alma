/**
 * Activity Recorder API client for renderer/UI consumption.
 * All endpoints map 1:1 to routes defined in electron/server.ts.
 */

import { fetchWithTimeout } from './fetchWithTimeout';

export interface ActivityRecorderConfig {
    enabled: boolean;
    outputDir: string;
    snapshotDebounceMs: number;
    heartbeatIntervalMs: number;
    idleThresholdMs: number;
    typingPauseMs: number;
    visualCheckIntervalMs: number;
    histogramChangeThreshold: number;
    pixelDiffThreshold: number;
    pixelTolerance: number;
    enableOcr: boolean;
    ocrLanguages: string[];
    enableInputMonitor: boolean;
    sensitiveApps: string[];
    maxStorageBytes: number;
    captureFormat: 'jpg' | 'png';
    jpegQuality: number;
    ocrEveryN?: number;
    browserPollIntervalMs?: number;
}

export interface ActivityRecorderStatus {
    running: boolean;
    currentSessionId: string | null;
    screenLocked: boolean;
    frontmost: { bundleId: string | null; appName: string | null };
    config: ActivityRecorderConfig;
    outputDir: string;
    totalBytes: number;
    sessionCount: number;
}

export interface ActivityPermissions {
    platform: string;
    screenRecording: string; // 'granted' | 'denied' | 'not-determined' | 'restricted' | 'unknown'
    accessibility: boolean;
    openSettingsCapable: boolean;
}

export type AnalysisStatus = 'pending' | 'skipped' | 'analyzed' | 'failed' | 'not_worth';

export interface ActivitySession {
    id: string;
    startedAt: number;
    endedAt: number | null;
    durationMs: number | null;
    triggerKind: string;
    appNames: string[];
    eventCount: number;
    snapshotCount: number;
    totalBytes: number;
    analysisStatus: AnalysisStatus;
    analysisTitle: string | null;
    analysisDescription: string | null;
    analysisModel: string | null;
    worthMemory: boolean;
    worthKnowledge: boolean;
    isMeeting: boolean;
    storageTier: string;
}

export interface ActivitySearchResult {
    id: string;
    sessionId: string;
    snapshotId: string;
    text: string;
    score?: number;
    createdAt: number;
}

class ActivityRecorderAPIClient {
    private baseURL: string | null = null;

    private async ensureBase(): Promise<string> {
        if (this.baseURL) return this.baseURL;
        if (typeof window !== 'undefined' && window.apiServer) {
            const info = await window.apiServer.getInfo();
            if (!info.baseURL) throw new Error('API server baseURL unavailable');
            this.baseURL = info.baseURL;
            return info.baseURL;
        }
        throw new Error('API server unavailable');
    }

    private async request<T>(method: string, path: string, body?: unknown): Promise<T> {
        const base = await this.ensureBase();
        const opts: RequestInit = { method };
        if (body !== undefined) {
            opts.headers = { 'content-type': 'application/json' };
            opts.body = JSON.stringify(body);
        }
        const res = await fetchWithTimeout(`${base}${path}`, opts);
        if (!res.ok) {
            let detail = res.statusText;
            try {
                const data = await res.json();
                if (data?.error) detail = data.error;
            } catch {
                /* ignore */
            }
            throw new Error(`[${res.status}] ${detail}`);
        }
        return res.json() as Promise<T>;
    }

    // Lifecycle
    getStatus(): Promise<ActivityRecorderStatus> {
        return this.request('GET', '/api/activity-recorder/status');
    }
    getConfig(): Promise<ActivityRecorderConfig> {
        return this.request('GET', '/api/activity-recorder/config');
    }
    updateConfig(partial: Partial<ActivityRecorderConfig>): Promise<ActivityRecorderConfig> {
        return this.request('PUT', '/api/activity-recorder/config', partial);
    }
    start(): Promise<ActivityRecorderStatus> {
        return this.request('POST', '/api/activity-recorder/start');
    }
    stop(): Promise<{ running: false }> {
        return this.request('POST', '/api/activity-recorder/stop');
    }

    // Permissions (darwin)
    getPermissions(): Promise<ActivityPermissions> {
        return this.request('GET', '/api/activity-recorder/permissions');
    }
    openPermissionPrefs(which: 'screen' | 'accessibility'): Promise<{ ok: boolean }> {
        return this.request('POST', `/api/activity-recorder/permissions/open?which=${which}`);
    }

    // Sessions
    listSessions(params: { limit?: number; offset?: number; since?: number; until?: number; analysisStatus?: AnalysisStatus } = {}): Promise<{
        sessions: ActivitySession[];
    }> {
        const q = new URLSearchParams();
        if (params.limit != null) q.set('limit', String(params.limit));
        if (params.offset != null) q.set('offset', String(params.offset));
        if (params.since != null) q.set('since', String(params.since));
        if (params.until != null) q.set('until', String(params.until));
        if (params.analysisStatus) q.set('analysisStatus', params.analysisStatus);
        return this.request('GET', `/api/activity-recorder/sessions?${q.toString()}`);
    }

    getSession(id: string): Promise<{
        session: ActivitySession;
        events: Array<{ id: string; timestamp: number; kind: string; appName: string | null; data: Record<string, unknown> }>;
        snapshots: Array<{
            id: string;
            timestamp: number;
            filePath: string;
            width: number;
            height: number;
            sizeBytes: number;
            trigger: string;
            appName: string | null;
        }>;
        ocr: Array<{ id: string; snapshotId: string; text: string; charCount: number; hasEmbedding: boolean }>;
    }> {
        return this.request('GET', `/api/activity-recorder/sessions/${encodeURIComponent(id)}`);
    }

    deleteSession(id: string): Promise<{ ok: true }> {
        return this.request('DELETE', `/api/activity-recorder/sessions/${encodeURIComponent(id)}`);
    }

    analyzeSession(id: string): Promise<ActivitySession> {
        return this.request('POST', `/api/activity-recorder/sessions/${encodeURIComponent(id)}/analyze`);
    }

    // Search
    searchKeyword(q: string, limit = 50): Promise<{ results: ActivitySearchResult[] }> {
        return this.request('GET', `/api/activity-recorder/search/keyword?q=${encodeURIComponent(q)}&limit=${limit}`);
    }
    searchSemantic(q: string, limit = 20): Promise<{ results: ActivitySearchResult[] }> {
        return this.request('GET', `/api/activity-recorder/search/semantic?q=${encodeURIComponent(q)}&limit=${limit}`);
    }

    // Summaries
    getDailySummary(dateKey: string): Promise<unknown> {
        return this.request('GET', `/api/activity-recorder/summary/daily/${encodeURIComponent(dateKey)}`);
    }
    generateDailySummary(dateKey: string, narrative = false): Promise<unknown> {
        const suffix = narrative ? '?narrative=true' : '';
        return this.request('POST', `/api/activity-recorder/summary/daily/${encodeURIComponent(dateKey)}${suffix}`);
    }

    // Suggestions for the new-chat hero
    // lang is the UI language: the suggestions are written in it.
    getSuggestions(force = false, lang?: string): Promise<{ suggestions: string[] }> {
        const params = new URLSearchParams();
        if (force) params.set('force', '1');
        if (lang) params.set('lang', lang);
        const suffix = params.toString() ? `?${params}` : '';
        return this.request('GET', `/api/activity-recorder/suggestions${suffix}`);
    }

    // Snapshot serving (URL helper)
    async snapshotUrl(filePath: string): Promise<string> {
        const base = await this.ensureBase();
        return `${base}/api/activity-recorder/snapshot-file?path=${encodeURIComponent(filePath)}`;
    }
}

export const activityRecorderApi = new ActivityRecorderAPIClient();
