import type { APIServerInfo } from '@/types';
import { fetchWithTimeout } from './fetchWithTimeout';

export type PermissionMode = 'allow' | 'ask' | 'never';
export type ActionCategory = 'web' | 'browser' | 'files' | 'send' | 'spend';

export interface PersonalSettings {
    threadId: string | null;
    reportResults: boolean;
    permissions: Record<ActionCategory, PermissionMode>;
    dailyBudgetUsd: number | null;
    routing: { email: boolean; autoHandle: boolean; telegram: boolean; notifications: boolean; mutedApps: string[] };
}

export interface PersonalOverview {
    threadId: string | null;
    settings: PersonalSettings;
    today: { spentUsd: number; budgetUsd: number | null; over: boolean };
    running: number;
    pendingApprovals: number;
    /** Mac notification routing: off, watching, or blocked on Full Disk Access; and the apps seen so far. */
    notifications?: {
        status: 'off' | 'ok' | 'needs_access' | 'unsupported' | 'error';
        apps: { bundleId: string; app: string; count: number; lastAt: string }[];
    };
}

export interface BackgroundRun {
    id: string;
    kind: 'routine' | 'dispatch' | 'inbound';
    title: string;
    status: 'running' | 'waiting' | 'done' | 'failed' | 'skipped';
    threadId?: string;
    startedAt: string;
    completedAt?: string;
    summary?: string;
    error?: string;
    costUsd: number;
    inbound?: { source: string; from?: string; subject?: string; action: string; interrupt: boolean; reason: string };
}

export interface PersonalApproval {
    id: string;
    runId?: string;
    threadId: string;
    category: ActionCategory;
    action: string;
    status: 'pending' | 'approved' | 'denied' | 'expired';
    createdAt: string;
}

/** Metadata on a notice the personal agent posted into the main conversation. */
export interface PersonalNoticeMeta {
    type: 'report' | 'approval' | 'inbound' | 'progress' | 'message';
    runId?: string;
    kind?: BackgroundRun['kind'];
    status?: string;
    threadId?: string;
    title?: string;
    approvalId?: string;
    category?: ActionCategory;
    /** An approval's whole held call; the notice text carries a one-line summary. */
    action?: string;
}

class PersonalApiClient {
    private baseURL: string | null = null;

    private async base(): Promise<string> {
        if (this.baseURL) return this.baseURL;
        if (typeof window !== 'undefined' && window.apiServer) {
            const info: APIServerInfo = await window.apiServer.getInfo();
            if (!info.baseURL) throw new Error('API server not available');
            this.baseURL = info.baseURL;
            return this.baseURL;
        }
        throw new Error('API server not available');
    }

    private async request<T>(method: string, path: string, body?: unknown): Promise<T> {
        const resp = await fetchWithTimeout(`${await this.base()}${path}`, {
            method,
            headers: body === undefined ? undefined : { 'Content-Type': 'application/json' },
            body: body === undefined ? undefined : JSON.stringify(body),
        });
        if (!resp.ok) {
            const err = await resp.json().catch(() => null);
            throw new Error(err?.error || `HTTP ${resp.status}`);
        }
        return resp.json() as Promise<T>;
    }

    overview() {
        return this.request<PersonalOverview>('GET', '/api/personal');
    }
    updateSettings(patch: Partial<PersonalSettings>) {
        return this.request<PersonalOverview>('PUT', '/api/personal/settings', patch);
    }
    setMainThread(threadId: string) {
        return this.request<PersonalOverview>('PUT', '/api/personal/main', { threadId });
    }
    runs(limit = 50) {
        return this.request<{ runs: BackgroundRun[]; approvals: PersonalApproval[] }>('GET', `/api/personal/runs?limit=${limit}`);
    }
    openNotificationAccess() {
        return this.request<{ ok: boolean }>('POST', '/api/personal/notifications/open-access');
    }
    checkNotifications() {
        return this.request<PersonalOverview>('POST', '/api/personal/notifications/check');
    }
    decide(id: string, decision: 'approve' | 'deny') {
        return this.request<PersonalApproval>('POST', `/api/personal/approvals/${encodeURIComponent(id)}`, { decision });
    }
}

export const personalApiClient = new PersonalApiClient();
