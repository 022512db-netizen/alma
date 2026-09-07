import { fetchWithTimeout } from './fetchWithTimeout';

/**
 * 结晶 API client. Same base-URL discipline as the other clients (never a
 * hard-coded port — the API server's port auto-increments on conflict).
 */

export interface CrystalSummary {
    id: string;
    origin: 'nucleus' | 'seed';
    stage: 'candidate' | 'formal';
    name: string;
    type: string | null;
    dormant: number;
    slot: number | null;
    notified: number;
    created_at: string;
    updated_at: string;
    formal_at: string | null;
}

export interface CrystalOverview {
    contourCount: number;
    slots: CrystalSummary[];
    slotCapacity: number;
    backpack: CrystalSummary[];
    formal: CrystalSummary[];
    types: string[];
}

export interface ChecklistEntry {
    value: string;
    sources: string[];
    conflict?: boolean;
}

export interface CrystalConfig {
    passiveEnabled: boolean;
    semanticScanEnabled: boolean;
    contour: { count: number; turns: number; spread: number };
    nucleus: { count: number; turns: number; spread: number };
    dormantDays: number;
}

export interface CrystalRelation {
    id: string;
    name: string;
    stage: string;
    origin: string;
    shared: number;
}

export interface CrystalDetail extends CrystalSummary {
    related: CrystalRelation[];
    checklist: Record<string, ChecklistEntry>;
    checklistSpec: string[] | null;
    materials: Array<{ id: number; kind: string; ref: Record<string, unknown>; source: string; created_at: string }>;
    validation: { ready: boolean; missing: string[]; conflicted: string[] } | null;
    termStats: { count: number; turns: number; threads: number; days: number } | null;
}

class CrystalApiClient {
    private baseURL: string | null = null;

    private async request<T>(endpoint: string, options: RequestInit = {}): Promise<T> {
        if (!this.baseURL) {
            const info = await window.apiServer?.getInfo();
            this.baseURL = info?.baseURL ?? `http://localhost:${import.meta.env.VITE_API_PORT || 23001}`;
        }
        const response = await fetchWithTimeout(`${this.baseURL}${endpoint}`, {
            headers: { 'Content-Type': 'application/json' },
            ...options,
        });
        if (!response.ok) {
            const data = (await response.json().catch(() => ({}))) as { error?: string; code?: string };
            const error = new Error(data.error || `HTTP ${response.status}`) as Error & { code?: string };
            error.code = data.code;
            throw error;
        }
        return response.json();
    }

    getConfig(): Promise<{ config: CrystalConfig; defaults: CrystalConfig; seedSlots: number }> {
        return this.request('/api/crystal/config');
    }

    setConfig(config: CrystalConfig): Promise<{ config: CrystalConfig }> {
        return this.request('/api/crystal/config', { method: 'PUT', body: JSON.stringify(config) });
    }

    getOverview(): Promise<CrystalOverview> {
        return this.request('/api/crystal/overview');
    }

    getCrystal(id: string): Promise<CrystalDetail> {
        return this.request(`/api/crystal/${id}`);
    }

    createBundle(threadId: string, anchorIds: string[], name?: string): Promise<{ id: string }> {
        return this.request('/api/crystal/bundles', { method: 'POST', body: JSON.stringify({ threadId, anchorIds, name }) });
    }

    createSeed(name: string, opts: { threadId?: string; bundleIds?: string[]; anchorIds?: string[] }): Promise<CrystalSummary> {
        return this.request('/api/crystal/seeds', { method: 'POST', body: JSON.stringify({ name, ...opts }) });
    }

    setSlot(id: string, slot: number | null): Promise<CrystalSummary> {
        return this.request(`/api/crystal/${id}/slot`, { method: 'POST', body: JSON.stringify({ slot }) });
    }

    setDormant(id: string, dormant: boolean): Promise<CrystalSummary> {
        return this.request(`/api/crystal/${id}/dormant`, { method: 'POST', body: JSON.stringify({ dormant }) });
    }

    setType(id: string, type: string): Promise<CrystalSummary> {
        return this.request(`/api/crystal/${id}/type`, { method: 'POST', body: JSON.stringify({ type }) });
    }

    editChecklist(id: string, field: string, patch: { value?: string; sources?: string[]; conflict?: boolean }): Promise<unknown> {
        return this.request(`/api/crystal/${id}/checklist`, { method: 'PUT', body: JSON.stringify({ field, ...patch }) });
    }

    prefill(id: string): Promise<{ checklist: Record<string, ChecklistEntry>; filled: string[] }> {
        return this.request(`/api/crystal/${id}/prefill`, { method: 'POST' });
    }

    confirm(id: string, edits?: { name?: string; checklist?: Record<string, ChecklistEntry> }): Promise<CrystalSummary> {
        return this.request(`/api/crystal/${id}/confirm`, { method: 'POST', body: JSON.stringify(edits ?? {}) });
    }

    cancel(id: string, keepObserving?: boolean): Promise<CrystalSummary> {
        return this.request(`/api/crystal/${id}/cancel`, { method: 'POST', body: JSON.stringify({ keepObserving }) });
    }
}

export const crystalApiClient = new CrystalApiClient();
