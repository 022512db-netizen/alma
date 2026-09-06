/**
 * API client for Plan Weave — the file-backed task-graph planner.
 * Mirrors the read side of /api/plan; mutations happen through the
 * `alma plan` CLI (skill-first), the UI only observes.
 */

import type { APIServerInfo } from '@/types';
import { fetchWithTimeout } from './fetchWithTimeout';

export type PlanBlockType = 'implementation' | 'review';
export type PlanBlockStatus = 'pending' | 'ready' | 'in_progress' | 'done' | 'blocked';
export type PlanTaskStatus = 'pending' | 'ready' | 'in_progress' | 'done';

export interface PlanSnapshotBlock {
    ref: string;
    id: string;
    type: PlanBlockType;
    title: string;
    status: PlanBlockStatus;
    runs: number;
    cycles: number;
    maxReviewCycles?: number;
    outcome?: 'passed' | 'max_cycles';
    blockedReason?: string;
}

export interface PlanSnapshotTask {
    id: string;
    title: string;
    status: PlanTaskStatus;
    deps: string[];
    blocks: PlanSnapshotBlock[];
}

export interface PlanFeedback {
    id: string;
    sourceRef: string;
    content: string;
    status: 'open' | 'resolved';
    createdAt: string;
    resolvedAt?: string;
}

export interface PlanCurrent {
    kind: 'block' | 'feedback';
    id: string;
    claimedAt: string;
}

export interface PlanSnapshot {
    exists: boolean;
    workspacePath: string;
    ownerThreadId?: string;
    title?: string;
    goal?: string;
    tasks: PlanSnapshotTask[];
    current: PlanCurrent | null;
    openFeedback: PlanFeedback | null;
    progress: { done: number; total: number };
    createdAt?: string;
    updatedAt?: string;
}

export interface PlanUpdateBroadcast {
    threadId: string | null;
    workspacePath: string;
    snapshot: PlanSnapshot;
}

class PlanAPIClient {
    private baseURL: string | null = null;

    async initialize(): Promise<void> {
        if (typeof window !== 'undefined' && window.apiServer) {
            const info: APIServerInfo = await window.apiServer.getInfo();
            this.baseURL = info.baseURL;
        }
    }

    private async request<T>(endpoint: string): Promise<T> {
        if (!this.baseURL) await this.initialize();
        if (!this.baseURL) throw new Error('API server not available');

        const response = await fetchWithTimeout(`${this.baseURL}${endpoint}`, {
            headers: { 'Content-Type': 'application/json' },
        });
        if (!response.ok) {
            const error = await response.json().catch(() => ({ error: 'Network error' }));
            throw new Error(error.error || `HTTP ${response.status}`);
        }
        return response.json();
    }

    async getPlan(threadId: string): Promise<PlanSnapshot> {
        return this.request<PlanSnapshot>(`/api/plan?threadId=${encodeURIComponent(threadId)}`);
    }
}

export const planApiClient = new PlanAPIClient();
